'use server';

import { redirect } from 'next/navigation';
import { cliente, habilitar, ruta } from './cliente';

const idValido = /^[A-Za-z0-9_-]{1,64}$/;

export async function escribir(form: FormData) {
  habilitar();
  const orgTexto = String(form.get('organizacion') ?? '');
  const org = Number(orgTexto);
  if (!/^[1-9][0-9]*$/.test(orgTexto) || org > 2147483647) redirect(ruta);
  const url = new URLSearchParams({organizacion:orgTexto});
  const proyecto = String(form.get('proyecto') ?? '');
  const area = String(form.get('area') ?? '');
  const chat = String(form.get('chat') ?? '');
  const modo = form.get('modo');
  const valor = form.get('valor');
  if (idValido.test(proyecto)) url.set('proyecto',proyecto);
  if (idValido.test(area)) url.set('area',area);
  if (idValido.test(chat)) url.set('chat',chat);
  let guardado = false;
  try {
    const db = await cliente(true);
    const {data:{user}} = await db.auth.getUser();
    const membresias = user && await db.rpc('misOrganizaciones');
    if (membresias && !membresias.error && membresias.data?.some((o:{ID_organizacion:number})=>o.ID_organizacion===org)
        && typeof valor==='string' && valor.trim()) {
      const nombre = valor.trim();
      const nombreValido = Array.from(nombre).length<=120;
      if (modo==='proyecto' && nombreValido) {
        const {data,error}=await db.rpc('crearProyectoV2',{org,nombre});
        if (!error && typeof data==='string' && idValido.test(data)) {
          url.set('proyecto',data);
          url.delete('area');
          url.delete('chat');
          guardado=true;
        }
      } else if (modo==='area' && nombreValido && idValido.test(proyecto)) {
        const {data,error}=await db.rpc('crearAreaV2',{org,proyecto,nombre});
        if (!error && typeof data==='string' && idValido.test(data)) {
          url.set('area',data);
          url.delete('chat');
          guardado=true;
        }
      } else if (modo==='chat' && nombreValido && idValido.test(proyecto) && idValido.test(area)) {
        const {data,error}=await db.rpc('crearChatV2',{org,proyecto,area,nombre});
        if (!error && typeof data==='string' && idValido.test(data)) {
          url.set('chat',data);
          guardado=true;
        }
      } else if ((modo==='reglasArea' || modo==='contextoArea') && idValido.test(proyecto) && idValido.test(area)) {
        const item=String(form.get('item') ?? '');
        const contenido=form.get('contenido');
        const ordenTexto=String(form.get('orden') ?? '');
        const accion=form.get('accion');
        if ((item==='' || /^[0-9a-f]{8}-(?:[0-9a-f]{4}-){3}[0-9a-f]{12}$/i.test(item)) &&
            nombreValido && typeof contenido==='string' && Buffer.byteLength(contenido)<=65536 &&
            /^(0|[1-9][0-9]{0,8})$/.test(ordenTexto) && (accion==='guardar' || (accion==='baja' && item))) {
          const {error}=await db.rpc(modo==='reglasArea' ? 'guardarreglasArea' : 'guardarcontextoArea',{
            org,proyecto,area,item:item || null,nombre,contenido,orden:Number(ordenTexto),activo:accion==='guardar',
          });
          guardado=!error;
        }
      } else if (modo==='mensaje' && idValido.test(proyecto) && idValido.test(area) && idValido.test(chat)
                 && Buffer.byteLength(valor)<=65536) {
        const {error}=await db.rpc('anexarMensajeUsuarioV2',{org,proyecto,area,chat,contenido:valor});
        guardado=!error;
      }
    }
  } catch { /* El laboratorio muestra un mensaje genérico. */ }
  if (!guardado) url.set('aviso','error');
  redirect(ruta+'?'+url);
}
