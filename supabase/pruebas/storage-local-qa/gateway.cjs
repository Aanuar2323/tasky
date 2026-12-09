'use strict';
// Gateway efímero para QA. Ninguna petición puede seleccionar host o puerto.
const https=require('node:https');
const http=require('node:http');
const fs=require('node:fs');
const {pipeline}=require('node:stream');
const CLAVE_PUBLICABLE='sb_publishable_taskyqa';
function puerto(x) {
 if(!Number.isInteger(x)||x<1||x>65535) throw Error('Destino no local o puerto inválido');
 return x;
}
function crearGateway({auth,rest,storage,cert,key,anonJwt}) {
 for(const x of [auth,rest,storage]) {
  if(!x || x.host!=='127.0.0.1') throw Error('Destino no local');
  puerto(x.port);
 }
 if(typeof anonJwt!=='string'||!/^[A-Za-z0-9_-]+\.[A-Za-z0-9_-]+\.[A-Za-z0-9_-]+$/.test(anonJwt)) throw Error('JWT sintético inválido');
 const rutas=[
  {method:'GET',re:/^\/auth\/v1\/user$/,port:auth.port,strip:'/auth/v1'},
  {method:'POST',re:/^\/rest\/v1\/rpc\/resolverArchivoV2$/,port:rest.port,strip:'/rest/v1'},
  {method:'GET',re:/^\/storage\/v1\/object\/tasky-archivos-v2\/organizaciones\/[1-9][0-9]*\/proyectos\/[A-Za-z0-9_-]{1,64}\/archivos\/[A-Za-z0-9_-]{1,64}$/,port:storage.port,strip:'/storage/v1'},
 ];
 return https.createServer({cert,key},(req,res)=>{
  const ruta=rutas.find(r=>r.method===req.method && r.re.test(req.url));
  if(!ruta) {res.writeHead(404,{'cache-control':'no-store'});res.end();return;}
  const headers={};
  for(const h of ['authorization','apikey','content-type','content-profile','accept']) if(req.headers[h]!==undefined) headers[h]=req.headers[h];
  // Equivalencia estrictamente local: solo esta clave sintética se traduce al anon JWT de QA.
  if(headers.apikey===CLAVE_PUBLICABLE) headers.apikey=anonJwt;
  const upstream=http.request({host:'127.0.0.1',port:ruta.port,method:req.method,path:req.url.slice(ruta.strip.length),headers,timeout:5000},r=>{
   const out={}; for(const h of ['content-type','content-length','cache-control']) if(r.headers[h]) out[h]=r.headers[h];
   res.writeHead(r.statusCode,out);pipeline(r,res,()=>{});
  });
  upstream.on('timeout',()=>upstream.destroy());
  upstream.on('error',()=>{if(!res.headersSent)res.writeHead(502,{'cache-control':'no-store'});res.end();});
  req.on('aborted',()=>upstream.destroy());pipeline(req,upstream,()=>{});
 });
}
if(require.main===module) {
 if(!process.send) process.exit(2);
 process.once('message',cfg=>{
  try {
   const server=crearGateway({...cfg,cert:fs.readFileSync(cfg.certPath),key:fs.readFileSync(cfg.keyPath)});
   let cerrando=false;
   const cerrar=()=>{if(cerrando)return;cerrando=true;server.close(()=>{if(process.connected)process.disconnect();});server.closeAllConnections();};
   process.once('SIGINT',cerrar);process.once('SIGTERM',cerrar);process.once('disconnect',cerrar);
   server.listen(0,'127.0.0.1',()=>process.send?.({puerto:server.address().port}));
  } catch {process.exitCode=1;process.disconnect();}
 });
}
module.exports={crearGateway,CLAVE_PUBLICABLE};
