const uuid = /^[0-9a-f]{8}-(?:[0-9a-f]{4}-){3}[0-9a-f]{12}$/i;

export function crearVerificadorSupabase({ urlProyecto, clavePublicable, fetchImpl = fetch }) {
  const origen = new URL(urlProyecto);
  if (origen.protocol !== 'https:' || origen.username || origen.password ||
      origen.search || origen.hash || origen.pathname !== '/') {
    throw new Error('Se requiere el origen HTTPS del proyecto');
  }
  if (!/^sb_publishable_[A-Za-z0-9_-]+$/.test(clavePublicable)) {
    throw new Error('Se requiere una clave publicable');
  }
  const endpoint = new URL('/auth/v1/user', origen);
  return async function verificar(token) {
    const respuesta = await fetchImpl(endpoint, {
      headers: { apikey: clavePublicable, Authorization: `Bearer ${token}` },
      redirect: 'error',
      signal: AbortSignal.timeout(5000),
    });
    if (respuesta.status === 401 || respuesta.status === 403) return null;
    if (!respuesta.ok) throw new Error('Proveedor de identidad no disponible');
    const usuario = await respuesta.json();
    if (typeof usuario?.id !== 'string' || !uuid.test(usuario.id)) {
      throw new Error('Respuesta de identidad inválida');
    }
    return Object.freeze({ idUsuario: usuario.id });
  };
}

export function exigirSesion(verificar) {
  return async function sesion(req, res, next) {
    const credencial = /^Bearer ([A-Za-z0-9._~+/-]+=*)$/i.exec(req.get('authorization') ?? '');
    if (!credencial) return res.sendStatus(401);
    let actor;
    try {
      actor = await verificar(credencial[1]);
    } catch {
      return res.sendStatus(503);
    }
    if (!actor) return res.sendStatus(401);
    res.locals.actor = actor;
    return next();
  };
}
