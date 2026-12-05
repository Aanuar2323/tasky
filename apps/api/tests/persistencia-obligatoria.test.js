import { test } from 'node:test';
import assert from 'node:assert/strict';
import { spawnSync } from 'node:child_process';

test('Tasky rejects filesystem persistence outside the test runner', () => {
  const env = { ...process.env, TASKY_CHAT_STORAGE: 'local' };
  delete env.NODE_TEST_CONTEXT;
  const output = spawnSync(process.execPath, ['src/index.js'], { env, encoding: 'utf8', timeout: 5000 });
  assert.equal(output.status, 1);
  assert.match(output.stderr, /no admite almacenamiento local en ejecución/);
});

test('Tasky without Supabase credentials fails closed rather than opening a local workspace', () => {
  const env = { ...process.env, TASKY_CHAT_STORAGE: 'supabase', TASKY_SUPABASE_URL: '', TASKY_SUPABASE_SECRET_KEY: '' };
  delete env.NODE_TEST_CONTEXT;
  const output = spawnSync(process.execPath, ['src/index.js'], { env, encoding: 'utf8', timeout: 5000 });
  assert.equal(output.status, 1);
  assert.match(output.stderr, /clave privada del servidor/);
});
