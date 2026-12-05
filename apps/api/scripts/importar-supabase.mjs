import fs from 'node:fs/promises';
import { constants } from 'node:fs';
import path from 'node:path';
import { createHash } from 'node:crypto';
import { pathToFileURL } from 'node:url';
import { isDeepStrictEqual } from 'node:util';
import { inventariar } from './inventario-supabase.mjs';

const WORK_DIRS = ['ai', 'files', 'history', 'tasks', 'info'];
const SCOPED = /^[A-Za-z0-9_-]{1,64}$/;
const CREDENTIAL_FILE = /^(?:\.env(?:\..*)?|\.npmrc|\.git-credentials|(?:id_rsa|id_ed25519)(?:\.pub)?|credentials(?:\.json)?|user-config\.json|.*\.(?:pem|key|p12|pfx))$/i;
const CATALOG_PATHS = new Set(['info/areas.json', 'info/name.txt']);
const record = (x) => !!x && typeof x === 'object' && !Array.isArray(x);
const validId = (id) => typeof id === 'string' && SCOPED.test(id);
const goodName = (x) => typeof x === 'string' && x.length > 0 && x.length <= 120;
const noFollow = constants.O_RDONLY | constants.O_NOFOLLOW | constants.O_NONBLOCK;

class MigrationIssue extends Error {
  constructor(tipo) { super(tipo); this.tipo = tipo; }
}

const fail = (tipo) => { throw new MigrationIssue(tipo); };

async function regularFile(filename, read, optional = false) {
  let fd;
  try { fd = await fs.open(filename, noFollow); }
  catch (err) {
    if (optional && err.code === 'ENOENT') return null;
    throw err;
  }
  try {
    if (!(await fd.stat()).isFile()) fail('archivo_no_regular');
    return await read(fd);
  } finally { await fd.close(); }
}

async function requireDirectory(dir) {
  const info = await fs.lstat(dir);
  if (!info.isDirectory() || info.isSymbolicLink()) fail('directorio_invalido');
}

async function contents(dir, optional = false) {
  try {
    await requireDirectory(dir);
    const rows = await fs.readdir(dir, { withFileTypes: true });
    return rows.sort((a, b) => a.name < b.name ? -1 : Number(a.name > b.name));
  } catch (err) {
    if (optional && err.code === 'ENOENT') return [];
    throw err;
  }
}

async function digest(fd) {
  const hash = createHash('sha256');
  let bytes = 0;
  for await (const part of fd.createReadStream({ autoClose: false })) {
    hash.update(part);
    bytes += part.length;
  }
  return { sha: hash.digest('hex'), bytes };
}

function catalogo(data) {
  if (!record(data) || !Array.isArray(data.areas)) fail('catalogo_malformado');
  const ids = new Set();
  const areas = data.areas.map((area) => {
    if (!record(area) || !validId(area.id) || ids.has(area.id) || !goodName(area.name) ||
        !Array.isArray(area.chats) || (area.pinned !== undefined && typeof area.pinned !== 'boolean')) fail('area_invalida');
    ids.add(area.id);
    const chatIds = new Set();
    const chats = area.chats.map((chat) => {
      if (!record(chat) || !validId(chat.id) || chatIds.has(chat.id) || !goodName(chat.name) ||
          (chat.pinned !== undefined && typeof chat.pinned !== 'boolean')) fail('chat_invalido');
      chatIds.add(chat.id);
      return { id: chat.id, name: chat.name, pinned: chat.pinned ?? false };
    });
    if (area.activeChatId !== undefined && !validId(area.activeChatId)) fail('seleccion_chat_invalida');
    return { id: area.id, name: area.name, pinned: area.pinned ?? false, chats,
      activeChatId: chatIds.has(area.activeChatId) ? area.activeChatId : (chats[0]?.id ?? 'c1') };
  });
  if (data.activeAreaId !== undefined && !validId(data.activeAreaId)) fail('seleccion_area_invalida');
  return { areas, activeAreaId: ids.has(data.activeAreaId) ? data.activeAreaId : (areas[0]?.id ?? 'a1') };
}

function resumen(data) {
  if (data === null) return null;
  if (!record(data) || typeof data.text !== 'string' ||
      Object.keys(data).some((key) => !['text', 'uptoTs', 'updatedAt'].includes(key)) ||
      (data.uptoTs != null && !Number.isSafeInteger(data.uptoTs)) ||
      (data.updatedAt != null && (
        typeof data.updatedAt !== 'string' || !Number.isFinite(Date.parse(data.updatedAt)) ||
        new Date(data.updatedAt).toISOString() !== data.updatedAt))) fail('resumen_malformado');
  return { text: data.text, uptoTs: data.uptoTs ?? null, updatedAt: data.updatedAt ?? null };
}

const parse = (text) => {
  try { return JSON.parse(text); } catch { return fail('json_invalido'); }
};

async function collectFiles(root) {
  const entries = new Map();
  async function add(relative) {
    if (CATALOG_PATHS.has(relative)) return;
    const segments = relative.split('/');
    if (segments.some((part) => !part || part === '.' || part === '..' || part.includes('\\') || CREDENTIAL_FILE.test(part))) {
      fail('ruta_no_migrable');
    }
    const absolute = path.join(root, ...segments);
    entries.set(relative, { absolute, ...await regularFile(absolute, digest) });
  }

  async function descend(relative, optional = false) {
    const rows = await contents(path.join(root, relative), optional);
    for (const row of rows) {
      if (row.isSymbolicLink()) fail('enlace_omitido');
      if (CREDENTIAL_FILE.test(row.name)) fail('archivo_sensible_excluido');
      const child = `${relative}/${row.name}`;
      if (row.isDirectory()) await descend(child);
      else if (row.isFile()) await add(child);
      else fail('archivo_no_regular');
    }
  }

  for (const row of await contents(root)) {
    if (row.isDirectory() && WORK_DIRS.includes(row.name)) await descend(row.name);
    else if (row.name === 'rules.md' && row.isFile()) await add('rules.md');
    else if (row.name === 'chat' && row.isDirectory()) {
      for (const chatRow of await contents(path.join(root, 'chat'))) {
        if (chatRow.name === 'history.jsonl' && chatRow.isFile()) await add('chat/history.jsonl');
        else if (chatRow.name !== 'areas' || !chatRow.isDirectory()) fail('historial_no_reconocido');
      }
    } else fail('proyecto_no_reconocido');
  }
  return entries;
}

async function readPlan(storageRoot) {
  const preflight = await inventariar(storageRoot);
  const result = {
    modo: 'simulacion', bloqueado: preflight.incidencias.length > 0,
    inventario: preflight.totales, incidencias: [...preflight.incidencias],
    resultado: { proyectosCreados: 0, chatsImportados: 0, manifiestosImportados: 0, objetosComprobados: 0 },
  };
  const projectPlans = [];
  if (result.bloqueado) return { result, projectPlans };
  const users = path.resolve(storageRoot, 'users');
  if ((await contents(users)).some((row) => row.name !== 'default' && (row.isDirectory() || row.isSymbolicLink()))) {
    result.bloqueado = true;
    result.incidencias.push({ tipo: 'cuenta_local_no_reconocida', origen: 'usuarios' });
    return { result, projectPlans };
  }
  const root = path.join(users, 'default', 'projects');
  const readText = (filename, optional = false) => regularFile(filename, (fd) => fd.readFile('utf8'), optional);
  const projects = (await contents(root)).filter((row) => row.isDirectory());
  for (const [index, project] of projects.entries()) {
    const projectRoot = path.join(root, project.name);
    try {
      const files = await collectFiles(projectRoot);
      const catalog = catalogo(parse(await readText(path.join(projectRoot, 'info', 'areas.json'))));
      const name = (await readText(path.join(projectRoot, 'info', 'name.txt'), true)) || 'Tasky';
      if (!goodName(name)) fail('nombre_proyecto_invalido');
      const histories = [];
      for (const area of catalog.areas) {
        const dir = path.join(projectRoot, 'chat', 'areas', area.id);
        await requireDirectory(dir).catch((err) => { if (err.code !== 'ENOENT') throw err; });
        for (const chat of area.chats) {
          const raw = await readText(path.join(dir, `${chat.id}.jsonl`), true);
          const rawSummary = await readText(path.join(dir, `${chat.id}.summary.json`), true);
          if (raw === null && rawSummary === null) continue;
          const entries = (raw ?? '').split(/\r?\n/).filter((line) => line.trim()).map(parse);
          if (entries.some((entry) => !record(entry) || !['user','assistant','system'].includes(entry.role))) fail('mensaje_malformado');
          histories.push({ area: area.id, chat: chat.id, entries, summary: resumen(rawSummary === null ? null : parse(rawSummary)) });
        }
      }
      const totals = preflight.proyectos[index];
      const hasLogs = histories.filter((history) => history.entries.length > 0).length;
      if (files.size !== totals?.archivos || hasLogs > totals.chatsConHistorial ||
          histories.reduce((sum, item) => sum + item.entries.length, 0) !== totals.mensajes ||
          histories.filter((item) => item.summary !== null).length !== totals.resumenesChat) {
        fail('inventario_no_coincide');
      }
      projectPlans.push({ id: project.name, root: projectRoot, name, catalog, files, histories });
    } catch (err) {
      result.bloqueado = true;
      result.incidencias.push({ tipo: err instanceof MigrationIssue ? err.tipo : 'proyecto_no_accesible', proyecto: index + 1 });
    }
  }
  return { result, projectPlans };
}

const manifestFor = (files) => Object.fromEntries([...files].map(([rel, item]) => [rel, item.sha]));
const sizesFor = (files) => Object.fromEntries([...files].map(([rel, item]) => [rel, item.bytes]));

async function verifyObject(remote, projectId, { sha, bytes }) {
  const stored = await remote.download(projectId, sha);
  if (!Buffer.isBuffer(stored) || stored.length !== bytes || createHash('sha256').update(stored).digest('hex') !== sha) {
    fail('archivo_remoto_no_coincide');
  }
}

// Entire read-only preflight completes before any destination writes. The SQL
// import routines remain authoritative about races between this check and apply.
export async function migrar(storageRoot, { apply = false, backupConfirmed = false, adapters } = {}) {
  if (apply && !backupConfirmed) fail('respaldo_no_confirmado');
  const { result, projectPlans } = await readPlan(storageRoot);
  result.modo = apply ? 'aplicacion' : 'simulacion';
  if (!apply || result.bloqueado) return result;
  const { catalog, remote } = await adapters();
  let etapa = 'leer_destino';
  let indice = 0;
  try {
    const existing = new Map((await remote.listWorkspaces()).map(({ projectId, manifest }) => [projectId, manifest]));
    for (const [index, plan] of projectPlans.entries()) {
      indice = index + 1;
      plan.exists = await catalog.projectExists(plan.id);
      plan.manifest = manifestFor(plan.files);
      const currentFiles = existing.get(plan.id) ?? {};
      if (!record(currentFiles)) fail('manifiesto_remoto_invalido');
      if (Object.keys(currentFiles).length) {
        if (!isDeepStrictEqual(currentFiles, plan.manifest)) fail('conflicto_archivos');
        const verified = new Set();
        for (const file of plan.files.values()) {
          if (verified.has(file.sha)) continue;
          await verifyObject(remote, plan.id, file);
          verified.add(file.sha);
          result.resultado.objetosComprobados += 1;
        }
      }
      if (!plan.exists) continue;
      const remoteCatalog = await catalog.getAreas(plan.id);
      if (!remoteCatalog || !isDeepStrictEqual(catalogo(remoteCatalog), plan.catalog) ||
          await catalog.getProjectName(plan.id) !== plan.name) fail('conflicto_catalogo');
      for (const { area, chat, entries, summary } of plan.histories) {
        const actual = await remote.read(plan.root, area, chat);
        if (!record(actual) || !Array.isArray(actual.entries)) fail('historial_remoto_invalido');
        if ((actual.entries.length || actual.summary != null) &&
            (!isDeepStrictEqual(actual.entries, entries) || !isDeepStrictEqual(resumen(actual.summary ?? null), summary))) {
          fail('conflicto_historial');
        }
      }
    }

    for (const [index, plan] of projectPlans.entries()) {
      indice = index + 1;
      etapa = 'crear_catalogo';
      if (!plan.exists) {
        await catalog.createProject(plan.id, plan.name, plan.catalog);
        result.resultado.proyectosCreados += 1;
      }
      etapa = 'importar_archivos';
      const current = existing.get(plan.id) ?? {};
      if (!isDeepStrictEqual(current, plan.manifest)) {
        const checked = new Set();
        for (const item of plan.files.values()) {
          if (checked.has(item.sha)) continue;
          const bytes = await regularFile(item.absolute, (fd) => fd.readFile());
          if (bytes.length !== item.bytes || createHash('sha256').update(bytes).digest('hex') !== item.sha) fail('origen_cambio');
          await remote.upload(plan.id, item.sha, bytes);
          await verifyObject(remote, plan.id, item);
          checked.add(item.sha);
          result.resultado.objetosComprobados += 1;
        }
        const status = await remote.saveWorkspace(plan.id, null, plan.manifest, sizesFor(plan.files));
        if (!['saved', 'unchanged'].includes(status)) fail(status === 'conflict' ? 'conflicto_archivos' : 'respuesta_archivos_invalida');
        if (status === 'saved') result.resultado.manifiestosImportados += 1;
      }

      etapa = 'importar_historial';
      for (const { area, chat, entries, summary } of plan.histories) {
        if (!entries.length && !summary) continue;
        const status = await remote.importChat(plan.root, area, chat, { entries, summary });
        if (!['imported', 'unchanged'].includes(status)) fail(status === 'conflict' ? 'conflicto_historial' : 'respuesta_historial_invalida');
        if (status === 'imported') result.resultado.chatsImportados += 1;
      }
    }
  } catch (err) {
    result.bloqueado = true;
    result.incidencias.push({ tipo: err instanceof MigrationIssue ? err.tipo : 'destino_no_disponible', etapa, ...(indice ? { proyecto: indice } : {}) });
  }
  return result;
}

function parseArgs(args) {
  const [root, ...flags] = args;
  if (!root || root.startsWith('-') || new Set(flags).size !== flags.length ||
      flags.some((item) => !['--apply', '--respaldo-confirmado'].includes(item))) fail('argumentos_invalidos');
  return { root, apply: flags.includes('--apply'), backupConfirmed: flags.includes('--respaldo-confirmado') };
}

if (process.argv[1] && import.meta.url === pathToFileURL(process.argv[1]).href) {
  try {
    const opts = parseArgs(process.argv.slice(2));
    const result = await migrar(opts.root, {
      ...opts,
      async adapters() {
        const [{ getRemoteCatalog }, { getRemoteChat }] = await Promise.all([
          import('../src/persistence/supabase-catalog.js'),
          import('../src/persistence/supabase-chat.js'),
        ]);
        return { catalog: getRemoteCatalog(), remote: getRemoteChat() };
      },
    });
    console.log(JSON.stringify(result, null, 2));
    if (result.bloqueado) process.exitCode = 1;
  } catch (err) {
    const tipo = err instanceof MigrationIssue ? err.tipo : 'configuracion_u_origen_invalido';
    console.error(JSON.stringify({ bloqueado: true, tipo }));
    if (tipo === 'argumentos_invalidos' || tipo === 'respaldo_no_confirmado') {
      console.error('Uso: node apps/api/scripts/importar-supabase.mjs <copia-storage> [--apply --respaldo-confirmado]');
      process.exitCode = 2;
    } else process.exitCode = 1;
  }
}
