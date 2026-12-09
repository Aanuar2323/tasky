import { cliente, habilitar, ruta } from '../cliente';
export async function GET(request: Request) {
  habilitar();
  const params = new URL(request.url).searchParams;
  const code = params.get('code');
  let valido = false;
  try {
    if (code) valido = !(await (await cliente(true)).auth.exchangeCodeForSession(code)).error;
  } catch { /* Se presenta el mismo error para un enlace no disponible. */ }
  const destino = ruta + (valido ? (params.get('flujo')==='recuperar' ? '?modo=nueva' : '') : '?aviso=error');
  return new Response(null, {
    status: 303,
    headers: { Location: destino, 'Cache-Control': 'private, no-store', 'Referrer-Policy': 'no-referrer' },
  });
}
