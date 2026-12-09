'use strict';
// Solo fixtures sintéticos de un stack creado por el runner. Sin rutas externas.
const assert=require('node:assert/strict');
const crypto=require('node:crypto');
const {once}=require('node:events');
const path=require('node:path');
const {pathToFileURL}=require('node:url');
function jwtServicio(secreto) {
 const b=x=>Buffer.from(JSON.stringify(x)).toString('base64url');const cuerpo=b({alg:'HS256',typ:'JWT'})+'.'+b({role:'service_role',iss:'tasky-qa',exp:Math.floor(Date.now()/1000)+600});
 return cuerpo+'.'+crypto.createHmac('sha256',secreto).update(cuerpo).digest('base64url');
}
function origen(port,https=false) {if(!Number.isInteger(port)||port<1||port>65535)throw Error('Puerto inválido');return `${https?'https':'http'}://127.0.0.1:${port}`;}
async function exigirDenegacionStorage(respuesta) {
 // Storage v1.25.7 usa HTTP 400 en rutas legacy, con el estado real en JSON.
 if(respuesta.status===400) {
  const cuerpo=await respuesta.json();
  assert.ok(['401','403','404'].includes(String(cuerpo.statusCode)));
  assert.ok(['NoSuchKey','AccessDenied','Unauthorized','not_found','unauthorized'].includes(cuerpo.code??cuerpo.error));
 } else assert.ok([401,403,404].includes(respuesta.status));
}
async function ensayar({gatewayPort,storagePort,authPort,secreto,sql,fetchImpl=fetch}) {
 const auth=origen(authPort),storage=origen(storagePort),gateway=origen(gatewayPort,true);
 const servicio=jwtServicio(secreto);const cabecera={authorization:'Bearer '+servicio,apikey:servicio};
 const pedir=(url,opts={})=>fetchImpl(url,{...opts,redirect:'error',signal:AbortSignal.timeout(10000)});
 const json=async(url,opts)=>{const r=await pedir(url,opts);if(!r.ok)throw Error('Servicio QA no disponible');return r.json();};
 const actores=[];
 for(let i=0;i<4;i++) {
  const email=crypto.randomUUID()+'@example.invalid',password=crypto.randomBytes(18).toString('hex')+'A1!';
  const user=await json(auth+'/admin/users',{method:'POST',headers:{...cabecera,'content-type':'application/json'},body:JSON.stringify({email,password,email_confirm:true})});
  assert.match(user.id,/^[0-9a-f]{8}-(?:[0-9a-f]{4}-){3}[0-9a-f]{12}$/i);
  const token=await json(auth+'/token?grant_type=password',{method:'POST',headers:{'content-type':'application/json'},body:JSON.stringify({email,password})});
  assert.equal(typeof token.access_token,'string');actores.push({id:user.id,token:token.access_token});
 }
 const {org,otro}=await sql('crear',actores.map(x=>x.id));
 assert.ok(Number.isSafeInteger(org)&&org>1&&Number.isSafeInteger(otro)&&otro>1&&org!==otro);
 const bucket='tasky-archivos-v2',clave=`organizaciones/${org}/proyectos/p/archivos/archivoQA`,objeto=`${bucket}/${clave}`,bytes=Buffer.from([0,1,127,255]);
 await json(storage+'/bucket',{method:'POST',headers:{...cabecera,'content-type':'application/json'},body:JSON.stringify({name:bucket,public:false})});
 const subida=await pedir(storage+'/object/'+objeto,{method:'POST',headers:{...cabecera,'content-type':'application/octet-stream'},body:bytes});assert.ok(subida.ok);
 // Los controles positivos prueban que se consulta Storage y la ruta existe.
 for(const ruta of ['/object/'+objeto,'/object/authenticated/'+objeto]) {const directo=await pedir(storage+ruta,{headers:cabecera});assert.equal(directo.status,200);assert.deepEqual(Buffer.from(await directo.arrayBuffer()),bytes);}
 const firmado=await json(storage+'/object/sign/'+objeto,{method:'POST',headers:{...cabecera,'content-type':'application/json'},body:JSON.stringify({expiresIn:60})});assert.equal(typeof firmado.signedURL,'string');
 // Estas llamadas evitan el gateway deliberadamente y comprueban la RLS del servicio.
 for(const actor of actores) {
  const h={authorization:'Bearer '+actor.token,apikey:actor.token};
  for(const ruta of ['/object/'+objeto,'/object/authenticated/'+objeto]) {const r=await pedir(storage+ruta,{headers:h});await exigirDenegacionStorage(r);}
  const r=await pedir(storage+'/object/sign/'+objeto,{method:'POST',headers:{...h,'content-type':'application/json'},body:JSON.stringify({expiresIn:60})});await exigirDenegacionStorage(r);
 }
 const root=path.resolve(__dirname,'../../..');
 const express=require('node:module').createRequire(path.join(root,'apps/api/package.json'))('express');
 const {crearRouterDescargaLaboratorio,crearTransporteStorage}=await import(pathToFileURL(path.join(root,'apps/api/src/identidad/descarga.js')).href);
 const cfg={urlProyecto:gateway,clavePublicable:'sb_publishable_taskyqa',fetchImpl};
 const app=express();app.use('/qa',crearRouterDescargaLaboratorio(cfg,crearTransporteStorage({...cfg,credencialServidor:servicio})));
 const server=app.listen(0,'127.0.0.1');await once(server,'listening');
 try {
  const base=`http://127.0.0.1:${server.address().port}/qa`;
  const descargar=(actor,o=org)=>pedir(`${base}/${o}/p/archivoQA`,{headers:{authorization:'Bearer '+actor.token}});
  const ok=await descargar(actores[0]);assert.equal(ok.status,200);assert.deepEqual(Buffer.from(await ok.arrayBuffer()),bytes);assert.equal(ok.headers.get('cache-control'),'private, no-store');
  for(const actor of actores.slice(1))assert.equal((await descargar(actor)).status,404);
  assert.equal((await descargar(actores[0],otro)).status,404);
  await sql('baja');assert.equal((await descargar(actores[0])).status,404);
  await sql('alta');assert.equal((await descargar(actores[0])).status,200);
  await sql('revocar');assert.equal((await descargar(actores[0])).status,404);
 } finally {await new Promise(resolve=>server.close(resolve));}
}
if(require.main===module) {
 if(!process.send)process.exit(2);let n=0;const pendientes=new Map();
 process.on('message',m=>{
  if(m?.tipo==='sql'){const p=pendientes.get(m.id);if(p){pendientes.delete(m.id);m.ok?p.resolve(m.datos):p.reject(Error('Fixture no disponible'));}return;}
  if(m?.tipo==='iniciar') {
   const sql=(accion,datos)=>new Promise((resolve,reject)=>{const id=++n;pendientes.set(id,{resolve,reject});process.send({tipo:'sql',id,accion,datos});});
   ensayar({...m,sql}).then(()=>process.send({tipo:'fin',ok:true}),()=>process.send({tipo:'fin',ok:false}));
  }
 });
}
module.exports={ensayar,origen,jwtServicio,exigirDenegacionStorage};
