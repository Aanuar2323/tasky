'use client';
import { useFormStatus } from 'react-dom';
export function Boton({texto}:{texto:string}) {
  const {pending}=useFormStatus();
  return <button type="submit" disabled={pending} aria-busy={pending}>{pending?'Procesando…':texto}</button>;
}
