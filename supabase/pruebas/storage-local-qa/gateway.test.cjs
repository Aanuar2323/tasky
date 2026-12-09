const test=require('node:test');const assert=require('node:assert/strict');const fs=require('node:fs');const os=require('node:os');const path=require('node:path');const http=require('node:http');const https=require('node:https');const {spawnSync,spawn}=require('node:child_process');const {once}=require('node:events');
const {crearGateway,CLAVE_PUBLICABLE}=require('./gateway.cjs');
function cert(dir,nombre) {
 const key=path.join(dir,nombre+'.key'),crt=path.join(dir,nombre+'.pem');
 const r=spawnSync('openssl',['req','-x509','-newkey','rsa:2048','-nodes','-days','1','-subj','/CN=Tasky QA','-addext','subjectAltName=IP:127.0.0.1','-addext','basicConstraints=critical,CA:TRUE','-keyout',key,'-out',crt],{stdio:'ignore'});
 assert.equal(r.status,0);return {key,crt};
}
function pedir(port,ruta,{ca,method='GET',headers={}}={}) {return new Promise((resolve,reject)=>{
 const req=https.request({host:'127.0.0.1',port,path:ruta,method,ca,headers},r=>{const chunks=[];r.on('data',x=>chunks.push(x));r.on('end',()=>resolve({status:r.statusCode,body:Buffer.concat(chunks)}));});req.on('error',reject);req.end();
});}
async function cerrar(server){await new Promise(r=>server.close(r));}
test('TLS real, rutas estrictas, JWT conservado, bytes exactos y teardown',async()=>{
 const dir=fs.mkdtempSync(path.join(os.tmpdir(),'tasky-tls-test-'));let servidores=[],gateway;
 try {
  const buena=cert(dir,'buena'),mala=cert(dir,'mala');const visto=[];
  for(const nombre of ['auth','rest','storage']) {
   const s=http.createServer((req,res)=>{visto.push({nombre,url:req.url,apikey:req.headers.apikey,authorization:req.headers.authorization});res.writeHead(200,{'content-type':nombre==='storage'?'application/octet-stream':'application/json'});res.end(nombre==='storage'?Buffer.from([0,1,127,255]):nombre==='auth'?JSON.stringify({id:'00000000-0000-4000-8000-000000000001'}):JSON.stringify([{ID_archivo:'f'}]));});
   s.listen(0,'127.0.0.1');await once(s,'listening');servidores.push(s);
  }
  const dest=s=>({host:'127.0.0.1',port:s.address().port});
  const cfg={auth:dest(servidores[0]),rest:dest(servidores[1]),storage:dest(servidores[2]),key:fs.readFileSync(buena.key),cert:fs.readFileSync(buena.crt),anonJwt:'aaa.bbb.ccc'};
  assert.throws(()=>crearGateway({...cfg,auth:{host:'192.0.2.1',port:1234}}),/no local/);
  gateway=crearGateway(cfg);gateway.listen(0,'127.0.0.1');await once(gateway,'listening');const p=gateway.address().port;
  await assert.rejects(pedir(p,'/auth/v1/user',{ca:fs.readFileSync(mala.crt)}));
  await assert.rejects(pedir(p,'/auth/v1/user'));
  const ca=fs.readFileSync(buena.crt);
  assert.equal((await pedir(p,'/auth/v1/user',{ca,headers:{apikey:CLAVE_PUBLICABLE,authorization:'Bearer usuario'}})).status,200);
  assert.equal((await pedir(p,'/rest/v1/rpc/resolverArchivoV2',{ca,method:'POST',headers:{apikey:CLAVE_PUBLICABLE,authorization:'Bearer usuario'}})).status,200);
  const bytes=await pedir(p,'/storage/v1/object/tasky-archivos-v2/organizaciones/2/proyectos/p/archivos/f',{ca,headers:{apikey:'legacy-jwt',authorization:'Bearer legacy-jwt'}});
  assert.deepEqual(bytes.body,Buffer.from([0,1,127,255]));
  assert.equal(visto[0].url,'/user');assert.equal(visto[0].apikey,'aaa.bbb.ccc');assert.equal(visto[0].authorization,'Bearer usuario');
  assert.equal(visto[1].url,'/rpc/resolverArchivoV2');assert.equal(visto[1].authorization,'Bearer usuario');assert.equal(visto[1].apikey,'aaa.bbb.ccc');
  assert.equal(visto[2].apikey,'legacy-jwt');assert.equal(visto[2].authorization,'Bearer legacy-jwt');
  for(const [method,ruta] of [['GET','/auth/v1/admin/users'],['GET','/rest/v1/rpc/resolverArchivoV2'],['POST','/storage/v1/object/sign/x'],['GET','/storage/v1/object/tasky-archivos-v2/organizaciones/2/proyectos/p/archivos/%66'],['GET','/auth/v1/user?x=1'],['GET','//auth/v1/user']]) assert.equal((await pedir(p,ruta,{ca,method})).status,404);
  // La CA solo se confía en un subproceso; no se altera NODE_TLS_REJECT_UNAUTHORIZED.
  const programa=`(async()=>{const s=await import('./apps/api/src/identidad/sesion.js');const d=await import('./apps/api/src/identidad/descarga.js');const cfg={urlProyecto:'https://127.0.0.1:${p}',clavePublicable:'sb_publishable_taskyqa'};const u=await s.crearVerificadorSupabase(cfg)('usuario');if(!u||!u.idUsuario)throw Error();const m=await d.crearResolutorArchivo(cfg)('Bearer usuario',2,'p','f');if(m.ID_archivo!=='f')throw Error();const st=await d.crearTransporteStorage({...cfg,credencialServidor:'legacy-jwt'})('organizaciones/2/proyectos/p/archivos/f');let partes=[];for await(const x of st)partes.push(x);if(!Buffer.concat(partes).equals(Buffer.from([0,1,127,255])))throw Error();})().catch(()=>process.exit(2))`;
  const child=spawn(process.execPath,['-e',programa],{cwd:path.resolve(__dirname,'../../..'),env:{PATH:process.env.PATH,NODE_EXTRA_CA_CERTS:buena.crt},stdio:'ignore'});
  assert.equal((await once(child,'exit'))[0],0);
  assert.equal(process.env.NODE_TLS_REJECT_UNAUTHORIZED,undefined);
 } finally {if(gateway)await cerrar(gateway);for(const s of servidores)await cerrar(s);fs.rmSync(dir,{recursive:true,force:true});}
});
test('el proceso gateway cierra el puerto al recibir SIGTERM',async()=>{
 const {fork}=require('node:child_process');const dir=fs.mkdtempSync(path.join(os.tmpdir(),'tasky-gateway-proc-'));
 let hijo;
 try {
  const c=cert(dir,'server');hijo=fork(path.join(__dirname,'gateway.cjs'),[],{stdio:['ignore','ignore','ignore','ipc']});
  const d={host:'127.0.0.1',port:9};hijo.send({auth:d,rest:d,storage:d,certPath:c.crt,keyPath:c.key,anonJwt:'aaa.bbb.ccc'});
  const [{puerto}]=await once(hijo,'message');assert.ok(puerto>0);hijo.kill('SIGTERM');await once(hijo,'exit');
  await assert.rejects(pedir(puerto,'/auth/v1/user',{ca:fs.readFileSync(c.crt)}));
 } finally {if(hijo && hijo.exitCode===null && hijo.signalCode===null)hijo.kill('SIGKILL');fs.rmSync(dir,{recursive:true,force:true});}
});
