import test from 'node:test';
import assert from 'node:assert/strict';
import { execFile } from 'node:child_process';
import * as fs from 'node:fs/promises';
import os from 'node:os';
import path from 'node:path';
import { fileURLToPath } from 'node:url';
import { promisify } from 'node:util';
import { inventariar } from '../scripts/inventario-supabase.mjs';

const exec = promisify(execFile);
const script = fileURLToPath(new URL('../scripts/inventario-supabase.mjs', import.meta.url));
const escribir = async (root, file, content) => {
  const target = path.join(root, file);
  await fs.mkdir(path.dirname(target), { recursive: true });
  await fs.writeFile(target, content);
};

test('CLI inventaría chats vacíos, IDs de chat repetidos, registros huérfanos y archivos sin revelar contenido', async (t) => {
  const root = await fs.realpath(await fs.mkdtemp(path.join(os.tmpdir(), 'tasky-inventario-')));
  t.after(() => fs.rm(root, { recursive: true, force: true }));
  const proj = path.join(root, 'users/default/projects/proyectoPrivado');
  const catalog = JSON.stringify({ areas: [
    { id: 'a1', name: 'nombre privado', chats: [{ id: 'c1' }, { id: 'vacio' }] },
    { id: 'a2', chats: [{ id: 'c1' }] },
  ] });
  const log = '{"role":"user","content":"mensaje privado","attachments":[{"path":"files/uploads/a1/c1/archivo privado.txt"},{"path":"files/noExiste.txt"}]}\nmalformado\n{"role":"assistant"}\n';
  await escribir(proj, 'info/areas.json', catalog);
  await escribir(proj, 'chat/areas/a1/c1.jsonl', log);
  await escribir(proj, 'chat/areas/a1/c1.summary.json', '{"text":"resumen privado"}');
  await escribir(proj, 'chat/areas/a2/c1.summary.json', '{"text":null}');
  await escribir(proj, 'chat/areas/a3/noRegistrado.jsonl', '{"role":"system"}\n');
  await escribir(proj, 'files/uploads/a1/c1/archivo privado.txt', 'binario privado');
  await escribir(proj, 'ai/layer2/summary.md', 'texto privado');
  await escribir(root, 'credentials/chatgpt/example', 'credencial privada');
  await fs.symlink(path.join(root, 'credentials'), path.join(proj, 'files/noSeguir'));
  await fs.symlink(path.join(root, 'credentials/chatgpt/example'), path.join(proj, 'chat/areas/a1/enlace.jsonl'));
  const { stdout, stderr } = await exec(process.execPath, [script, root]);
  assert.equal(stderr, '');
  assert.doesNotMatch(stdout, /privad|proyectoPrivado|noRegistrado|noSeguir|credencial|archivo privado/);
  const reporte = JSON.parse(stdout);
  assert.deepEqual(reporte.totales, {
    proyectos: 1, areas: 2, chats: 3, chatsConHistorial: 2, mensajes: 3, resumenesChat: 1, archivos: 2,
  });
  const tipos = reporte.incidencias.map(({ tipo }) => tipo);
  assert.equal(tipos.filter((tipo) => tipo === 'enlace_omitido').length, 2);
  assert.ok(tipos.includes('mensaje_malformado'));
  assert.ok(tipos.includes('resumen_malformado'));
  assert.ok(tipos.includes('chat_huerfano'));
  assert.equal(tipos.filter((tipo) => tipo === 'adjunto_huerfano').length, 1);
  assert.equal(await fs.readFile(path.join(proj, 'chat/areas/a1/c1.jsonl'), 'utf8'), log);
  assert.deepEqual(await inventariar(root), reporte);
});

test('CLI rechaza una ruta simbólica y cuenta las anomalías de catálogos sin sobrescribirlos', async (t) => {
  const root = await fs.realpath(await fs.mkdtemp(path.join(os.tmpdir(), 'tasky-inventario-')));
  t.after(() => fs.rm(root, { recursive: true, force: true }));
  const almacenamiento = path.join(root, 'almacenamiento');
  await escribir(almacenamiento, 'users/default/projects/uno/info/areas.json', '{');
  await escribir(almacenamiento, 'users/default/projects/dos/info/areas.json', '{"areas":[{"id":"a","chats":[{"id":"c"},{"id":"c"}]},{"id":"a"}]}');
  await fs.symlink(almacenamiento, path.join(root, 'enlace'));
  await assert.rejects(inventariar(path.join(root, 'enlace')), /almacenamiento_no_accesible/);
  const resultado = await inventariar(almacenamiento);
  assert.equal(resultado.totales.proyectos, 2);
  assert.equal(resultado.totales.areas, 1);
  assert.equal(resultado.totales.chats, 1);
  assert.deepEqual(resultado.incidencias.map(({ tipo }) => tipo).sort(), ['area_duplicada', 'catalogo_malformado', 'chat_duplicado']);
});
