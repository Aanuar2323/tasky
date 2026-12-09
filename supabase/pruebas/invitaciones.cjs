// BD local nueva, vacía y desechable. Argumentos: directorio del socket, BD y usuario.
const { Client } = require('pg');
const { readFileSync } = require('node:fs');
const { createHash } = require('node:crypto');
const assert = require('node:assert/strict');
const [host, database, user] = process.argv.slice(2);
assert(host?.startsWith('/') && database && user);
const abrir = () => new Client({ host, database, user });
const [admin, a, b] = [abrir(), abrir(), abrir()];
const ids = [1,2,3].map(n => '00000000-0000-4000-8000-00000000000' + n);
const sesion = (c, id) => c.query("select set_config('request.jwt.claim.sub',$1,false)", [id]);
const escalar = async (c, sql, args) => (await c.query(sql,args)).rows[0].valor;
const denegada = promesa => assert.rejects(promesa, /Invitación no disponible/);

async function probar() {
  await Promise.all([admin.connect(), a.connect(), b.connect()]);
  // anon, authenticated y service_role deben existir en el clúster de prueba.
  await admin.query(`create schema auth;
    create table auth.users(id uuid primary key,email text,email_confirmed_at timestamptz);
    create function auth.uid() returns uuid language sql stable as $$
      select nullif(current_setting('request.jwt.claim.sub',true),'')::uuid $$;`);
  for (const nombre of ['20261205213448_crear_organizaciones','20261206000000_identidad_membresias','20261206010000_invitaciones']) {
    await admin.query(readFileSync('supabase/migrations/'+nombre+'.sql','utf8'));
  }
  for (const [i,id] of ids.entries()) await admin.query('insert into auth.users values ($1,$2,now())',[id,i+'@example.invalid']);
  for (const c of [a,b]) await c.query('set role authenticated');
  await sesion(a,ids[0]);
  const org = await escalar(a,'select identidad."crearOrganizacion"(\'Sintética\') as valor');
  const emitir = async (rol='miembro',email='1@example.invalid',tenant=org) => {
    const { rows:[inv] } = await a.query('select * from identidad."emitirInvitacion"($1,$2,$3)',[tenant,rol,email]);
    return { id:inv.ID_invitacion, prueba:createHash('sha256').update(inv.token).digest('hex') };
  };
  const canjear = (c,inv) => escalar(c,'select identidad."canjearInvitacion"($1) as valor',[inv.prueba]);
  const revocar = (c,inv) => c.query('select identidad."revocarInvitacion"($1)',[inv.id]);
  await denegada(emitir('propietario'));
  await sesion(b,ids[2]);
  const otra = await escalar(b,'select identidad."crearOrganizacion"(\'Otra\') as valor');
  await denegada(emitir('miembro','1@example.invalid',otra));
  await admin.query('insert into identidad."rolesOrganizacion" ("ID_organizacion","CD_rol") values ($1,\'externo\')',[otra]);
  await assert.rejects(admin.query(`insert into identidad."reglasInvitacion"
    ("ID_organizacion","CD_rol","CD_permiso","NR_vigencia")
    values ($1,'externo','invitarMiembro',interval '1 hour')`,[org]), e=>e.code==='23503');
  await denegada(emitir('externo'));
  await assert.rejects(b.query('select * from identidad."invitacionesOrganizacion"'),/permission denied/);
  const inv = await emitir();
  await denegada(canjear(b,inv));
  await denegada(revocar(b,inv));
  await sesion(b,ids[1]);
  await admin.query('update auth.users set email_confirmed_at=null where id=$1',[ids[1]]);
  await denegada(canjear(b,inv));
  await admin.query('update auth.users set email_confirmed_at=now() where id=$1',[ids[1]]);
  for (const [tabla,filtro] of [
    ['public.organizaciones','"ID_organizacion"=$1'],
    ['identidad."rolesOrganizacion"','"ID_organizacion"=$1 and "CD_rol"=\'miembro\''],
    ['identidad."permisosRol"','"ID_organizacion"=$1 and "CD_permiso"=\'invitarMiembro\''],
  ]) {
    await admin.query('update '+tabla+' set "BL_estado"=false where '+filtro,[org]);
    await denegada(canjear(b,inv));
    await admin.query('update '+tabla+' set "BL_estado"=true where '+filtro,[org]);
  }
  const caducada = await emitir();
  await admin.query('update identidad."invitacionesOrganizacion" set "DT_vencimiento"=now() where "ID_invitacion"=$1',[caducada.id]);
  await denegada(canjear(b,caducada));
  const revocada = await emitir();
  await revocar(a,revocada);
  await denegada(canjear(b,revocada));
  const existente = await emitir('miembro','0@example.invalid');
  assert.equal(await canjear(a,existente),org);
  assert.equal(await escalar(admin,'select "CD_rol" as valor from identidad."membresiasOrganizacion" where "ID_organizacion"=$1 and "ID_usuario"=$2',[org,ids[0]]),'propietario');
  await sesion(a,ids[1]);
  await b.query('begin');
  assert.equal(await canjear(b,inv),org);
  const pendiente = canjear(a,inv);
  let bloqueado=false;
  for(let i=0;i<100 && !bloqueado;i++){
    bloqueado=await escalar(admin,'select $1::int=any(pg_blocking_pids($2)) as valor',[b.processID,a.processID]);
    if(!bloqueado) await new Promise(r=>setTimeout(r,10));
  }
  await b.query('commit');
  assert.equal(await pendiente,org);
  assert.ok(bloqueado);
  await denegada(emitir());
  await admin.query('update identidad."membresiasOrganizacion" set "BL_estado"=false where "ID_organizacion"=$1 and "ID_usuario"=$2',[org,ids[1]]);
  await denegada(canjear(a,inv));
  await sesion(a,ids[2]);
  await denegada(canjear(a,inv));
  console.log('Invitaciones verificadas con dos conexiones concurrentes.');
}
probar().catch(e=>{console.error(e.message);process.exitCode=1;}).finally(()=>Promise.all([admin.end(),a.end(),b.end()]));
