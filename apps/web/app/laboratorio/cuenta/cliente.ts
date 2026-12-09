import { createServerClient } from '@supabase/ssr';
import { cache } from 'react';
import { cookies } from 'next/headers';
import { notFound } from 'next/navigation';

export const ruta = '/laboratorio/cuenta';
export function laboratorioActivo() {
  return process.env.TASKY_LAB_CUENTA === '1' &&
    (process.env.NODE_ENV === 'development' ||
      (process.env.TASKY_LAB_BUILD_INTEGRACION === '1' && process.env.TASKY_LAB_WEB_ORIGIN === 'http://127.0.0.1:3350'));
}
export function habilitar() {
  if (!laboratorioActivo()) notFound();
}
function origenLocal(valor: string) {
  const url = new URL(valor);
  if (!['http:', 'https:'].includes(url.protocol) || !['localhost','127.0.0.1','[::1]'].includes(url.hostname)
    || url.origin !== valor) throw new Error('El laboratorio requiere un origen local');
  return url.origin;
}
export function retorno() {
  return origenLocal(process.env.TASKY_LAB_WEB_ORIGIN ?? 'http://localhost:3000') + ruta + '/confirmar';
}

export function cliente(escritura = false) {
  return escritura ? crearCliente(true) : clienteLectura();
}

const clienteLectura = cache(() => crearCliente(false));

async function crearCliente(escritura: boolean) {
  habilitar();
  const jar = await cookies();
  return clienteConCookies({
    getAll: () => jar.getAll(),
    setAll: (items) => {
      if (escritura) for (const {name,value,options} of items) jar.set(name,value,options);
    },
  });
}

export function clienteConCookies(cookies: Parameters<typeof createServerClient>[2]['cookies']) {
  const key = process.env.TASKY_LAB_PUBLICABLE;
  if (!key?.startsWith('sb_publishable_')) throw new Error('Configura la clave publicable local');
  return createServerClient(origenLocal(process.env.TASKY_LAB_SUPABASE_ORIGIN ?? 'http://127.0.0.1:54321'), key, {
    cookieOptions: { name: 'tasky-lab-auth', sameSite: 'lax', httpOnly: true },
    cookies,
    global: { fetch: fetchLaboratorio },
  });
}

// Compartir únicamente la solicitud en curso de rotación de una misma sesión.
const renovaciones = new Map<string, Promise<Response>>();

async function fetchLaboratorio(input: RequestInfo | URL, init?: RequestInit) {
  const url = new URL(input instanceof Request ? input.url : input);
  if (url.pathname !== '/auth/v1/token' || url.searchParams.get('grant_type') !== 'refresh_token' ||
      typeof init?.body !== 'string') return fetch(input, { ...init, cache: 'no-store' });
  const clave = url.href + '\n' + init.body;
  let pendiente = renovaciones.get(clave);
  if (!pendiente) {
    pendiente = fetch(input, { ...init, cache: 'no-store' }).then(async respuesta =>
      new Response(await respuesta.arrayBuffer(), { status: respuesta.status, headers: respuesta.headers })
    ).finally(() => renovaciones.delete(clave));
    renovaciones.set(clave, pendiente);
  }
  return (await pendiente).clone();
}
