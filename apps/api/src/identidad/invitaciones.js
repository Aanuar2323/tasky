import { createHash } from 'node:crypto';
import { Router } from 'express';

class InvitacionInvalida extends Error {}

export function enlaceInvitacion(token) {
  if (!/^[a-f0-9]{64}$/.test(token)) throw new Error('Token inválido');
  return '/invitacion#' + token;
}

// El adaptador RPC debe usar la credencial del solicitante y una clave publicable.
export function crearRouterInvitaciones(exigirSesion, canjearConSesion) {
  const router = Router();
  router.post('/canjear', exigirSesion, async (req, res) => {
    res.set('Cache-Control', 'no-store');
    const token = req.body?.token;
    if (typeof token !== 'string' || !/^[a-f0-9]{64}$/.test(token)) return res.sendStatus(400);
    const prueba = createHash('sha256').update(token).digest('hex');
    try {
      const organizacion = await canjearConSesion(req.get('authorization'), prueba);
      return res.json({ organizacion });
    } catch (error) {
      if (!(error instanceof InvitacionInvalida)) return res.sendStatus(503);
      return res.status(400).json({ error: 'Invitación no disponible' });
    }
  });
  return router;
}

export function crearCanjeSupabase({ urlProyecto, clavePublicable, fetchImpl = fetch }) {
  const origen = new URL(urlProyecto);
  if (origen.protocol !== 'https:' || origen.username || origen.password ||
      origen.pathname !== '/' || origen.search || origen.hash ||
      !/^sb_publishable_[A-Za-z0-9_-]+$/.test(clavePublicable)) {
    throw new Error('Configuración de canje inválida');
  }
  const endpoint = new URL('/rest/v1/rpc/canjearInvitacion', origen);
  return async function canjear(authorization, prueba) {
    const respuesta = await fetchImpl(endpoint, {
      method: 'POST',
      redirect: 'error',
      signal: AbortSignal.timeout(5000),
      headers: {
        authorization, apikey: clavePublicable, 'Content-Profile': 'public',
        'Content-Type': 'application/json',
      },
      body: JSON.stringify({ prueba }),
    });
    if (respuesta.status === 400 && (await respuesta.json()).code === 'P0001') throw new InvitacionInvalida();
    if (!respuesta.ok) throw new Error('Proveedor no disponible');
    const org = await respuesta.json();
    if (!Number.isSafeInteger(org) || org < 1) throw new Error('Respuesta inválida');
    return org;
  };
}
