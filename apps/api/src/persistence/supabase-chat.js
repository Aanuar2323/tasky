// Server-only adapter. The database deliberately grants no browser role access.
import path from 'node:path';
import { isValidId } from '../storage.js';

export function remoteChatEnabled() {
  // In-memory/filesystem fixtures are supported only by Node's test runner.
  return !process.env.NODE_TEST_CONTEXT || process.env.TASKY_CHAT_STORAGE === 'supabase';
}

export function assertStorageMode() {
  const mode = process.env.TASKY_CHAT_STORAGE;
  if (process.env.NODE_TEST_CONTEXT && (mode === undefined || mode === 'local')) return;
  if (mode !== 'supabase') {
    throw new Error('Tasky requiere TASKY_CHAT_STORAGE=supabase y no admite almacenamiento local en ejecución.');
  }
}

export function getRemoteChat() {
  const { TASKY_SUPABASE_URL: url, TASKY_SUPABASE_SECRET_KEY: key } = process.env;
  return createRemoteChat({ url, key });
}

export function createRemoteChat({ url, key, fetcher = fetch }) {
  let origin;
  try {
    const parsed = new URL(url);
    if (parsed.protocol === 'https:' && !parsed.username && !parsed.password && parsed.pathname === '/' && !parsed.search && !parsed.hash) {
      origin = parsed.origin;
    }
  } catch { /* configuration error below */ }
  if (!origin || !key || key.startsWith('sb_publishable_')) {
    throw new Error('Configura TASKY_SUPABASE_URL y la clave privada del servidor.');
  }

  function ids(root, areaId, chatId) {
    const projectId = path.basename(root);
    if (![projectId, areaId, ...(chatId === undefined ? [] : [chatId])].every(isValidId)) {
      throw new Error('Invalid path');
    }
    return { p_project: projectId, p_area: areaId, ...(chatId === undefined ? {} : { p_chat: chatId }) };
  }

  async function rpc(action, body, qualified = false) {
    try {
      const res = await fetcher(`${origin}/rest/v1/rpc/${qualified ? action : `tasky_chat_${action}`}`, {
        method: 'POST',
        headers: {
          apikey: key,
          ...(!key.startsWith('sb_secret_') ? { Authorization: `Bearer ${key}` } : {}),
          'Content-Type': 'application/json',
        },
        redirect: 'error',
        signal: AbortSignal.timeout(10_000),
        body: JSON.stringify(body),
      });
      if (!res.ok) throw new Error(`HTTP ${res.status}`);
      return res.status === 204 ? null : await res.json();
    } catch {
      const error = new Error('No se pudo acceder al historial en Supabase.');
      error.code = 'TASKY_CHAT_STORAGE_UNAVAILABLE';
      throw error;
    }
  }

  async function object(method, project, sha, bytes) {
    if (!isValidId(project) || !/^[a-f0-9]{64}$/.test(sha)) throw new Error('Invalid path');
    const bucket = 'tasky-private-workspace';
    const prefix = method === 'GET' ? 'object/authenticated' : 'object';
    const res = await fetcher(`${origin}/storage/v1/${prefix}/${bucket}/${project}/${sha}`, {
      method,
      headers: {
        apikey: key,
        ...(!key.startsWith('sb_secret_') ? { Authorization: `Bearer ${key}` } : {}),
        ...(method === 'POST' ? { 'Content-Type': 'application/octet-stream', 'x-upsert': 'true' } : {}),
      },
      redirect: 'error',
      signal: AbortSignal.timeout(60_000),
      ...(bytes ? { body: bytes } : {}),
    });
    if (!res.ok) throw new Error(`Supabase Storage HTTP ${res.status}`);
    if (method === 'GET') return Buffer.from(await res.arrayBuffer());
  }

  return {
    listWorkspaces: () => rpc('archivos_listar', {}),
    saveWorkspace: (id, prior, manifest, sizes) =>
      rpc('archivos_guardar', { p_proyecto: id, p_esperado: prior, p_indice: manifest, p_bytes: sizes }),
    upload: (project, sha, bytes) => object('POST', project, sha, bytes),
    download: (project, sha) => object('GET', project, sha),
    read: (root, area, chat) => rpc('historialLeer', ids(root, area, chat), true),
    append: (root, area, chat, entry) => rpc('historialAnexar', { ...ids(root, area, chat), p_entry: entry }, true),
    truncate: (root, area, chat) => rpc('historialTruncar', ids(root, area, chat), true),
    saveSummary: (root, area, chat, summary) => rpc('historialGuardarResumen', { ...ids(root, area, chat), p_summary: summary }, true),
    list: (root, area) => rpc('historialListar', ids(root, area), true),
    remove: (root, area, chat = null) => rpc('historialEliminar', { ...ids(root, area, chat ?? undefined), p_chat: chat }, true),
    importChat: (root, area, chat, { entries, summary }) =>
      rpc('historialImportar', { ...ids(root, area, chat), p_entries: entries, p_summary: summary }, true),
  };
}
