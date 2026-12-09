#!/usr/bin/env node
// Orquestación QA; solo ejecutar a través del preflight.
const {execFile,fork}=require('node:child_process');
const crypto=require('node:crypto');
const fs=require('node:fs');
const os=require('node:os');
const path=require('node:path');
const {setTimeout:esperar}=require('node:timers/promises');
const raiz=path.resolve(__dirname,'../../..');
const compose=path.join(__dirname,'compose.yaml');
function comando(bin,args,opciones={}) {
 return new Promise((resolve,reject)=>{ const {input,...resto}=opciones; const hijo=execFile(bin,args,{...resto,encoding:'utf8',timeout:resto.timeout??60000,maxBuffer:1048576},(err,out)=>err?reject(err):resolve(out)); hijo.stdin.on('error',()=>{});hijo.stdin.end(input); });
}
function puertoPublicacion(texto) {
 const m=/^127\.0\.0\.1:([1-9][0-9]{0,4})\s*$/.exec(texto);
 if(!m || Number(m[1])>65535) throw Error('Puerto Compose no local');
 return {host:'127.0.0.1',port:Number(m[1])};
}
function jwtAnon(secret) {
 const b=x=>Buffer.from(JSON.stringify(x)).toString('base64url');
 const cuerpo=b({alg:'HS256',typ:'JWT'})+'.'+b({role:'anon',iss:'tasky-qa',exp:Math.floor(Date.now()/1000)+600});
 return cuerpo+'.'+crypto.createHmac('sha256',secret).update(cuerpo).digest('base64url');
}
async function iniciarGateway(config,env,signal) {
 if(signal.aborted) throw Error('Interrumpido');
 const hijo=fork(path.join(__dirname,'gateway.cjs'),[],{env,stdio:['ignore','ignore','ignore','ipc']});
 try {
  const puerto=await new Promise((resolve,reject)=>{
   const t=setTimeout(()=>reject(Error('Gateway no disponible')),5000);
   const terminar=fn=>valor=>{clearTimeout(t);signal.removeEventListener('abort',abortar);fn(valor);};
   const abortar=terminar(()=>reject(Error('Interrumpido')));
   signal.addEventListener('abort',abortar,{once:true});
   hijo.once('error',terminar(reject));hijo.once('exit',terminar(()=>reject(Error('Gateway terminó'))));
   hijo.once('message',terminar(m=>resolve(m.puerto)));hijo.send(config);
  });
  if(!Number.isInteger(puerto)||puerto<1||puerto>65535) throw Error('Puerto inválido');
  return {hijo,puerto};
 } catch(e) {await cerrarGateway(hijo);throw e;}
}
async function cerrarGateway(hijo) {
 if(!hijo||hijo.exitCode!==null||hijo.signalCode!==null) return;
 await new Promise(resolve=>{
  const limite=setTimeout(()=>{hijo.kill('SIGKILL');resolve();},2000);
  hijo.once('exit',()=>{clearTimeout(limite);resolve();});hijo.kill('SIGTERM');
 });
}
function sqlFixture(accion,datos,estado) {
 if(accion==='crear') {
  if(!Array.isArray(datos)||datos.length!==4||datos.some(x=>typeof x!=='string'||!/^[0-9a-f]{8}-(?:[0-9a-f]{4}-){3}[0-9a-f]{12}$/i.test(x))) throw Error('Identidad de fixture inválida');
  const [dueno,miembro,admin,externo]=datos;
  return `begin;
set request.jwt.claim.sub='${dueno}';
create temporary table qa_org as select public."crearOrganizacion"('QA Uno') org;
set request.jwt.claim.sub='${externo}';
create temporary table qa_externo as select public."crearOrganizacion"('QA Dos') org;
insert into identidad."perfilesUsuario" ("ID_usuario") values ('${miembro}'),('${admin}') on conflict do nothing;
insert into identidad."membresiasOrganizacion" ("ID_organizacion","ID_usuario","CD_rol") select org,'${miembro}'::uuid,'miembro' from qa_org union all select org,'${admin}'::uuid,'propietario' from qa_org;
insert into public.proyectos ("ID_organizacion","ID_proyecto","DS_nombre","DS_programaCreacion","DS_programaModificacion") select org,'p','P','QA','QA' from qa_org;
insert into public.areas ("ID_organizacion","ID_proyecto","ID_area","DS_nombre","NU_orden","DS_programaCreacion","DS_programaModificacion") select org,'p','a','A',0,'QA','QA' from qa_org;
set request.jwt.claim.sub='${dueno}';
create temporary table qa_chat as select public."crearChatV2"(org,'p','a','QA') chat from qa_org;
insert into public.archivos ("ID_organizacion","ID_proyecto","ID_archivo","ID_area","DS_rutaOriginal","DS_rutaObjeto","DS_hash","NU_bytes","DS_programaCreacion","DS_programaModificacion") select org,'p','archivoQA','a','QA','QA',encode(sha256(decode('00017fff','hex')),'hex'),4,'QA','QA' from qa_org;
insert into identidad."accesosArchivo" ("ID_organizacion","ID_proyecto","ID_archivo","ID_area","CD_visibilidad","ID_chatPrivado","ID_usuarioPropietario","DT_fechaPublicacion") select org,'p','archivoQA','a','privado',chat,'${dueno}',now() from qa_org,qa_chat;
select json_build_object('org',qa_org.org,'otro',qa_externo.org) from qa_org,qa_externo;
commit;`;
 }
 if(!estado || !Number.isSafeInteger(estado.org)||estado.org<1) throw Error('Fixture no creado');
 if(accion==='baja') return `update public.archivos set "BL_estado"=false where "ID_organizacion"=${estado.org} and "ID_proyecto"='p' and "ID_archivo"='archivoQA';`;
 if(accion==='alta') return `update public.archivos set "BL_estado"=true where "ID_organizacion"=${estado.org} and "ID_proyecto"='p' and "ID_archivo"='archivoQA';`;
 if(accion==='revocar') return `update identidad."permisosRol" set "BL_estado"=false where "ID_organizacion"=${estado.org} and "CD_rol"='propietario' and "CD_permiso"='usarChatPrivado';`;
 throw Error('Operación de fixture no permitida');
}
async function iniciarEnsayo({gatewayPort,storagePort,authPort,certPath,secreto,env,signal,cmp}) {
 const hijo=fork(path.join(__dirname,'ensayo.cjs'),[],{env:{...env,NODE_EXTRA_CA_CERTS:certPath},stdio:['ignore','ignore','ignore','ipc']});
 let estado;
 try {
  await new Promise((resolve,reject)=>{
   const limite=setTimeout(()=>{hijo.kill('SIGTERM');reject(Error('Ensayo agotó tiempo'));},120000);
   const finalizar=(fn,valor)=>{clearTimeout(limite);signal.removeEventListener('abort',abortar);fn(valor);};
   const abortar=()=>{hijo.kill('SIGTERM');finalizar(reject,Error('Interrumpido'));};
   signal.addEventListener('abort',abortar,{once:true});
   hijo.on('error',e=>finalizar(reject,e));hijo.on('exit',()=>finalizar(reject,Error('Ensayo terminó')));
   hijo.on('message',async m=>{
    if(m?.tipo==='fin'){finalizar(m.ok?resolve:reject,m.ok?undefined:Error('Ensayo falló'));return;}
    if(m?.tipo!=='sql')return;
    try {
     const sql=sqlFixture(m.accion,m.datos,estado);
     const resultado=(await cmp('exec','-T','db','psql','-X','-qAt','-U','postgres','-v','ON_ERROR_STOP=1',{input:sql})).trim();
     if(m.accion==='crear'){estado=JSON.parse(resultado);if(!Number.isSafeInteger(estado.org)||!Number.isSafeInteger(estado.otro))throw Error('Fixture inválido');}
     hijo.send({tipo:'sql',id:m.id,ok:true,datos:m.accion==='crear'?estado:null});
    } catch {hijo.send({tipo:'sql',id:m.id,ok:false});}
   });
   hijo.send({tipo:'iniciar',gatewayPort,storagePort,authPort,secreto});
  });
 } finally {await cerrarGateway(hijo);}
}
async function esperarHttp(destino,ruta,signal) {
 if(destino.host!=='127.0.0.1'||!Number.isInteger(destino.port)||destino.port<1||destino.port>65535||!['/health','/status','/'].includes(ruta)) throw Error('Destino no local');
 for(let i=0;i<60;i++) {
  try {const r=await fetch(`http://127.0.0.1:${destino.port}${ruta}`,{signal:AbortSignal.any([signal,AbortSignal.timeout(1000)]),redirect:'error'});if(r.ok)return;} catch(e){if(signal.aborted)throw e;}
  await esperar(1000,undefined,{signal});
 }
 throw Error('Servicio no disponible');
}
async function ejecutarStack({env,socket,exec=comando,crearTemp=()=>fs.mkdtempSync(path.join(os.tmpdir(),'tasky-storage-qa-')),borrar=dir=>fs.rmSync(dir,{recursive:true,force:true}),gateway=iniciarGateway,esperarReady=esperarHttp,ensayo=iniciarEnsayo}) {
 if(socket!=='unix:///var/run/docker.sock') throw Error('Socket no autorizado');
 const proyecto='taskystorageqa'+crypto.randomBytes(12).toString('hex');
 const dir=crearTemp();
 const abortar=new AbortController();
 const parar=()=>abortar.abort();
 process.on('SIGINT',parar);process.on('SIGTERM',parar);
 let preparado=false,hijo,resultado=1;
 const f=path.join(dir,'qa.env');
 const clave=crypto.randomBytes(24).toString('hex'),secreto=crypto.randomBytes(32).toString('hex');
 const variables=`QA_DB_PASSWORD=${clave}\nQA_JWT_SECRET=${secreto}\n`;
 const docker=(...args)=>exec('docker',['--host',socket,...args],{env,signal:abortar.signal});
 const cmp=(...args)=> { const opts=typeof args.at(-1)==='object'?args.pop():{}; return exec('docker',['--host',socket,'compose','--project-name',proyecto,'--project-directory',dir,'--env-file',f,'-f',compose,...args],{env,signal:abortar.signal,...opts}); };
 try {
  fs.writeFileSync(f,variables,{mode:0o600,flag:'wx'});
  for(const tipo of ['container','network','volume']) {
   if((await docker(tipo,'ls','-q','--filter',`label=com.docker.compose.project=${proyecto}`)).trim()) throw Error('Colisión de nombre de proyecto');
  }
  await cmp('config','--quiet');preparado=true;
  await cmp('up','--pull','never','--wait','-d','db');
  const sql=`create role authadmin login password '${clave}'; create schema auth authorization authadmin; alter role authadmin set search_path=auth,public; create extension pgcrypto;\n`;
  await cmp('exec','-T','db','psql','-X','-q','-U','postgres','-v','ON_ERROR_STOP=1',{input:sql});
  await cmp('up','--pull','never','-d','storage');
  const storage=puertoPublicacion(await cmp('port','storage','5000'));
  await esperarReady(storage,'/status',abortar.signal);
  let esquema=false;
  for(let i=0;i<60;i++) {
   try {if((await cmp('exec','-T','db','psql','-X','-qAt','-U','postgres','-c',"select to_regclass('storage.objects') is not null and to_regclass('storage.buckets') is not null")).trim()==='t'){esquema=true;break;}} catch(e){if(abortar.signal.aborted)throw e;}
   await esperar(1000,undefined,{signal:abortar.signal});
  }
  if(!esquema) throw Error('Esquema Storage no disponible');
  // La imagen oficial crea estos roles. PostgREST no hereda acceso administrativo.
  const roles=`revoke postgres,service_role from authenticator; alter role authenticator password '${clave}';`;
  await cmp('exec','-T','db','psql','-X','-q','-U','postgres','-v','ON_ERROR_STOP=1',{input:roles});
  await cmp('up','--pull','never','-d','auth');
  const auth=puertoPublicacion(await cmp('port','auth','9999'));
  await esperarReady(auth,'/health',abortar.signal);
  let disponible=false;
  for(let i=0;i<60;i++) {
   try {if((await cmp('exec','-T','db','psql','-X','-qAt','-U','postgres','-c',"select to_regclass('auth.users') is not null")).trim()==='t'){disponible=true;break;}} catch(e) {if(abortar.signal.aborted) throw e;}
   await esperar(1000,undefined,{signal:abortar.signal});
  }
  if(!disponible) throw Error('GoTrue no preparó auth.users');
  for(const nombre of fs.readdirSync(path.join(raiz,'supabase/migrations')).filter(n=>/^(20261205213448|20261205214132|20261205214328|20261205214350|20261206).*\.sql$/.test(n)).sort()) {
   await cmp('exec','-T','db','psql','-X','-q','-U','postgres','-v','ON_ERROR_STOP=1',{input:fs.readFileSync(path.join(raiz,'supabase/migrations',nombre),'utf8')});
  }
  await cmp('up','--pull','never','-d','rest');
  const rest=puertoPublicacion(await cmp('port','rest','3000'));
  await esperarReady(rest,'/',abortar.signal);
  const destinos={auth,rest,storage};
  const certPath=path.join(dir,'ca.pem'),keyPath=path.join(dir,'ca.key');
  await exec('openssl',['req','-x509','-newkey','rsa:2048','-nodes','-days','1','-subj','/CN=Tasky QA','-addext','subjectAltName=IP:127.0.0.1','-addext','basicConstraints=critical,CA:TRUE','-keyout',keyPath,'-out',certPath],{env,signal:abortar.signal});
  const g=await gateway({...destinos,certPath,keyPath,anonJwt:jwtAnon(secreto)},env,abortar.signal);hijo=g.hijo;
  await ensayo({gatewayPort:g.puerto,storagePort:storage.port,authPort:auth.port,certPath,secreto,env,signal:abortar.signal,cmp});
  resultado=0;
  console.log('Storage local: pruebas de bytes y autorización completadas.');
 } catch {console.error('Stack QA interrumpido o falló antes de completar el ensayo.');}
 finally {
  await cerrarGateway(hijo);
  if(preparado) {
   try {await cmp('down','--volumes','--remove-orphans',{signal:undefined,timeout:30000});} catch {resultado=1;console.error('Falló la limpieza del proyecto QA propio.');}
  }
  try {borrar(dir);} catch {resultado=1;console.error('Falló la limpieza del directorio temporal propio.');}
  if(abortar.signal.aborted)resultado=1;
  process.off('SIGINT',parar);process.off('SIGTERM',parar);
 }
 return resultado;
}
module.exports={ejecutarStack,puertoPublicacion,jwtAnon,iniciarGateway,cerrarGateway,comando,esperarHttp,iniciarEnsayo,sqlFixture};
