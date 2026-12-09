import assert from 'node:assert/strict';
import { test } from 'node:test';
import { once } from 'node:events';
import { createHash } from 'node:crypto';
import express from 'express';
import { enlaceInvitacion, crearRouterInvitaciones, crearCanjeSupabase } from '../src/identidad/invitaciones.js';
import { exigirSesion } from '../src/identidad/sesion.js';

test('abrir el enlace no consume y solo el POST autenticado llama a la RPC', async () => {
  const token = 'a'.repeat(64);
  const llamadas = [];
  const canje = crearCanjeSupabase({
    urlProyecto: 'https://prueba.invalid', clavePublicable: 'sb_publishable_prueba',
    fetchImpl: async (url, init) => {
      llamadas.push({ url, init });
      return Response.json(3);
    },
  });
  const app = express();
  app.use(express.json());
  app.use(crearRouterInvitaciones(exigirSesion(async t => t === 'valido' ? { idUsuario: 'sintético' } : null), canje));
  const server = app.listen(0, '127.0.0.1');
  try {
    await once(server,'listening');
    const base = 'http://127.0.0.1:' + server.address().port;
    assert.equal((await fetch(base + enlaceInvitacion(token))).status,404);
    assert.equal((await fetch(base + '/canjear')).status,404);
    assert.equal((await fetch(base + '/canjear',{method:'POST'})).status,401);
    assert.equal(llamadas.length,0);
    const res = await fetch(base+'/canjear',{
      method:'POST', headers:{authorization:'Bearer valido','Content-Type':'application/json'},
      body:JSON.stringify({token,correo:'ignorado@example.invalid',rol:'propietario'}),
    });
    assert.deepEqual(await res.json(),{organizacion:3});
    assert.equal(llamadas.length,1);
    const { url,init }=llamadas[0];
    assert.equal(url.href,'https://prueba.invalid/rest/v1/rpc/canjearInvitacion');
    assert.equal(init.headers.authorization,'Bearer valido');
    assert.equal(init.headers['Content-Profile'],'public');
    assert.equal(init.method,'POST');
    assert.deepEqual(JSON.parse(init.body),{prueba:createHash('sha256').update(token).digest('hex')});
  } finally {
    server.close();
  }
});
