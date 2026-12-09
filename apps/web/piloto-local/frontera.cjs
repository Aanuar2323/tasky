// Exclusivamente para ensayo local. No acepta destinos configurables por petición.
const http = require('node:http');
const fs = require('node:fs');
const path = require('node:path');
let assets = new Set();
function cargarAssets() {
 const build=path.join(__dirname,'../.next-integracion');
 const manifest=JSON.parse(fs.readFileSync(path.join(build,'build-manifest.json'),'utf8'));
 const files=new Set([...(manifest.rootMainFiles || []),...(manifest.polyfillFiles || []),...(manifest.lowPriorityFiles || [])]);
 for (const page of ['laboratorio/cuenta','invitacion']) {
  const source=fs.readFileSync(path.join(build,'server/app',page,'page_client-reference-manifest.js'),'utf8');
  const pos=source.indexOf(']=');
  if(pos<0) throw Error('Manifiesto de página inválido');
  const data=JSON.parse(source.slice(pos+2).trim().replace(/;$/, ''));
  for (const entry of Object.values(data.clientModules || {}))
   for (const chunk of entry.chunks || []) if (typeof chunk==='string' && chunk.startsWith('static/') &&
    (!chunk.startsWith('static/chunks/app/') || /^static\/chunks\/app\/(?:layout-|laboratorio\/cuenta\/|invitacion\/)/.test(chunk))) files.add(chunk);
  for (const [segment,entries] of Object.entries(data.entryCSSFiles || {}))
   if (/\/app\/(?:layout|laboratorio\/cuenta\/page|invitacion\/page)$/.test(segment))
    for (const entry of entries) if (entry.path) files.add(entry.path);
 }
 for (const f of [...files]) {
  if (!/^static\/[A-Za-z0-9_./-]+$/.test(f) || f.includes('..')) throw Error('Asset inválido');
  if (f.endsWith('.css')) {
   const css=fs.readFileSync(path.join(build,f),'utf8');
   for (const m of css.matchAll(/\/_next\/static\/media\/[A-Za-z0-9_.-]+/g)) files.add(m[0].slice('/_next/'.length));
  }
 }
 assets=new Set([...files].map(f=>'/_next/'+f));
}
const rpc = new Set(['misOrganizaciones','crearOrganizacion','listarRolesInvitables','emitirInvitacion','revocarInvitacion','canjearInvitacion','catalogoCompartido','crearProyectoV2','crearAreaV2','listarreglasArea','guardarreglasArea','listarcontextoArea','guardarcontextoArea','crearChatV2','listarChatsV2','leerChatV2','archivarChatV2','mensajesChatV2','resumenChatV2','anexarMensajeUsuarioV2']);
const auth = new Set(['GET /verify','POST /auth/v1/signup','POST /auth/v1/token','POST /auth/v1/recover','POST /auth/v1/logout','GET /auth/v1/user','PUT /auth/v1/user','GET /auth/v1/verify']);
function limpio(url) {
 if (!url || !url.startsWith('/') || url.startsWith('//') || /[\x00-\x20\x7f]/.test(url)) return false;
 const path = url.split('?')[0];
 return !/[%\\;]/.test(path) && !path.includes('//') && !path.split('/').some(p => p === '.' || p === '..');
}
function usuarioPermitido(req) {
 const h = req.headers.authorization;
 if (!h || h === 'Bearer sb_publishable_sintetica') return true;
 const match = /^Bearer ([A-Za-z0-9_-]+)\.([A-Za-z0-9_-]+)\.([A-Za-z0-9_-]+)$/.exec(h);
 if (!match) return false;
 try { return ['anon','authenticated'].includes(JSON.parse(Buffer.from(match[2], 'base64url')).role); }
 catch { return false; }
}
function pasar(req, res, port, path, host) {
 const headers={...req.headers,host};
 delete headers['x-forwarded-host']; delete headers['x-forwarded-proto']; delete headers['x-forwarded-for'];
 const out=http.request({host:'127.0.0.1',port,path,method:req.method,headers}, r=>{res.writeHead(r.statusCode,r.headers);r.pipe(res)});
 out.on('error',()=>{if(!res.headersSent)res.writeHead(502);res.end()});
 req.on('aborted',()=>out.destroy()); req.pipe(out);
}
function gateway(req,res) {
 if (!limpio(req.url) || req.headers.host !== '127.0.0.1:3354' || !usuarioPermitido(req) ||
     (req.headers.apikey && req.headers.apikey !== 'sb_publishable_sintetica')) return res.writeHead(404).end();
 const path=req.url.split('?')[0];
 const isAuth=auth.has(req.method+' '+path);
 const prefix='/rest/v1/rpc/';
 const isRpc=req.method==='POST' && path.startsWith(prefix) && rpc.has(path.slice(prefix.length));
 if (!isAuth && !isRpc) return res.writeHead(404).end();
 if (isRpc && req.headers.apikey !== 'sb_publishable_sintetica') return res.writeHead(404).end();
 const dest=req.url.replace(isAuth ? /^\/auth\/v1/ : /^\/rest\/v1/,'');
 pasar(req,res,isAuth?3351:3353,dest,isAuth?'127.0.0.1:3351':'127.0.0.1:3353');
}
function web(req,res) {
 if (!limpio(req.url) || req.headers.host !== '127.0.0.1:3350') return res.writeHead(404).end();
 const path=req.url.split('?')[0];
 const routes = new Set(['GET /laboratorio/cuenta','POST /laboratorio/cuenta','GET /laboratorio/cuenta/confirmar','POST /laboratorio/cuenta/emitir','POST /laboratorio/cuenta/canjear','GET /invitacion']);
 const asset=req.method==='GET' && assets.has(path);
 if(!routes.has(req.method+' '+path) && !asset) return res.writeHead(404).end();
 pasar(req,res,3355,req.url,'127.0.0.1:3350');
}
if (require.main === module) {
 if (process.env.TASKY_PILOTO_LOCAL !== '1') { console.error('Piloto deshabilitado'); process.exit(1); }
 cargarAssets();
 http.createServer(gateway).listen(3354,'127.0.0.1');
 http.createServer(web).listen(3350,'127.0.0.1');
}
module.exports={gateway,web};
