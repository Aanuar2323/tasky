import { NextResponse, type NextRequest } from 'next/server';
import { clienteConCookies, laboratorioActivo } from './app/laboratorio/cuenta/cliente';

export async function proxy(request: NextRequest) {
  let response = NextResponse.next({ request });
  if (!laboratorioActivo()) return response;
  if (request.method !== 'GET' || request.nextUrl.pathname.endsWith('/confirmar')) {
    response.headers.set('Cache-Control','private, no-store');
    return response;
  }
  try {
    const db = clienteConCookies({
      getAll: () => request.cookies.getAll(),
      setAll: cookies => {
        for (const {name,value} of cookies) request.cookies.set(name,value);
        response = NextResponse.next({ request });
        for (const {name,value,options} of cookies) response.cookies.set(name,value,options);
      },
    });
    await db.auth.getUser();
  } catch { /* La página presenta el estado de sesión. */ }
  response.headers.set('Cache-Control','private, no-store');
  return response;
}
export const config = { matcher: '/laboratorio/cuenta/:path*' };
