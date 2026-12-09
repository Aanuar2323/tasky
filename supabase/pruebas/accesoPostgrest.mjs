// Solo red Docker interna con GoTrue autoconfirmado y PostgREST en public.
import assert from 'node:assert/strict';
import { createHash, randomUUID } from 'node:crypto';
const auth = 'http://tasky-qa-auth:9999';
const rest = 'http://tasky-qa-rest:3000';
async function alta() {
  const email = randomUUID()+'@example.invalid';
  const res = await fetch(auth+'/signup',{method:'POST',headers:{'Content-Type':'application/json'},
    body:JSON.stringify({email,password:randomUUID()})});
  assert.equal(res.status,200);
  const {access_token: token}=await res.json();
  assert.ok(token);
  return {email,token};
}
async function rpc(actor,nombre,body={}) {
  return fetch(rest+'/rpc/'+nombre,{method:'POST',headers:{'Content-Type':'application/json',
    ...(actor && {authorization:'Bearer '+actor.token})},body:JSON.stringify(body)});
}
const a=await alta(), b=await alta();
assert.equal((await rpc(null,'misOrganizaciones')).ok,false);
assert.deepEqual(await (await rpc(b,'misOrganizaciones')).json(),[]);
const creada=await rpc(a,'crearOrganizacion',{nombre:'Prueba local'});
assert.equal(creada.status,200);
const org=await creada.json();
const invitacion=await rpc(a,'emitirInvitacion',{org,rol:'miembro',correo:b.email});
assert.equal(invitacion.status,200);
const [{token}]=await invitacion.json();
const prueba=createHash('sha256').update(token).digest('hex');
assert.equal(await (await rpc(b,'canjearInvitacion',{prueba})).json(),org);
assert.deepEqual(await (await rpc(b,'misOrganizaciones')).json(),[{ID_organizacion:org,DS_nombre:'Prueba local'}]);
console.log('Auth + PostgREST: alta, aislamiento, emisión, canje y listado verificados');
