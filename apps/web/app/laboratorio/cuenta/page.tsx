import { Invitacion } from './invitacion';
import { cliente, habilitar, ruta } from './cliente';
import { enviar } from './acciones';
import { Boton } from './boton';
import { Espacio } from './espacio';
import styles from './panel.module.css';

export const dynamic = 'force-dynamic';
type Organizacion = { ID_organizacion:number; DS_nombre:string };
export default async function Cuenta({searchParams}:{searchParams:Promise<{modo?:string;aviso?:string;organizacion?:string;proyecto?:string;area?:string;chat?:string}>}) {
  habilitar();
  const {modo,aviso,organizacion,proyecto,area,chat} = await searchParams;
  let usuario: string | undefined;
  let organizaciones: Organizacion[] = [];
  let fallo = false;
  try {
    const db = await cliente();
    const {data,error} = await db.auth.getUser();
    if (error && error.name !== 'AuthSessionMissingError') fallo = true;
    usuario = data.user?.id;
    if (usuario) {
      const lista = await db.rpc('misOrganizaciones');
      if (lista.error) fallo = true;
      else organizaciones = lista.data ?? [];
    }
  } catch { fallo = true; }
  const actual = organizaciones.find(o=>organizacion===String(o.ID_organizacion));
  const accion = usuario ? 'nueva' : modo==='alta' || modo==='recuperar' ? modo : 'entrar';
  const titulos = {entrar:'Iniciar sesión',alta:'Crear cuenta',recuperar:'Recuperar contraseña',nueva:'Cambiar contraseña'};
  const selector = usuario && modo !== 'nueva';
  return <main className={styles.panel}>
    <p>Laboratorio: archivos y respuestas de IA no están habilitados.</p>
    <h1>{selector?'Mis organizaciones':titulos[accion]}</h1>
    {(fallo || aviso==='error') && <p role="alert">No se pudo completar la operación. Inténtalo de nuevo.</p>}
    {aviso==='correo' && <p role="status">Si corresponde, recibirás un enlace en tu correo.</p>}
    <Invitacion autenticado={Boolean(usuario)}/>
    {selector ? <>
      {organizaciones.length ? <form action={ruta} method="get">
        <label>Organización<select name="organizacion" required defaultValue={actual?.ID_organizacion ?? ''}>
          <option value="" disabled>Seleccionar organización</option>
          {organizaciones.map(o=><option key={o.ID_organizacion} value={o.ID_organizacion}>{o.DS_nombre}</option>)}
        </select></label><Boton texto="Seleccionar"/>
        {actual && <p role="status">Organización seleccionada: {actual.DS_nombre}</p>}
      </form> : !fallo && <p>Todavía no perteneces a ninguna organización.</p>}
      {organizacion && !actual && !fallo && <p role="alert">La organización seleccionada ya no está disponible.</p>}
      {!fallo && <form action={enviar}>
        <input type="hidden" name="modo" value="crear"/>
        <label>Nombre de la organización<input name="nombre" required maxLength={200}/></label>
        <Boton texto="Crear organización"/>
      </form>}
      {actual && <Espacio org={actual.ID_organizacion} proyecto={proyecto} area={area} chat={chat}/>}
      <form action={enviar}><input type="hidden" name="modo" value="salir"/><Boton texto="Cerrar sesión"/></form>
    </> : <>
      <form action={enviar} key={accion}><input type="hidden" name="modo" value={accion}/>
        {accion!=='nueva' && <label>Correo electrónico<input name="correo" type="email" required maxLength={254} autoComplete="email"/></label>}
        {accion!=='recuperar' && <label>Contraseña<input name="clave" type="password" required minLength={accion==='entrar'?1:8} maxLength={128} autoComplete={accion==='entrar'?'current-password':'new-password'}/></label>}
        <Boton texto={accion==='recuperar'?'Solicitar enlace':titulos[accion]}/>
      </form>
      {!usuario && <nav aria-label="Acceso">{(['entrar','alta','recuperar'] as const).filter(x=>x!==accion).map(x=><a key={x} href={ruta+'?modo='+x}>{titulos[x]}</a>)}</nav>}
    </>}
  </main>;
}
