import { habilitar } from '../laboratorio/cuenta/cliente';
import { Invitacion } from '../laboratorio/cuenta/invitacion';

export const dynamic = 'force-dynamic';

export default function EntradaInvitacion() {
  habilitar();
  return <main><h1>Invitación</h1><Invitacion autenticado={false} entrada/></main>;
}
