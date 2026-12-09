import { cliente, habilitar, retorno } from '../cliente';

export async function POST(request: Request) {
  habilitar();
  const respuesta = (objeto: object, status = 200) => Response.json(objeto, {
    status, headers: { 'Cache-Control': 'private, no-store', 'Referrer-Policy':'no-referrer' },
  });
  if (request.headers.get('origin') !== new URL(retorno()).origin) return respuesta({},403);
  const datos = await request.json().catch(() => null);
  if (!Number.isInteger(datos?.org) || datos.org < 1 || datos.org > 2147483647 ||
      typeof datos.rol !== 'string' || datos.rol.length > 120 ||
      typeof datos.correo !== 'string' || datos.correo.length > 254) return respuesta({},400);
  try {
    const db = await cliente(true);
    const {data:{user}} = await db.auth.getUser();
    if (!user) return respuesta({},401);
    const {data,error} = await db.rpc('emitirInvitacion',{org:datos.org,rol:datos.rol,correo:datos.correo});
    if (error) return respuesta({},400);
    const token = data?.[0]?.token;
    if (typeof token !== 'string' || !/^[a-f0-9]{64}$/.test(token)) return respuesta({},503);
    return respuesta({token});
  } catch { return respuesta({},503); }
}
