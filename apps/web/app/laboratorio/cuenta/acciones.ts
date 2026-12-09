'use server';
import { redirect } from 'next/navigation';
import { cliente, habilitar, retorno, ruta } from './cliente';

export async function enviar(form: FormData) {
  habilitar();
  const modo = String(form.get('modo'));
  const correo = String(form.get('correo') ?? '').trim();
  const clave = String(form.get('clave') ?? '');
  let destino = ruta + '?aviso=error';
  try {
    const db = await cliente(true);
    if (modo === 'salir') {
      const {error} = await db.auth.signOut({scope:'local'});
      if (!error) destino = ruta;
    } else if (modo === 'crear') {
      const nombre = form.get('nombre');
      const {data:{user}} = await db.auth.getUser();
      if (user && typeof nombre === 'string' && nombre.trim() && nombre.length <= 200) {
        const {data,error} = await db.rpc('crearOrganizacion', {nombre:nombre.trim()});
        if (!error && Number.isSafeInteger(data) && data > 0) destino = ruta + '?organizacion=' + data;
      }
    } else if (modo === 'nueva' && clave.length >= 8 && clave.length <= 128) {
      const {error} = await db.auth.updateUser({password:clave});
      if (!error) destino = ruta;
    } else if (correo.length <= 254 && /^[^\s@]+@[^\s@]+\.[^\s@]+$/.test(correo)) {
      if (modo === 'recuperar') {
        const {error} = await db.auth.resetPasswordForEmail(correo,{redirectTo:retorno()+'?flujo=recuperar'});
        if (!error) destino = ruta + '?aviso=correo';
      } else if (clave.length <= 128 && clave && (modo === 'entrar' || (modo === 'alta' && clave.length >= 8))) {
        const resultado = modo === 'alta'
          ? await db.auth.signUp({email:correo,password:clave,options:{emailRedirectTo:retorno()}})
          : await db.auth.signInWithPassword({email:correo,password:clave});
        if (!resultado.error) destino = resultado.data.session ? ruta : ruta+'?aviso=correo';
      }
    }
  } catch { /* El formulario muestra un mensaje genérico sin incluir credenciales. */ }
  redirect(destino);
}
