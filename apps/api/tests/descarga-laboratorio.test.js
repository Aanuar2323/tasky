import test from 'node:test';
import assert from 'node:assert/strict';
import { once } from 'node:events';
import { Readable } from 'node:stream';
import express from 'express';
import { crearRouterDescargaLaboratorio, crearTransporteStorage } from '../src/identidad/descarga.js';

const config = { urlProyecto: 'https://sintetico.invalid', clavePublicable: 'sb_publishable_sintetica' };
const usuario = '00000000-0000-4000-8000-000000000001';

test('descarga HTTP exige sesión y autorización antes de consultar Storage', async () => {
  const llamadas = [];
  let escenario = 'dueno';
  const fetchImpl = async (url, opciones) => {
    llamadas.push({ destino: url.pathname, opciones });
    if (url.pathname === '/auth/v1/user') {
      if (escenario === 'authError') throw new Error('dato privado');
      if (opciones.headers.Authorization !== 'Bearer valida') return new Response(null, { status: 401 });
      return Response.json({ id: usuario });
    }
    if (escenario === 'invalida') return new Response(null, { status: 401 });
    if (escenario === 'proveedor') return new Response(null, { status: 503 });
    if (['ajeno', 'reserva', 'legacy'].includes(escenario)) return Response.json([]);
    if (escenario === 'idDistinto') return Response.json([{ ID_archivo: 'otro' }]);
    return Response.json([{ ID_archivo: 'f1', DS_tipoMime: 'text/html', DS_rutaObjeto: 'ruta-insegura' }]);
  };
  let almacen = [];
  const obtenerBytes = async (clave, signal) => {
    almacen.push({ clave, signal });
    if (escenario === 'storage') throw new Error('detalle sensible');
    return Readable.from([Buffer.from('datos sintéticos')]);
  };
  const app = express();
  app.use('/laboratorio/descarga', crearRouterDescargaLaboratorio({ ...config, fetchImpl }, obtenerBytes));
  const server = app.listen(0, '127.0.0.1');
  try {
    await once(server, 'listening');
    const base = 'http://127.0.0.1:' + server.address().port + '/laboratorio/descarga';
    const pedir = (ruta = '/2/p/f1', token = 'valida') => fetch(base + ruta, {
      headers: token ? { authorization: 'Bearer ' + token } : {},
    });
    assert.equal((await pedir('/2/p/f1', null)).status, 401);
    assert.equal(llamadas.length, 0);
    assert.equal((await pedir('/2/p/f1', 'caducada')).status, 401);
    assert.equal((await pedir('/02/p/f1')).status, 400);
    assert.equal((await pedir('/2/p/%2F')).status, 400);
    assert.equal(almacen.length, 0);

    for (const caso of ['ajeno', 'reserva', 'legacy']) {
      escenario = caso;
      assert.equal((await pedir()).status, 404);
    }
    assert.equal(almacen.length, 0);
    for (const [caso, esperado] of [['invalida', 401], ['proveedor', 503], ['authError', 503], ['idDistinto', 503]]) {
      escenario = caso;
      assert.equal((await pedir()).status, esperado);
    }
    assert.equal(almacen.length, 0);
    escenario = 'storage';
    assert.equal((await pedir()).status, 503);
    escenario = 'dueno';
    const respuesta = await pedir();
    assert.equal(respuesta.status, 200);
    assert.equal(await respuesta.text(), 'datos sintéticos');
    assert.equal(respuesta.headers.get('cache-control'), 'private, no-store');
    assert.equal(respuesta.headers.get('content-type'), 'application/octet-stream');
    assert.equal(respuesta.headers.get('content-disposition'), 'attachment; filename="archivo"');
    assert.equal(almacen.at(-1).clave, 'organizaciones/2/proyectos/p/archivos/f1');
    const rpc = llamadas.filter(x => x.destino.endsWith('/resolverArchivoV2')).at(-1);
    assert.equal(rpc.opciones.headers.authorization, 'Bearer valida');
    assert.equal(rpc.opciones.headers.apikey, config.clavePublicable);
    assert.deepEqual(JSON.parse(rpc.opciones.body), { org: 2, proyecto: 'p', archivo: 'f1' });
  } finally {
    await new Promise(resolve => server.close(resolve));
  }
});

test('el transporte usa únicamente el bucket fijo y rechaza redirecciones', async () => {
  let solicitud;
  const obtener = crearTransporteStorage({
    urlProyecto: config.urlProyecto,
    credencialServidor: 'credencial-sintetica',
    fetchImpl: async (url, opciones) => {
      solicitud = { url, opciones };
      return new Response('contenido');
    },
  });
  const stream = await obtener('organizaciones/2/proyectos/p/archivos/f1', AbortSignal.timeout(1000));
  let contenido = '';
  for await (const parte of stream) contenido += parte;
  assert.equal(contenido, 'contenido');
  assert.equal(solicitud.url.href, 'https://sintetico.invalid/storage/v1/object/tasky-archivos-v2/organizaciones/2/proyectos/p/archivos/f1');
  assert.equal(solicitud.opciones.redirect, 'error');
  assert.throws(() => crearTransporteStorage({ urlProyecto: 'http://sintetico.invalid', credencialServidor: 'x' }));
});
