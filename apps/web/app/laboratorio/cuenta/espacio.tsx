import { cliente, ruta } from './cliente';
import { escribir } from './escribir';
import { Boton } from './boton';
import { Invitador } from './invitador';

type Proyecto = {id:string;nombre:string;areas:{id:string;nombre:string}[]};
type Chat = {ID_chat:string;DS_nombre:string};
type Texto = {ID_regla?:string;ID_contexto?:string;DS_nombre:string;DS_contenido:string;NU_orden:number};
type Mensaje = {ID_mensaje:string;CD_rol:string;DS_contenido:string};

export async function Espacio({org,proyecto,area,chat}: {
  org:number; proyecto?:string; area?:string; chat?:string;
}) {
  const db = await cliente();
  const catalogo = await db.rpc('catalogoCompartido',{org});
  if (catalogo.error) return <p role="alert">El catálogo no está disponible.</p>;
  const roles = await db.rpc('listarRolesInvitables',{org});
  const proyectos = (catalogo.data ?? []) as Proyecto[];
  const actual = proyectos.find(p=>p.id===proyecto);
  const seleccion = actual?.areas.find(a=>a.id===area);
  const enlace = (params: Record<string,string>) =>
    ruta+'?'+new URLSearchParams({organizacion:String(org),...params});
  const alcance = actual && seleccion ? {org,proyecto:actual.id,area:seleccion.id} : null;
  const [chats, reglas, contexto] = alcance ? await Promise.all([
    db.rpc('listarChatsV2',alcance),
    db.rpc('listarreglasArea',alcance),
    db.rpc('listarcontextoArea',alcance),
  ]) : [null,null,null];
  const lista = (chats?.data ?? []) as Chat[];
  const privado = lista.find(c=>c.ID_chat===chat);
  const mensajes = actual && seleccion && privado
    ? await db.rpc('mensajesChatV2',{org,proyecto:actual.id,area:seleccion.id,chat:privado.ID_chat})
    : null;
  const formulario = (modo:string, etiqueta:string, boton:string, ids:Record<string,string>={}) =>
    <form action={escribir}>
      <input type="hidden" name="organizacion" value={org}/>
      <input type="hidden" name="modo" value={modo}/>
      {Object.entries(ids).map(([key,value])=><input key={key} type="hidden" name={key} value={value}/>)}
      <label>{etiqueta}{modo==='mensaje'
        ? <textarea name="valor" required maxLength={65536}/>
        : <input name="valor" required maxLength={120}/>}</label>
      <Boton texto={boton}/>
    </form>;
  return <section aria-label="Espacio de trabajo">
    {roles.error ? <p role="alert">No se pudieron consultar los roles invitables.</p> :
      <Invitador key={org} org={org} roles={roles.data ?? []}/>}
    <h2>Proyectos y áreas</h2>
    {!proyectos.length && <p>Aún no hay proyectos.</p>}
    {formulario('proyecto','Nombre del proyecto','Crear proyecto')}
    <ul>{proyectos.map(p=><li key={p.id}><a href={enlace({proyecto:p.id})}>{p.nombre}</a>
      <ul>{p.areas.map(a=><li key={a.id}><a href={enlace({proyecto:p.id,area:a.id})}
        aria-current={actual?.id===p.id && seleccion?.id===a.id ? 'page' : undefined}>{a.nombre}</a></li>)}</ul>
    </li>)}</ul>
    {actual && formulario('area','Nombre del área','Crear área',{proyecto:actual.id})}
    {area && !seleccion && <p role="alert">El área ya no está disponible.</p>}
    {actual && seleccion && <>
      {([['Reglas',reglas],['Contexto',contexto]] as const).map(([titulo,resultado])=><section key={titulo}>
        <h2>{titulo}</h2>
        {resultado?.error ? <p role="alert">No se pudo cargar este contenido.</p> :
          !(resultado?.data?.length) ? <p>No hay contenido compartido.</p> :
          <ul>{(resultado.data as Texto[]).map(t=><li key={t.ID_regla ?? t.ID_contexto}>
            <form action={escribir}>
              <input type="hidden" name="organizacion" value={org}/>
              <input type="hidden" name="proyecto" value={actual.id}/>
              <input type="hidden" name="area" value={seleccion.id}/>
              <input type="hidden" name="modo" value={titulo==='Reglas'?'reglasArea':'contextoArea'}/>
              <input type="hidden" name="item" value={t.ID_regla ?? t.ID_contexto}/>
              <label>Nombre de {titulo}<input name="valor" defaultValue={t.DS_nombre} required maxLength={120}/></label>
              <label>Contenido de {titulo}<textarea name="contenido" defaultValue={t.DS_contenido} maxLength={65536}/></label>
              <label>Orden de {titulo}<input name="orden" type="number" defaultValue={t.NU_orden} min={0} max={999999999} required/></label>
              <button name="accion" value="guardar">Guardar</button>
              <button name="accion" value="baja">Desactivar</button>
            </form>
          </li>)}</ul>}
        <form action={escribir}>
          <input type="hidden" name="organizacion" value={org}/>
          <input type="hidden" name="proyecto" value={actual.id}/>
          <input type="hidden" name="area" value={seleccion.id}/>
          <input type="hidden" name="modo" value={titulo==='Reglas'?'reglasArea':'contextoArea'}/>
          <label>Nueva entrada de {titulo}<input name="valor" required maxLength={120}/></label>
          <label>Contenido nuevo de {titulo}<textarea name="contenido" maxLength={65536}/></label>
          <label>Orden nuevo de {titulo}<input name="orden" type="number" defaultValue={0} min={0} max={999999999} required/></label>
          <button name="accion" value="guardar">Añadir {titulo}</button>
        </form>
      </section>)}
      <h2>Mis chats en {seleccion.nombre}</h2>
      {chats?.error ? <p role="alert">Los chats no están disponibles.</p> : !lista.length && <p>Aún no hay chats.</p>}
      {formulario('chat','Nombre del chat','Crear chat privado',{proyecto:actual.id,area:seleccion.id})}
      <ul>{lista.map(c=><li key={c.ID_chat}><a href={enlace({proyecto:actual.id,area:seleccion.id,chat:c.ID_chat})}>{c.DS_nombre}</a></li>)}</ul>
    </>}
    {actual && seleccion && privado && <>
      <h3>{privado.DS_nombre}</h3>
      <p>El asistente aún no responde en el laboratorio.</p>
      {formulario('mensaje','Mensaje','Enviar mensaje',{proyecto:actual.id,area:seleccion.id,chat:privado.ID_chat})}
      {mensajes?.error && <p role="alert">Los mensajes no están disponibles.</p>}
      <ul>{((mensajes?.data ?? []) as Mensaje[]).map(m=><li key={m.ID_mensaje}>{m.CD_rol}: {m.DS_contenido}</li>)}</ul>
    </>}
  </section>;
}
