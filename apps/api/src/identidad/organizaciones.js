import { Router } from 'express';
import { crearVerificadorSupabase, exigirSesion } from './sesion.js';

class SesionInvalida extends Error {}
class EntradaInvalida extends Error {}

export function crearClienteOrganizaciones({ urlProyecto, clavePublicable, fetchImpl = fetch }) {
  const origen = new URL(urlProyecto);
  if (origen.protocol !== 'https:' || origen.username || origen.password ||
      origen.pathname !== '/' || origen.search || origen.hash ||
      !/^sb_publishable_[A-Za-z0-9_-]+$/.test(clavePublicable)) {
    throw new Error('Configuración de organizaciones inválida');
  }

  async function consultar(nombre, authorization, cuerpo) {
    const respuesta = await fetchImpl(new URL('/rest/v1/rpc/' + nombre, origen), {
      method: 'POST',
      redirect: 'error',
      signal: AbortSignal.timeout(5000),
      headers: {
        authorization,
        apikey: clavePublicable,
        'Content-Profile': 'public',
        'Content-Type': 'application/json',
      },
      body: JSON.stringify(cuerpo),
    });
    if (respuesta.status === 401 || respuesta.status === 403) throw new SesionInvalida();
    if (respuesta.status === 400) {
      const error = await respuesta.json().catch(() => null);
      if (error?.code === 'P0001') throw new EntradaInvalida();
    }
    if (!respuesta.ok) throw new Error('Servicio de organizaciones no disponible');
    return respuesta.json();
  }

  return {
    async listar(authorization) {
      const organizaciones = await consultar('misOrganizaciones', authorization, {});
      if (!Array.isArray(organizaciones) || !organizaciones.every(o =>
        Number.isSafeInteger(o.ID_organizacion) && o.ID_organizacion > 0 &&
        typeof o.DS_nombre === 'string'
      )) throw new Error('Respuesta de organizaciones inválida');
      return organizaciones.map(({ ID_organizacion, DS_nombre }) => ({ ID_organizacion, DS_nombre }));
    },
    async crear(authorization, nombre) {
      const id = await consultar('crearOrganizacion', authorization, { nombre });
      if (!Number.isSafeInteger(id) || id < 1) throw new Error('Respuesta de organizaciones inválida');
      return id;
    },
  };
}

// El llamador monta este router explícitamente en un laboratorio.
export function crearRouterOrganizacionesLaboratorio(configuracion) {
  const verificar = crearVerificadorSupabase(configuracion);
  const cliente = crearClienteOrganizaciones(configuracion);
  const router = Router();
  router.use((req, res, next) => {
    res.set('Cache-Control', 'no-store');
    next();
  });
  router.use(exigirSesion(verificar));

  const responderError = (error, res) => {
    if (error instanceof SesionInvalida) return res.sendStatus(401);
    if (error instanceof EntradaInvalida) return res.sendStatus(400);
    return res.sendStatus(503);
  };

  router.get('/', async (req, res) => {
    try {
      return res.json(await cliente.listar(req.get('authorization')));
    } catch (error) {
      return responderError(error, res);
    }
  });

  router.post('/', async (req, res) => {
    const nombre = req.body?.nombre;
    if (typeof nombre !== 'string' || !nombre.trim() || nombre.length > 200) {
      return res.sendStatus(400);
    }
    try {
      const id = await cliente.crear(req.get('authorization'), nombre.trim());
      return res.status(201).json({ ID_organizacion: id });
    } catch (error) {
      return responderError(error, res);
    }
  });

  return router;
}
