import test from 'node:test';
import assert from 'node:assert/strict';
import { once } from 'node:events';
import express from 'express';
import { crearClienteOrganizaciones, crearRouterOrganizacionesLaboratorio } from '../src/identidad/organizaciones.js';

const config = { urlProyecto: 'https://sintetico.invalid', clavePublicable: 'sb_publishable_sintetica' };
const id = '00000000-0000-4000-8000-000000000001';

test('router aislado verifica identidad y usa el JWT de cada solicitud en los RPC', async () => {
  const llamadas = [];
  let fallo = '';
  const fetchImpl = async (url, init) => {
    llamadas.push({ url: url.href, init });
    if (url.pathname === '/auth/v1/user') {
      if (fallo === 'auth') throw Error('detalle privado');
      if (init.headers.Authorization !== 'Bearer valida') return new Response(null, { status: 401 });
      return Response.json({ id });
    }
    if (fallo === 'rpc') return new Response(null, { status: 503 });
    if (fallo === 'revocada') return new Response(null, { status: 401 });
    if (fallo === 'invalida') return Response.json({ code: 'P0001' }, { status: 400 });
    if (url.pathname.endsWith('misOrganizaciones')) {
      return Response.json([{ ID_organizacion: 23, DS_nombre: 'Sintética', secreto: 'oculto' }]);
    }
    return Response.json(24);
  };
  const app = express();
  app.use(express.json());
  app.use('/laboratorio/organizaciones', crearRouterOrganizacionesLaboratorio({ ...config, fetchImpl }));
  const server = app.listen(0, '127.0.0.1');
  try {
    await once(server, 'listening');
    const base = 'http://127.0.0.1:' + server.address().port + '/laboratorio/organizaciones';
    const pedir = (opciones = {}) => fetch(base, opciones);
    assert.equal((await pedir()).status, 401);
    assert.equal(llamadas.length, 0);
    assert.equal((await pedir({ headers: { authorization: 'Bearer caducada' } })).status, 401);
    const headers = { authorization: 'Bearer valida', 'Content-Type': 'application/json' };
    const lista = await pedir({ headers });
    assert.equal(lista.headers.get('cache-control'), 'no-store');
    assert.deepEqual(await lista.json(), [{ ID_organizacion: 23, DS_nombre: 'Sintética' }]);
    const creada = await pedir({ method: 'POST', headers, body: JSON.stringify({ nombre: '  Nueva  ', idUsuario: 'falso', ID_organizacion: 1 }) });
    assert.equal(creada.status, 201);
    assert.deepEqual(await creada.json(), { ID_organizacion: 24 });
    const rpc = llamadas.filter(x => x.url.includes('/rpc/'));
    assert.deepEqual(rpc.map(x => x.init.headers.authorization), ['Bearer valida', 'Bearer valida']);
    assert.deepEqual(JSON.parse(rpc[1].init.body), { nombre: 'Nueva' });
    assert.ok(rpc.every(x => x.init.headers.apikey === config.clavePublicable && x.init.redirect === 'error'));
    const antes = llamadas.length;
    assert.equal((await pedir({ method: 'POST', headers, body: JSON.stringify({ nombre: ' ' }) })).status, 400);
    assert.equal(llamadas.length, antes + 1);
    for (const [caso, estado] of [['auth', 503], ['rpc', 503], ['revocada', 401], ['invalida', 400]]) {
      fallo = caso;
      assert.equal((await pedir({ headers })).status, estado);
    }
  } finally {
    await new Promise(resolve => server.close(resolve));
  }
});

test('configuración exige HTTPS y clave publicable', () => {
  assert.throws(() => crearClienteOrganizaciones({ ...config, urlProyecto: 'http://sintetico.invalid' }));
  assert.throws(() => crearClienteOrganizaciones({ ...config, clavePublicable: 'sb_secret_falsa' }));
});
