import test from 'node:test';
import assert from 'node:assert/strict';
import { once } from 'node:events';
import { Readable } from 'node:stream';
import { crearAppEspacioLaboratorio } from '../src/identidad/espacio-laboratorio.js';

test('lecturas de dos organizaciones respetan el JWT y no exponen campos extra', async () => {
  const ids = { uno:'00000000-0000-4000-8000-000000000001', dos:'00000000-0000-4000-8000-000000000002' };
  let baja = false;
  let fallo = false;
  const llamadas = [];
  const fetchImpl = async (url, init) => {
    llamadas.push({ ruta:url.pathname, headers:init.headers, body:init.body });
    if (fallo) throw new Error('detalle privado');
    if (url.pathname.endsWith('/auth/v1/user')) {
      const token = init.headers.Authorization.slice(7);
      return ids[token] ? Response.json({ id:ids[token] }) : new Response(null,{status:401});
    }
    const token = init.headers.authorization.slice(7);
    const args = JSON.parse(init.body);
    if (baja || (token === 'dos' && args.org !== 2)) {
      return Response.json({code:'42501',message:'detalle privado'},{status:403});
    }
    if (url.pathname.endsWith('/catalogoCompartido')) {
      return Response.json([{id:'p',nombre:'Proyecto',extra:'privado',areas:[{id:'a',nombre:'Área',orden:1,chats:['secreto']}]}]);
    }
    if (url.pathname.endsWith('/resolverArchivoV2')) return Response.json([{ID_archivo:args.archivo}]);
    if (url.pathname.endsWith('/leerChatV2')) {
      return args.chat === 'ajeno' ? Response.json({code:'P0001',message:'detalle privado'},{status:400}) :
        Response.json([{ID_chat:args.chat,DS_nombre:'Chat',secreto:'oculto'}]);
    }
    if (url.pathname.endsWith('/listarChatsV2')) return Response.json([{ID_chat:'c',DS_nombre:'Chat',privado:'oculto'}]);
    if (url.pathname.endsWith('/mensajesChatV2')) return Response.json([{ID_mensaje:'m',NU_orden:1,CD_rol:'usuario',DS_contenido:'Hola',JS_datos:'oculto'}]);
    return Response.json([{ID_regla:'r',ID_contexto:'k',DS_nombre:'Texto',DS_contenido:'Contenido',NU_orden:0,extra:'oculto'}]);
  };
  const app = crearAppEspacioLaboratorio({urlProyecto:'https://sintetico.invalid',clavePublicable:'sb_publishable_test',fetchImpl},
    async clave => Readable.from([clave]));
  const server = app.listen(0,'127.0.0.1');
  try {
    await once(server,'listening');
    const base = 'http://127.0.0.1:' + server.address().port + '/laboratorio/espacio';
    const pedir = (ruta, token = 'uno') => fetch(base + ruta, {headers:token ? {authorization:'Bearer '+token}:{}});
    assert.equal((await pedir('/2/catalogo',null)).status,401);
    assert.equal((await pedir('/2/catalogo','vencida')).status,401);
    assert.equal((await pedir('/01/catalogo')).status,400);
    assert.equal((await pedir('/3/catalogo','dos')).status,404);
    const catalogo = await pedir('/2/catalogo');
    assert.equal(catalogo.headers.get('cache-control'),'private, no-store');
    assert.deepEqual(await catalogo.json(),[{id:'p',nombre:'Proyecto',areas:[{id:'a',nombre:'Área',orden:1}]}]);
    assert.equal((await pedir('/3/catalogo')).status,200);
    assert.equal((await pedir('/2/catalogo','dos')).status,200);
    const raiz = '/2/proyectos/p/areas/a';
    assert.deepEqual(await (await pedir(raiz+'/chats')).json(),[{ID_chat:'c',DS_nombre:'Chat'}]);
    assert.deepEqual(await (await pedir(raiz+'/chats/c')).json(),{ID_chat:'c',DS_nombre:'Chat'});
    assert.equal((await pedir(raiz+'/chats/ajeno')).status,404);
    assert.deepEqual(await (await pedir(raiz+'/chats/c/mensajes?limite=1&despues=0')).json(),[{ID_mensaje:'m',NU_orden:1,CD_rol:'usuario',DS_contenido:'Hola'}]);
    assert.equal((await pedir(raiz+'/chats?limite=101')).status,400);
    assert.deepEqual(await (await pedir(raiz+'/reglas')).json(),[{ID_regla:'r',DS_nombre:'Texto',DS_contenido:'Contenido',NU_orden:0}]);
    assert.deepEqual(await (await pedir(raiz+'/contexto')).json(),[{ID_contexto:'k',DS_nombre:'Texto',DS_contenido:'Contenido',NU_orden:0}]);
    const antes = llamadas.length;
    const descarga = await pedir('/descarga/2/p/f');
    assert.equal(await descarga.text(),'organizaciones/2/proyectos/p/archivos/f');
    assert.equal(llamadas.slice(antes).filter(x=>x.ruta.endsWith('/auth/v1/user')).length,1);
    baja = true;
    assert.equal((await pedir('/2/catalogo')).status,404);
    fallo = true;
    assert.equal((await pedir('/2/catalogo')).status,503);
    assert.equal((await fetch(base+'/2/catalogo',{method:'POST'})).status,401);
  } finally {
    await new Promise(resolve => server.close(resolve));
  }
});
