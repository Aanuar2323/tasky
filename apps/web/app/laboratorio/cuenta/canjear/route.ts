import { cliente, habilitar, retorno } from '../cliente';

export async function POST(request: Request) {
  habilitar();
  const responder = (datos: object, status = 200) =>
    Response.json(datos, {status, headers:{'Cache-Control':'no-store'}});
  if (request.headers.get('origin') !== new URL(retorno()).origin) return responder({},403);
  const cuerpo = await request.json().catch(() => null);
  const prueba = cuerpo?.prueba;
  if (typeof prueba !== 'string' || !/^[a-f0-9]{64}$/.test(prueba)) return responder({error:'Invitación inválida.'},400);
  try {
    const db = await cliente(true);
    const {data:{user}} = await db.auth.getUser();
    if (!user) return responder({error:'Inicia sesión para aceptar la invitación.'},401);
    const {data,error} = await db.rpc('canjearInvitacion', {prueba});
    if (error?.code === 'P0001') return responder({error:'La invitación ya no está disponible.'},400);
    if (!error && Number.isSafeInteger(data) && data > 0) return responder({organizacion:data});
  } catch { /* Los detalles del proveedor no se muestran. */ }
  return responder({error:'No se pudo aceptar la invitación. Inténtalo de nuevo.'},503);
}
