const assert=require('node:assert/strict');
const http=require('node:http');
const {spawnSync,execFileSync}=require('node:child_process');
function pedir(port,path,method='GET',headers={}) {
 return new Promise((resolve,reject)=>{
  const r=http.request({host:'127.0.0.1',port,path,method,headers},res=>{res.resume();res.on('end',()=>resolve(res.statusCode))});
  r.on('error',reject);r.end();
 });
}
(async()=>{
 const env={...process.env};delete env.TASKY_PILOTO_LOCAL;
 const disabled=spawnSync(process.execPath,[require.resolve('./frontera.cjs')],{env,encoding:'utf8'});
 assert.notEqual(disabled.status,0); assert.match(disabled.stderr,/deshabilitado/);
 for(const [method,path] of [['GET','/'],['GET','/api/projects'],['GET','/api/provider'],['POST','/laboratorio/cuenta/confirmar'],['GET','/laboratorio/cuenta/../..'],['GET','/%6caboratorio/cuenta'],['GET','//laboratorio/cuenta'],['GET','/_next/static/../../api/projects']]) assert.equal(await pedir(3350,path,method),404,method+' '+path);
 for(const path of ['/rest/v1/mensajes','/rest/v1/rpc/historialLeer','/rest/v1/rpc/solicitarRespuestaV2','/rest/v1/rpc/resolverArchivoV2','/storage/v1/object/a','/auth/v1/admin/users','/rest/v1/rpc/%6disOrganizaciones','/rest/v1/rpc/../rpc/misOrganizaciones','//rest/v1/rpc/misOrganizaciones','/rest/v1/rpc/misOrganizaciones;foo','/rest/v1/rpc/misOrganizaciones%2f..']) assert.equal(await pedir(3354,path,'POST',{apikey:'sb_publishable_sintetica'}),404,path);
 const service=Buffer.from(JSON.stringify({role:'service_role'})).toString('base64url');
 assert.equal(await pedir(3354,'/auth/v1/user','GET',{authorization:'Bearer e30.'+service+'.c2ln'}),404);
 assert.equal(await pedir(3354,'/auth/v1/user','GET',{apikey:'sb_secret_sintetica'}),404);
 const fs=require('node:fs'), path=require('node:path');
 const rootManifest=fs.readFileSync(path.join(__dirname,'../.next-integracion/server/app/page_client-reference-manifest.js'),'utf8');
 const legacy=[...rootManifest.matchAll(/static\/chunks\/app\/page-[A-Za-z0-9]+\.js/g)].map(m=>m[0]);
 assert.ok(legacy.length, 'No se pudo identificar asset de la página legacy');
 for(const f of new Set(legacy)) assert.equal(await pedir(3350,'/_next/'+f),404,'asset legacy');
 assert.equal(await pedir(3350,'/laboratorio/cuenta'),200);
 const sockets=execFileSync('ss',['-H','-ltn'],{encoding:'utf8'}).split('\n').filter(s=>/:335[0-5]\s/.test(s));
 assert.ok(sockets.length>=3);for(const line of sockets) assert.match(line,/\s127\.0\.0\.1:335[0-5]\s/);
 for (const name of ['tasky-piloto-auth','tasky-piloto-rest','tasky-piloto-mail','tasky-piloto-db']) {
  const ports=JSON.parse(execFileSync('docker',['inspect',name,'--format','{{json .NetworkSettings.Ports}}'],{encoding:'utf8'}));
  for(const bindings of Object.values(ports || {})) for(const binding of bindings || []) assert.equal(binding.HostIp,'127.0.0.1',name);
  if(name==='tasky-piloto-db') assert.ok(Object.values(ports || {}).every(x=>!x || x.length===0));
 }
 console.log('Opt-in, rutas cerradas, variantes y sockets loopback verificados');
})().catch(e=>{console.error(e.message);process.exitCode=1});
