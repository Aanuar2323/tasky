// Supabase is authoritative for project files in cloud mode. Disk is a cache
// for the existing preview/extraction/Python code, never the only durable copy.
import fs from 'node:fs/promises';
import os from 'node:os';
import path from 'node:path';
import { createHash } from 'node:crypto';
import { isValidId, safeJoin, getStorageRoot } from '../storage.js';
import { getRemoteChat, remoteChatEnabled } from './supabase-chat.js';

const digest = (buffer) => createHash('sha256').update(buffer).digest('hex');
const allowed = (rel) => {
  const parts = rel.split('/');
  return !rel.includes('\\') && !rel.includes('\0') &&
    parts.every((part) => part && part !== '.' && part !== '..') &&
    !['info/areas.json', 'info/name.txt'].includes(rel) &&
    (['info', 'ai', 'files', 'tasks', 'history'].includes(parts[0]) || rel === 'rules.md' || rel === 'chat/history.jsonl');
};
const forManifest = (manifest) => {
  if (!manifest || Array.isArray(manifest) || typeof manifest !== 'object') throw new Error('Índice de Tasky inválido.');
  for (const [rel, sha] of Object.entries(manifest)) {
    if (!allowed(rel) || !/^[a-f0-9]{64}$/.test(sha)) throw new Error('Índice de Tasky inválido.');
  }
  return manifest;
};

async function discover(root, dir = '') {
  const entries = await fs.readdir(safeJoin(root, dir), { withFileTypes: true });
  const out = [];
  for (const item of entries.sort((a, b) => a.name.localeCompare(b.name))) {
    const rel = dir ? `${dir}/${item.name}` : item.name;
    if (item.isDirectory() && (allowed(rel) || rel === 'chat')) out.push(...await discover(root, rel));
    if (item.isFile() && allowed(rel)) out.push(rel);
  }
  return out;
}

export function createWorkspace(remote) {
  const manifests = new Map();
  const queue = new Map();

  async function hydrate(cache) {
    for (const { projectId, manifest } of await remote.listWorkspaces()) {
      if (!isValidId(projectId)) throw new Error('Proyecto de Tasky inválido.');
      const root = safeJoin(cache, projectId);
      await fs.mkdir(root, { recursive: true });
      for (const [rel, sha] of Object.entries(forManifest(manifest))) {
        const content = await remote.download(projectId, sha);
        if (digest(content) !== sha) throw new Error('Supabase devolvió un archivo que no coincide con su huella.');
        const target = safeJoin(root, rel);
        await fs.mkdir(path.dirname(target), { recursive: true });
        await fs.writeFile(target, content);
      }
      manifests.set(projectId, manifest);
    }
  }

  async function publish(root, { importOnly = false, dryRun = false } = {}) {
    const id = path.basename(root);
    if (!isValidId(id)) throw new Error('Proyecto de Tasky inválido.');
    const prior = manifests.get(id) ?? null;
    const current = Object.create(null);
    const sizes = Object.create(null);
    const available = new Set(Object.values(prior ?? {}));
    for (const rel of await discover(root)) {
      const bytes = await fs.readFile(safeJoin(root, rel));
      const sha = digest(bytes);
      current[rel] = sha;
      sizes[rel] = bytes.length;
      if (!available.has(sha) && !dryRun) {
        await remote.upload(id, sha, bytes);
        available.add(sha);
      }
    }
    const bytesMatch = prior && Object.keys(current).length === Object.keys(prior).length &&
      Object.entries(current).every(([rel, sha]) => Object.hasOwn(prior, rel) && prior[rel] === sha);
    if (!dryRun && !bytesMatch) {
      const result = await remote.saveWorkspace(id, importOnly ? null : prior, current, sizes);
      if (result === 'conflict') throw new Error(`El proyecto ${id} ya tiene cambios remotos; no se sobrescribieron.`);
      manifests.set(id, current);
    }
    return { files: Object.keys(current).length };
  }

  return {
    hydrate,
    publish(root, options) {
      const prior = queue.get(root) ?? Promise.resolve();
      const next = prior.catch(() => {}).then(() => publish(root, options));
      queue.set(root, next);
      return next.finally(() => { if (queue.get(root) === next) queue.delete(root); });
    },
  };
}

let workspace, cache;
const unavailableProjects = new Set();

function storageUnavailable() {
  const error = new Error('No se pudieron confirmar los archivos en Supabase. Reinicia Tasky antes de seguir usando este proyecto.');
  error.code = 'TASKY_CHAT_STORAGE_UNAVAILABLE';
  return error;
}

export function assertWorkspaceReadable(root) {
  if (unavailableProjects.has(root)) throw storageUnavailable();
}
export function projectDirectory() {
  return cache ?? path.join(getStorageRoot(), 'users', 'default', 'projects');
}

export async function initializeWorkspace() {
  if (!remoteChatEnabled()) return;
  const base = process.env.TASKY_WORKSPACE_CACHE ?? os.tmpdir();
  await fs.mkdir(base, { recursive: true });
  cache = await fs.mkdtemp(path.join(base, 'tasky-workspace-'));
  workspace = createWorkspace(getRemoteChat());
  await workspace.hydrate(cache);
  unavailableProjects.clear();
}

export async function syncWorkspace(root) {
  if (!workspace) return;
  assertWorkspaceReadable(root);
  try {
    await workspace.publish(root);
  } catch {
    unavailableProjects.add(root);
    throw storageUnavailable();
  }
}
