import test from 'node:test';
import assert from 'node:assert/strict';
import { once } from 'node:events';
import { crearAppEspacioLaboratorio } from '../src/identidad/espacio-laboratorio.js';

test('POST aislados validan entrada y transmiten el JWT a RPC específicos', async () => {
  const llamadas = [];
  let denegar = false;
  const fetchImpl = async (url, init) => {
    llamadas.push({ruta:url.pathname, init});
    if (url.pathname.endsWith('/auth/v1/user')) return Response.json({id:'00000000-0000-4000-8000-000000000001'});
    if (denegar) return Response.json({code:'42501'}, {status:403});
    if (url.pathname.endsWith('anexarMensajeUsuarioV2')) return Response.json([{ID_mensaje:'m1',NU_orden:3,extra:'privado'}]);
    return Response.json('id-generado');
  };
  const app=crearAppEspacioLaboratorio({urlProyecto:'https://sintetico.invalid',clavePublicable:'sb_publishable_test',fetchImpl},async()=>{throw new Error();});
  const server=app.listen(0,'127.0.0.1');
  try {
    await once(server,'listening');
    const base='http://127.0.0.1:'+server.address().port+'/laboratorio/espacio';
    const post=(ruta,body,auth=true)=>fetch(base+ruta,{method:'POST',headers:{'Content-Type':'application/json',...(auth && {authorization:'Bearer prueba'})},body:JSON.stringify(body)});
    assert.equal((await post('/2/proyectos',{nombre:'P'},false)).status,401);
    assert.equal((await post('/02/proyectos',{nombre:'P'})).status,400);
    const p=await post('/2/proyectos',{nombre:' P ',rol:'propietario'});
    assert.equal(p.status,201);
    assert.equal(p.headers.get('cache-control'),'private, no-store');
    assert.deepEqual(await p.json(),{id:'id-generado'});
    assert.deepEqual(JSON.parse(llamadas.at(-1).init.body),{org:2,nombre:'P'});
    assert.equal((await post('/2/proyectos/p/areas',{nombre:'A'})).status,201);
    const m=await post('/2/proyectos/p/areas/a/chats/c/mensajes',{contenido:'Hola',rol:'sistema'});
    assert.deepEqual(await m.json(),{ID_mensaje:'m1',NU_orden:3});
    assert.deepEqual(JSON.parse(llamadas.at(-1).init.body),{org:2,proyecto:'p',area:'a',chat:'c',contenido:'Hola'});
    assert.equal((await post('/2/proyectos/p/areas/a/chats/c/mensajes',{contenido:'x'.repeat(65537)})).status,400);
    denegar=true;
    assert.equal((await post('/2/proyectos',{nombre:'P'})).status,404);
  } finally { await new Promise(resolve=>server.close(resolve)); }
});
