import { execFile } from 'node:child_process';
import { createHash } from 'node:crypto';
import fs from 'node:fs/promises';
import os from 'node:os';
import path from 'node:path';
import { fileURLToPath } from 'node:url';
import assert from 'node:assert/strict';
import test from 'node:test';
import { promisify } from 'node:util';
import { migrar } from '../scripts/importar-supabase.mjs';

const run = promisify(execFile);
const cli = fileURLToPath(new URL('../scripts/importar-supabase.mjs', import.meta.url));
const summary = { text: 'resumen privado', uptoTs: 1716173900181, updatedAt: '2026-10-02T12:03:05.123Z' };
const catalogSource = { activeAreaId: 'a1', areas: [
  { id: 'a1', name: 'Primera', activeChatId: 'c1', chats: [{ id: 'c1', name: 'Chat 1' }] },
  { id: 'a2', name: 'Segunda', activeChatId: 'c1', chats: [{ id: 'c1', name: 'Chat vacío' }] },
] };

async function fixture(t) {
  const storage = await fs.mkdtemp(path.join(os.tmpdir(), 'tasky-legacy-import-'));
  t.after(() => fs.rm(storage, { recursive: true, force: true }));
  const project = path.join(storage, 'users', 'default', 'projects', 'proyecto1');
  const put = async (relative, value) => {
    const target = path.join(project, relative);
    await fs.mkdir(path.dirname(target), { recursive: true });
    await fs.writeFile(target, value);
  };
  await put('info/areas.json', JSON.stringify(catalogSource));
  await put('info/name.txt', 'Mi nombre privado');
  await put('chat/areas/a1/c1.jsonl', JSON.stringify({
    role: 'user', content: 'mensaje privado', attachments: [{ path: 'files/test.txt', name: 'Test' }],
  }) + '\n');
  await put('chat/areas/a1/c1.summary.json', JSON.stringify(summary));
  await put('files/test.txt', 'archivo privado');
  await put('chat/history.jsonl', '{"action":"complete"}\n');
  await fs.mkdir(path.join(storage, 'credentials/chatgpt'), { recursive: true });
  await fs.writeFile(path.join(storage, 'credentials/chatgpt/no-leer.json'), 'secreto-proveedor');
  return { storage, project, put };
}

function fakeDestination() {
  const projects = new Map(), manifests = new Map(), objects = new Map(), histories = new Map(), writes = [];
  const catalog = {
    async projectExists(id) { return projects.has(id); },
    async getAreas(id) { return projects.get(id)?.catalog ?? null; },
    async getProjectName(id) { return projects.get(id)?.name ?? null; },
    async createProject(id, name, doc) {
      assert.equal(projects.has(id), false);
      writes.push('catalogo');
      projects.set(id, { name, catalog: doc });
      return { id };
    },
  };
  const remote = {
    async listWorkspaces() {
      return [...projects].map(([projectId]) => ({ projectId, manifest: manifests.get(projectId) ?? {} }));
    },
    async upload(project, sha, bytes) {
      assert(projects.has(project));
      assert.equal(sha, createHash('sha256').update(bytes).digest('hex'));
      writes.push('objeto');
      objects.set(`${project}/${sha}`, bytes);
    },
    async download(project, sha) { return objects.get(`${project}/${sha}`); },
    async saveWorkspace(project, prior, manifest, sizes) {
      assert.equal(prior, null);
      for (const [rel, sha] of Object.entries(manifest)) assert.equal(sizes[rel], objects.get(`${project}/${sha}`).length);
      manifests.set(project, manifest);
      writes.push('manifiesto');
      return 'saved';
    },
    async read(root, area, chat) {
      return histories.get(`${path.basename(root)}/${area}/${chat}`) ?? { entries: [], summary: null };
    },
    async importChat(root, area, chat, history) {
      const id = path.basename(root);
      assert(manifests.has(id), 'manifest must precede history for attachment relationships');
      const key = `${id}/${area}/${chat}`;
      if (histories.has(key)) {
        assert.deepEqual(histories.get(key), history);
        return 'unchanged';
      }
      histories.set(key, history);
      writes.push('historial');
      return 'imported';
    },
  };
  return { adapters: () => ({ catalog, remote }), projects, manifests, histories, writes, remote };
}

test('dry-run skips all remote access and reports no content or paths', async (t) => {
  const { storage } = await fixture(t);
  const dry = await migrar(storage, { adapters() { assert.fail('dry-run touched remote'); } });
  assert.equal(dry.modo, 'simulacion');
  assert.equal(dry.bloqueado, false);
  assert.deepEqual(dry.inventario, { proyectos: 1, areas: 2, chats: 2, chatsConHistorial: 1, mensajes: 1, resumenesChat: 1, archivos: 2 });
  const { stdout } = await run(process.execPath, [cli, storage], { env: { PATH: process.env.PATH } });
  assert.deepEqual(JSON.parse(stdout), dry);
  assert.doesNotMatch(stdout, /privad[oa]|secreto|proyecto1|files\/test|history.jsonl/);
});

test('applies in dependency order, preserves legacy events and repeats without writes', async (t) => {
  const { storage } = await fixture(t);
  const fake = fakeDestination();
  const first = await migrar(storage, { apply: true, backupConfirmed: true, adapters: fake.adapters });
  assert.equal(first.bloqueado, false, JSON.stringify(first.incidencias));
  assert.deepEqual(first.resultado, { proyectosCreados: 1, chatsImportados: 1, manifiestosImportados: 1, objetosComprobados: 2 });
  assert.deepEqual(fake.writes, ['catalogo','objeto','objeto','manifiesto','historial']);
  assert.equal(fake.projects.get('proyecto1').catalog.areas.length, 2);
  assert.deepEqual(Object.keys(fake.manifests.get('proyecto1')).sort(), ['chat/history.jsonl','files/test.txt']);
  assert.deepEqual(fake.histories.get('proyecto1/a1/c1').summary, summary);
  fake.writes.length = 0;
  const again = await migrar(storage, { apply: true, backupConfirmed: true, adapters: fake.adapters });
  assert.equal(again.bloqueado, false);
  assert.deepEqual(again.resultado, { proyectosCreados: 0, chatsImportados: 0, manifiestosImportados: 0, objetosComprobados: 2 });
  assert.deepEqual(fake.writes, []);
});

test('orphans, credential-like files and missing backup block before remote access', async (t) => {
  const { storage, put } = await fixture(t);
  const fake = () => { assert.fail('preflight accessed remote'); };
  await assert.rejects(migrar(storage, { apply: true, adapters: fake }), /respaldo_no_confirmado/);
  await put('chat/areas/a1/fuera.jsonl', '{"role":"user","content":"no descartar"}\n');
  let result = await migrar(storage, { apply: true, backupConfirmed: true, adapters: fake });
  assert.equal(result.bloqueado, true);
  assert(result.incidencias.some(({ tipo }) => tipo === 'chat_huerfano'));
  // Remove only the synthetic orphan, then catch nested sensitive artifacts.
  await fs.rm(path.join(storage,'users/default/projects/proyecto1/chat/areas/a1/fuera.jsonl'));
  await put('files/.env', 'TOKEN=secreto-prueba');
  result = await migrar(storage, { apply: true, backupConfirmed: true, adapters: fake });
  assert.equal(result.bloqueado, true);
  assert(result.incidencias.some(({ tipo }) => tipo === 'archivo_sensible_excluido'));
  assert.doesNotMatch(JSON.stringify(result), /secreto-prueba|\.env/);
});

test('a changed destination catalog blocks without touching the destination', async (t) => {
  const { storage } = await fixture(t);
  const fake = fakeDestination();
  fake.projects.set('proyecto1', { name: 'otro nombre', catalog: catalogSource });
  const result = await migrar(storage, { apply: true, backupConfirmed: true, adapters: fake.adapters });
  assert.equal(result.bloqueado, true);
  assert(result.incidencias.some(({ tipo }) => tipo === 'conflicto_catalogo'));
  assert.deepEqual(fake.writes, []);
});

test('an identical manifest with altered stored bytes blocks without writes', async (t) => {
  const { storage } = await fixture(t);
  const fake = fakeDestination();
  const options = { apply: true, backupConfirmed: true, adapters: fake.adapters };
  assert.equal((await migrar(storage, options)).bloqueado, false);
  fake.writes.length = 0;
  fake.remote.download = async () => Buffer.from('corrupto');
  const result = await migrar(storage, options);
  assert.equal(result.bloqueado, true);
  assert(result.incidencias.some(({ tipo }) => tipo === 'archivo_remoto_no_coincide'));
  assert.deepEqual(fake.writes, []);
});
