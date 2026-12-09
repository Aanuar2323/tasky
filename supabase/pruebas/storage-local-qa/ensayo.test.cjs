const test=require('node:test');const assert=require('node:assert/strict');
const {ensayar,origen,jwtServicio,exigirDenegacionStorage}=require('./ensayo.cjs');
test('un acceso directo permitido impide dar verde al ensayo',async()=>{
 const secreto='secreto-sintetico-solo-qa-0123456789',servicio=jwtServicio(secreto);let n=0,comprobado=false;
 const respuesta=(v,status=200)=>Response.json(v,{status});
 const fake=async(url,opts={})=>{
  const u=new URL(url);assert.equal(u.hostname,'127.0.0.1');
  if(u.port==='1111'&&u.pathname==='/admin/users') return respuesta({id:`00000000-0000-4000-8000-${String(++n).padStart(12,'0')}`});
  if(u.port==='1111'&&u.pathname==='/token')return respuesta({access_token:'token-usuario'});
  if(u.port==='2222'&&u.pathname==='/bucket')return respuesta({name:'tasky-archivos-v2'});
  if(u.port==='2222'&&u.pathname.startsWith('/object/sign/'))return respuesta({signedURL:'/object/sign/sintetico'});
  if(u.port==='2222'&&opts.method==='POST')return respuesta({Key:'sintetico'});
  if(u.port==='2222'&&u.pathname.startsWith('/object/')) {
   if(opts.headers.authorization==='Bearer '+servicio)return new Response(Buffer.from([0,1,127,255]));
   comprobado=true;return new Response('acceso-indebido');
  }
  throw Error('Ruta simulada inesperada');
 };
 await assert.rejects(ensayar({gatewayPort:3333,storagePort:2222,authPort:1111,secreto,sql:async()=>({org:2,otro:3}),fetchImpl:fake}));
 assert.equal(comprobado,true);
});
test('solo admite puertos locales válidos',()=>{for(const p of [0,65536,'443','example.invalid'])assert.throws(()=>origen(p));});
test('flujo completo simulado incluye backend, ruta directa, baja y revocación',async()=>{
 const secreto='secreto-sintetico-solo-qa-0123456789',servicio=jwtServicio(secreto);let n=0,activo=true,permiso=true,lecturas=0,firmas=0;
 const respuesta=(v,status=200)=>Response.json(v,{status});
 const fake=async(url,opts={})=>{
  const u=new URL(url);assert.equal(u.hostname,'127.0.0.1');
  if(u.pathname.startsWith('/qa/'))return fetch(url,opts);
  if(u.port==='1111'&&u.pathname==='/admin/users')return respuesta({id:`00000000-0000-4000-8000-${String(++n).padStart(12,'0')}`});
  if(u.port==='1111'&&u.pathname==='/token')return respuesta({access_token:'token-'+n});
  if(u.port==='2222'&&u.pathname==='/bucket')return respuesta({name:'tasky-archivos-v2'});
  if(u.port==='2222'&&u.pathname.startsWith('/object/sign/')){firmas++;return opts.headers.authorization==='Bearer '+servicio?respuesta({signedURL:'/object/sign/sintetico'}):new Response(null,{status:404});}
  if(u.port==='2222'&&opts.method==='POST')return respuesta({Key:'sintetico'});
  if(u.port==='2222'&&u.pathname.startsWith('/object/')){lecturas++;return opts.headers.authorization==='Bearer '+servicio?new Response(Buffer.from([0,1,127,255])):new Response(null,{status:404});}
  if(u.port==='3333'&&u.pathname==='/auth/v1/user')return respuesta({id:'00000000-0000-4000-8000-000000000001'});
  if(u.port==='3333'&&u.pathname==='/rest/v1/rpc/resolverArchivoV2'){
   const o=JSON.parse(opts.body);return respuesta(opts.headers.authorization==='Bearer token-1'&&o.org===2&&activo&&permiso?[{ID_archivo:'archivoQA'}]:[]);
  }
  if(u.port==='3333'&&u.pathname.startsWith('/storage/v1/object/'))return new Response(Buffer.from([0,1,127,255]));
  throw Error('Ruta simulada inesperada');
 };
 const sql=async a=>{if(a==='crear')return {org:2,otro:3};if(a==='baja')activo=false;if(a==='alta')activo=true;if(a==='revocar')permiso=false;};
 await ensayar({gatewayPort:3333,storagePort:2222,authPort:1111,secreto,sql,fetchImpl:fake});
 assert.equal(lecturas,10);assert.equal(firmas,5);assert.equal(activo,true);assert.equal(permiso,false);
});

test('Storage legacy solo acepta HTTP 400 si el JSON confirma la denegación',async()=>{
 await exigirDenegacionStorage(Response.json({statusCode:'404',code:'NoSuchKey'},{status:400}));
 await assert.rejects(exigirDenegacionStorage(Response.json({statusCode:'400',code:'InvalidRequest'},{status:400})));
 await assert.rejects(exigirDenegacionStorage(Response.json({statusCode:'404',code:'Unrelated'},{status:400})));
});
