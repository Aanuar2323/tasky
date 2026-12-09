'use client';

import { useEffect, useState, useTransition } from 'react';

const clave = 'tasky-lab-invitacion';

export function Invitacion({autenticado, entrada = false}:{autenticado:boolean;entrada?:boolean}) {
  const [prueba, guardar] = useState('');
  const [error, informar] = useState('');
  const [pendiente, iniciar] = useTransition();

  useEffect(() => {
    async function capturar() {
      const fragmento = location.hash.slice(1);
      if (fragmento) {
        history.replaceState(history.state, '', location.pathname + location.search);
        sessionStorage.removeItem(clave);
        if (!/^[a-f0-9]{64}$/.test(fragmento)) {
          informar('El enlace de invitación es inválido.');
          return;
        }
        const huella = await crypto.subtle.digest('SHA-256', new TextEncoder().encode(fragmento));
        sessionStorage.setItem(clave, Array.from(new Uint8Array(huella), n => n.toString(16).padStart(2,'0')).join(''));
      }
      if (entrada) {
        location.replace('/laboratorio/cuenta');
        return;
      }
      guardar(sessionStorage.getItem(clave) ?? '');
    }
    capturar().catch(() => informar('No se pudo guardar la invitación en esta pestaña.'));
  }, [entrada]);

  return <>
    {error && <p role="alert">{error}</p>}
    {prueba && (autenticado ? <button type="button" disabled={pendiente} aria-busy={pendiente} onClick={() => iniciar(async () => {
      try {
        const respuesta = await fetch('/laboratorio/cuenta/canjear', {
          method:'POST', headers:{'Content-Type':'application/json'}, body:JSON.stringify({prueba}),
        });
        const resultado = await respuesta.json();
        if (resultado.organizacion) {
          sessionStorage.removeItem(clave);
          location.assign('/laboratorio/cuenta?organizacion=' + resultado.organizacion);
        } else informar(resultado.error ?? 'No se pudo aceptar la invitación.');
      } catch { informar('No se pudo aceptar la invitación. Inténtalo de nuevo.'); }
    })}>{pendiente?'Aceptando…':'Aceptar invitación'}</button> : <p role="status">Inicia sesión en esta pestaña para aceptar la invitación.</p>)}
  </>;
}
