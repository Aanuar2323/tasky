// Server-only adapter for Tasky's project, area and chat catalog.
import { isValidId } from '../storage.js';

const ORGANIZATION_ID = 1;
const WRITE_PROGRAM = 'backendTasky';

export function getRemoteCatalog() {
  const { TASKY_SUPABASE_URL: url, TASKY_SUPABASE_SECRET_KEY: key } = process.env;
  return createRemoteCatalog({ url, key });
}

export function createRemoteCatalog({ url, key, fetcher = fetch }) {
  let origin;
  try {
    const parsed = new URL(url);
    if (parsed.protocol === 'https:' && !parsed.username && !parsed.password &&
        parsed.pathname === '/' && !parsed.search && !parsed.hash) {
      origin = parsed.origin;
    }
  } catch { /* configuration error below */ }
  if (!origin || typeof key !== 'string' || !key || key.startsWith('sb_publishable_')) {
    throw new Error('Configura TASKY_SUPABASE_URL y la clave privada del servidor.');
  }

  function requireProjectId(projectId) {
    if (!isValidId(projectId)) throw new Error('ID de proyecto inválido.');
    return projectId;
  }

  async function request(path, { body, validate = (value) => value } = {}) {
    try {
      const res = await fetcher(`${origin}/rest/v1/${path}`, {
        method: body === undefined ? 'GET' : 'POST',
        headers: {
          apikey: key,
          ...(!key.startsWith('sb_secret_') ? { Authorization: `Bearer ${key}` } : {}),
          ...(body === undefined ? {} : { 'Content-Type': 'application/json' }),
        },
        redirect: 'error',
        signal: AbortSignal.timeout(10_000),
        ...(body === undefined ? {} : { body: JSON.stringify(body) }),
      });
      if (!res.ok) throw new Error('Respuesta no exitosa.');
      return validate(res.status === 204 ? null : await res.json());
    } catch {
      const error = new Error('No se pudo acceder al catálogo de proyectos en Supabase.');
      error.code = 'TASKY_CATALOG_UNAVAILABLE';
      throw error;
    }
  }

  function readProject(projectId) {
    return request('rpc/leerCatalogoProyecto', {
      body: { p_proyecto: requireProjectId(projectId) },
      validate(value) {
        if (value === null) return null;
        if (!Array.isArray(value?.areas) || typeof value.activeAreaId !== 'string' ||
            typeof value.projectName !== 'string') {
          throw new Error('Respuesta de catálogo inválida.');
        }
        return value;
      },
    });
  }

  function writeProject(projectId, name, catalog) {
    requireProjectId(projectId);
    if (!Array.isArray(catalog?.areas) || typeof catalog.activeAreaId !== 'string') {
      throw new TypeError('Catálogo de áreas inválido.');
    }
    return request('rpc/guardarCatalogoProyecto', {
      body: {
        p_proyecto: projectId, p_nombre: name,
        p_catalogo: catalog, p_programa: WRITE_PROGRAM,
      },
    });
  }

  function projectQuery(projectId) {
    return new URLSearchParams({
      select: 'ID_proyecto',
      ID_organizacion: `eq.${ORGANIZATION_ID}`,
      BL_estado: 'eq.true',
      ...(projectId === undefined
        ? { order: 'ID_proyecto.asc' }
        : { ID_proyecto: `eq.${requireProjectId(projectId)}`, limit: '1' }),
    });
  }

  function projectRows(rows) {
    if (!Array.isArray(rows) || rows.some((row) => !isValidId(row?.ID_proyecto))) {
      throw new Error('Respuesta de proyectos inválida.');
    }
    return rows.map((row) => ({ id: row.ID_proyecto }));
  }

  return {
    // Page explicitly so the PostgREST row cap cannot truncate a workspace list.
    async listProjects() {
      const projects = [];
      let after;
      while (true) {
        const query = projectQuery();
        query.set('limit', '200');
        if (after !== undefined) query.set('ID_proyecto', `gt.${after}`);
        const page = await request(`proyectos?${query}`, { validate: projectRows });
        if (page.length === 0) return projects;
        if (page.at(-1).id === after) {
          const error = new Error('No se pudo paginar el catálogo de proyectos en Supabase.');
          error.code = 'TASKY_CATALOG_UNAVAILABLE';
          throw error;
        }
        projects.push(...page);
        after = page.at(-1).id;
      }
    },
    async createProject(id, name, areasDoc) {
      await writeProject(id, name ?? 'Tasky', areasDoc);
      return { id };
    },
    async getAreas(id) {
      const project = await readProject(id);
      return project && { areas: project.areas, activeAreaId: project.activeAreaId };
    },
    saveAreas: (id, areasDoc) => writeProject(id, null, areasDoc),
    async getProjectName(id) {
      const project = await readProject(id);
      return project?.projectName ?? null;
    },
    async projectExists(id) {
      const query = projectQuery(id);
      const projects = await request(`proyectos?${query}`, { validate: projectRows });
      return projects.length > 0;
    },
  };
}
