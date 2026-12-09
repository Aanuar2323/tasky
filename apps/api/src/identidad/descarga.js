import { Router } from 'express';
import { Readable } from 'node:stream';
import { pipeline } from 'node:stream/promises';
import { crearVerificadorSupabase, exigirSesion } from './sesion.js';

const identificador = /^[A-Za-z0-9_-]{1,64}$/;

function origenHttps(urlProyecto) {
  const origen = new URL(urlProyecto);
  if (origen.protocol !== 'https:' || origen.username || origen.password ||
      origen.pathname !== '/' || origen.search || origen.hash) {
    throw new Error('Se requiere un origen HTTPS');
  }
  return origen;
}

export function crearResolutorArchivo({ urlProyecto, clavePublicable, fetchImpl = fetch }) {
  const origen = origenHttps(urlProyecto);
  if (!/^sb_publishable_[A-Za-z0-9_-]+$/.test(clavePublicable)) {
    throw new Error('Se requiere una clave publicable');
  }
  const endpoint = new URL('/rest/v1/rpc/resolverArchivoV2', origen);
  return async (authorization, org, proyecto, archivo) => {
    const respuesta = await fetchImpl(endpoint, {
      method: 'POST',
      redirect: 'error',
      signal: AbortSignal.timeout(5000),
      headers: { authorization, apikey: clavePublicable, 'Content-Profile': 'public', 'Content-Type': 'application/json' },
      body: JSON.stringify({ org, proyecto, archivo }),
    });
    if (respuesta.status === 401) return { sesionInvalida: true };
    if (respuesta.status === 403) {
      const error = await respuesta.json().catch(() => null);
      return error?.code === 'PGRST301' ? { sesionInvalida: true } : null;
    }
    if (!respuesta.ok) throw new Error('Servicio de metadatos no disponible');
    const filas = await respuesta.json();
    if (!Array.isArray(filas) || filas.length > 1) throw new Error('Respuesta de metadatos inválida');
    if (filas.length === 0) return null;
    if (!filas[0] || filas[0].ID_archivo !== archivo) throw new Error('Respuesta de metadatos inválida');
    return filas[0];
  };
}

// Este transporte solo obtiene bytes. La autorización se realiza antes con el JWT.
export function crearTransporteStorage({ urlProyecto, credencialServidor, fetchImpl = fetch }) {
  const origen = origenHttps(urlProyecto);
  if (typeof credencialServidor !== 'string' || !credencialServidor || /[\r\n]/.test(credencialServidor)) {
    throw new Error('Credencial de transporte inválida');
  }
  return async (clave, signal) => {
    const endpoint = new URL('/storage/v1/object/tasky-archivos-v2/' + clave, origen);
    const respuesta = await fetchImpl(endpoint, {
      headers: { Authorization: 'Bearer ' + credencialServidor, apikey: credencialServidor },
      redirect: 'error',
      signal,
    });
    if (!respuesta.ok || !respuesta.body) throw new Error('Almacenamiento no disponible');
    return Readable.fromWeb(respuesta.body);
  };
}

export function crearRouterDescargaLaboratorio(configuracion, obtenerBytes) {
  const verificar = crearVerificadorSupabase(configuracion);
  const resolver = crearResolutorArchivo(configuracion);
  if (typeof obtenerBytes !== 'function') throw new Error('Falta transporte de archivos');
  const router = Router();
  router.use((req, res, next) => {
    res.set({ 'Cache-Control': 'private, no-store', 'X-Content-Type-Options': 'nosniff' });
    next();
  });
  router.use(exigirSesion(verificar));
  router.get('/:org/:proyecto/:archivo', async (req, res) => {
    const { org, proyecto, archivo } = req.params;
    if (!/^[1-9][0-9]*$/.test(org) || !Number.isSafeInteger(Number(org)) ||
        Number(org) > 2147483647 || !identificador.test(proyecto) || !identificador.test(archivo)) {
      return res.sendStatus(400);
    }
    let metadatos;
    try {
      metadatos = await resolver(req.get('authorization'), Number(org), proyecto, archivo);
    } catch {
      return res.sendStatus(503);
    }
    if (metadatos?.sesionInvalida) return res.sendStatus(401);
    if (!metadatos) return res.sendStatus(404);

    const controlador = new AbortController();
    const cancelar = () => controlador.abort();
    res.once('close', cancelar);
    try {
      const clave = `organizaciones/${org}/proyectos/${proyecto}/archivos/${archivo}`;
      const bytes = await obtenerBytes(clave, AbortSignal.any([controlador.signal, AbortSignal.timeout(30000)]));
      res.set({ 'Content-Type': 'application/octet-stream', 'Content-Disposition': 'attachment; filename="archivo"' });
      await pipeline(bytes, res);
    } catch {
      if (!res.headersSent && !res.destroyed) return res.sendStatus(503);
      if (!res.destroyed) res.destroy();
    } finally {
      res.off('close', cancelar);
    }
  });
  return router;
}
