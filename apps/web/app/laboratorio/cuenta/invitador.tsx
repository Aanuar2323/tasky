'use client';
import { useState } from 'react';

type Rol = { CD_rol:string; DS_nombre:string };
export function Invitador({org,roles}:{org:number;roles:Rol[]}) {
  const [enlace, setEnlace] = useState('');
  const [mensaje, setMensaje] = useState('');
  const [ocupado, setOcupado] = useState(false);
  if (!roles.length) return null;
  return <section>
    <h2>Invitar a la organización</h2>
    <form onSubmit={async evento=>{
      evento.preventDefault();
      setEnlace(''); setMensaje(''); setOcupado(true);
      const datos = new FormData(evento.currentTarget);
      try {
        const r = await fetch('/laboratorio/cuenta/emitir',{
          method:'POST', cache:'no-store', headers:{'Content-Type':'application/json'},
          body:JSON.stringify({org,rol:datos.get('rol'),correo:datos.get('correo')}),
        });
        if (!r.ok) throw new Error();
        const {token}=await r.json();
        if (typeof token !== 'string' || !/^[a-f0-9]{64}$/.test(token)) throw new Error();
        setEnlace(location.origin+'/invitacion#'+token);
      } catch { setMensaje('No se pudo emitir la invitación.'); }
      finally { setOcupado(false); }
    }}>
      <label>Correo de la persona<input name="correo" type="email" required maxLength={254}/></label>
      <label>Rol<select name="rol" required defaultValue="">
        <option value="" disabled>Seleccionar rol</option>
        {roles.map(r=><option key={r.CD_rol} value={r.CD_rol}>{r.DS_nombre}</option>)}
      </select></label>
      <button type="submit" disabled={ocupado}>{ocupado?'Creando…':'Crear invitación'}</button>
    </form>
    {mensaje && <p role="alert">{mensaje}</p>}
    {enlace && <div>
      <label>Enlace de invitación<input readOnly value={enlace}/></label>
      <button type="button" onClick={async()=>{
        try { await navigator.clipboard.writeText(enlace); setMensaje('Enlace copiado.'); }
        catch { setMensaje('Selecciona y copia el enlace.'); }
      }}>Copiar enlace</button>
    </div>}
  </section>;
}
