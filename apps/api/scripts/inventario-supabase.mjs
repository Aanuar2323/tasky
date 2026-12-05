import fs from 'node:fs/promises';
import { constants } from 'node:fs';
import path from 'node:path';
import { pathToFileURL } from 'node:url';

const validId = (id) => typeof id === 'string' && /^[A-Za-z0-9_-]{1,64}$/.test(id);
const object = (value) => value !== null && typeof value === 'object' && !Array.isArray(value);

export async function inventariar(storagePath) {
  const root = path.resolve(storagePath);
  const totales = { proyectos: 0, areas: 0, chats: 0, chatsConHistorial: 0, mensajes: 0, resumenesChat: 0, archivos: 0 };
  const incidencias = [];
  const proyectos = [];
  const resultado = { version: 1, totales, proyectos, incidencias };
  const avisar = (tipo, contexto) => incidencias.push({ tipo, ...contexto });

  // No seguir enlaces ni en el camino al storage ni en su contenido.
  let actual = path.parse(root).root;
  for (const parte of path.relative(actual, root).split(path.sep).filter(Boolean)) {
    actual = path.join(actual, parte);
    const meta = await fs.lstat(actual).catch(() => null);
    if (!meta?.isDirectory() || meta.isSymbolicLink()) throw new Error('almacenamiento_no_accesible');
  }

  async function entradas(dir, ctx, requerido = false) {
    try {
      const meta = await fs.lstat(dir);
      if (meta.isSymbolicLink()) { avisar('enlace_omitido', ctx); return []; }
      if (!meta.isDirectory()) { avisar('directorio_invalido', ctx); return []; }
      return (await fs.readdir(dir, { withFileTypes: true })).sort((a, b) => a.name < b.name ? -1 : Number(a.name > b.name));
    } catch (e) {
      if (e.code !== 'ENOENT' || requerido) avisar(e.code === 'ENOENT' ? 'directorio_ausente' : 'directorio_ilegible', ctx);
      return [];
    }
  }

  async function leer(file, ctx, requerido = false) {
    try {
      const meta = await fs.lstat(file);
      if (meta.isSymbolicLink()) { avisar('enlace_omitido', ctx); return null; }
      if (!meta.isFile()) { avisar('archivo_invalido', ctx); return null; }
      const fd = await fs.open(file, constants.O_RDONLY | constants.O_NOFOLLOW | constants.O_NONBLOCK);
      try {
        if (!(await fd.stat()).isFile()) { avisar('archivo_invalido', ctx); return null; }
        return await fd.readFile('utf8');
      } finally { await fd.close(); }
    } catch (e) {
      if (e.code !== 'ENOENT' || requerido) avisar(e.code === 'ENOENT' ? 'archivo_ausente' : 'archivo_ilegible', ctx);
      return null;
    }
  }

  async function archivos(dir, ctx, prefijo, rutas, excluir = new Set()) {
    let total = 0;
    for (const ent of await entradas(dir, ctx)) {
      if (excluir.has(ent.name)) continue;
      const rel = path.posix.join(prefijo, ent.name);
      if (ent.isSymbolicLink()) avisar('enlace_omitido', ctx);
      else if (ent.isDirectory()) total += await archivos(path.join(dir, ent.name), ctx, rel, rutas);
      else if (ent.isFile()) {
        rutas.add(rel);
        total += 1;
      }
      else avisar('archivo_no_regular', ctx);
    }
    return total;
  }

  const usuarios = path.join(root, 'users');
  const usersEntries = await entradas(usuarios, { origen: 'usuarios' }, true);
  const cuenta = usersEntries.find((e) => e.name === 'default');
  if (!cuenta) avisar('cuenta_default_ausente', { origen: 'usuarios' });
  else if (!cuenta.isDirectory()) avisar(cuenta.isSymbolicLink() ? 'enlace_omitido' : 'directorio_invalido', { origen: 'cuenta' });
  if (!cuenta?.isDirectory()) return resultado;

  const base = path.join(usuarios, 'default', 'projects');
  for (const ent of await entradas(base, { origen: 'proyectos' }, true)) {
    if (ent.isSymbolicLink()) { avisar('enlace_omitido', { origen: 'proyectos' }); continue; }
    if (!ent.isDirectory()) continue;
    const proyecto = ++totales.proyectos;
    const resumen = { proyecto, areas: 0, chats: 0, chatsConHistorial: 0, mensajes: 0, resumenesChat: 0, archivos: 0 };
    proyectos.push(resumen);
    const sumar = (clave, n = 1) => { resumen[clave] += n; totales[clave] += n; };
    const dir = path.join(base, ent.name);
    if (!validId(ent.name)) avisar('identificador_proyecto_invalido', { proyecto });
    const catalogo = new Map();
    const infoCtx = { proyecto, origen: 'catalogo' };
    const info = await entradas(path.join(dir, 'info'), infoCtx, true);
    if (info.some((e) => e.name === 'areas.json')) {
      const raw = await leer(path.join(dir, 'info', 'areas.json'), infoCtx, true);
      if (raw !== null) {
        let data;
        try { data = JSON.parse(raw); } catch { /* registrar sin mostrar contenido */ }
        if (!object(data) || !Array.isArray(data.areas)) avisar('catalogo_malformado', infoCtx);
        else for (const [i, area] of data.areas.entries()) {
          const ctx = { ...infoCtx, posicionArea: i + 1 };
          if (!object(area) || !validId(area.id)) { avisar('area_invalida', ctx); continue; }
          if (catalogo.has(area.id)) { avisar('area_duplicada', ctx); continue; }
          sumar('areas');
          const chats = new Set();
          catalogo.set(area.id, chats);
          if (!Array.isArray(area.chats)) { avisar('chats_malformados', ctx); continue; }
          for (const [j, chat] of area.chats.entries()) {
            const chatCtx = { ...ctx, posicionChat: j + 1 };
            if (!object(chat) || !validId(chat.id)) { avisar('chat_invalido', chatCtx); continue; }
            if (chats.has(chat.id)) { avisar('chat_duplicado', chatCtx); continue; }
            chats.add(chat.id);
            sumar('chats');
          }
        }
      }
    } else avisar('catalogo_ausente', infoCtx);

    const rutas = new Set();
    const referenciasAdjuntos = [];
    const chatDir = path.join(dir, 'chat');
    const areaBase = path.join(chatDir, 'areas');
    const chatEntries = await entradas(chatDir, { proyecto, origen: 'historial' });
    if (chatEntries.some((e) => e.name === 'areas')) {
      const areaDirs = await entradas(areaBase, { proyecto, origen: 'historial' });
      for (const [i, areaDir] of areaDirs.entries()) {
        const ctx = { proyecto, origen: 'historial', posicionDirectorio: i + 1 };
        if (!areaDir.isDirectory()) { avisar(areaDir.isSymbolicLink() ? 'enlace_omitido' : 'directorio_invalido', ctx); continue; }
        const pendientes = new Set();
        const files = await entradas(path.join(areaBase, areaDir.name), ctx);
        for (const [j, file] of files.entries()) {
          const fileCtx = { ...ctx, posicionArchivo: j + 1 };
          const esResumen = file.name.endsWith('.summary.json');
          const esHistorial = file.name.endsWith('.jsonl');
          if (!esResumen && !esHistorial) {
            avisar(file.isSymbolicLink() ? 'enlace_omitido' : 'historial_no_reconocido', fileCtx);
            continue;
          }
          const chatId = file.name.slice(0, esResumen ? -'.summary.json'.length : -'.jsonl'.length);
          if (!catalogo.get(areaDir.name)?.has(chatId) && !pendientes.has(chatId)) {
            avisar('chat_huerfano', fileCtx);
            pendientes.add(chatId);
          }
          const raw = await leer(path.join(areaBase, areaDir.name, file.name), fileCtx);
          if (raw === null) continue;
          if (esResumen) {
            let val;
            try { val = JSON.parse(raw); } catch { /* registrar sin mostrar contenido */ }
            if (object(val) && typeof val.text === 'string') sumar('resumenesChat');
            else avisar('resumen_malformado', fileCtx);
          } else {
            sumar('chatsConHistorial');
            for (const [k, line] of raw.split(/\r?\n/).entries()) {
              if (!line.trim()) continue;
              let val;
              try { val = JSON.parse(line); } catch { /* registrar sin mostrar contenido */ }
              const lineaCtx = { ...fileCtx, linea: k + 1 };
              if (object(val) && ['user', 'assistant', 'system'].includes(val.role)) {
                sumar('mensajes');
                if (val.attachments !== undefined && !Array.isArray(val.attachments)) {
                  avisar('adjuntos_malformados', lineaCtx);
                } else for (const adjunto of val.attachments ?? []) {
                  if (typeof adjunto?.path !== 'string' || !adjunto.path.startsWith('files/')) avisar('adjunto_malformado', lineaCtx);
                  else referenciasAdjuntos.push({ rel: adjunto.path, ctx: lineaCtx });
                }
              } else avisar('mensaje_malformado', lineaCtx);
            }
          }
        }
      }
    }

    // Sólo contar archivos de carpetas de trabajo; no abrir los binarios ni la
    // configuración del servidor. Los resúmenes de contexto son documentos.
    for (const carpeta of ['ai', 'files', 'history', 'tasks', 'info']) {
      const excluir = carpeta === 'info' ? new Set(['areas.json', 'name.txt']) : undefined;
      sumar('archivos', await archivos(path.join(dir, carpeta), { proyecto, origen: carpeta }, carpeta, rutas, excluir));
    }
    for (const { rel, ctx } of referenciasAdjuntos) if (!rutas.has(rel)) avisar('adjunto_huerfano', ctx);
    const eventos = chatEntries.find((e) => e.name === 'history.jsonl');
    if (eventos?.isFile()) sumar('archivos');
    else if (eventos?.isSymbolicLink()) avisar('enlace_omitido', { proyecto, origen: 'eventos' });
    const rules = (await entradas(dir, { proyecto, origen: 'proyecto' })).find((e) => e.name === 'rules.md');
    if (rules?.isFile()) sumar('archivos');
    else if (rules?.isSymbolicLink()) avisar('enlace_omitido', { proyecto, origen: 'reglas' });
  }
  return resultado;
}

if (process.argv[1] && import.meta.url === pathToFileURL(process.argv[1]).href) {
  if (process.argv.length !== 3) {
    console.error('Uso: node apps/api/scripts/inventario-supabase.mjs <directorio-storage>');
    process.exitCode = 2;
  } else {
    try { console.log(JSON.stringify(await inventariar(process.argv[2]), null, 2)); }
    catch {
      console.error('No se pudo inventariar el directorio. Verifica que exista y que no tenga enlaces simbólicos en su ruta.');
      process.exitCode = 1;
    }
  }
}
