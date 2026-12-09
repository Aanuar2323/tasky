import test from 'node:test';
import assert from 'node:assert/strict';
import { crearVerificadorSupabase, exigirSesion } from '../src/identidad/sesion.js';

const id = '00000000-0000-4000-8000-000000000001';
const opciones = { urlProyecto: 'https://auth.invalid', clavePublicable: 'sb_publishable_prueba' };
for (const [caso, credencial, proveedor, esperado] of [
  ['ausente', undefined, null, 401],
  ['caducada', 'Bearer prueba', 401, 401],
  ['verificada', 'Bearer prueba', 200, 200],
  ['fallo remoto', 'Bearer prueba', 500, 503],
  ['fallo de transporte', 'Bearer prueba', null, 503],
  ['identidad inválida', 'Bearer prueba', 201, 503],
]) {
  test(caso, async () => {
    let consultas = 0;
    const verificar = crearVerificadorSupabase({ ...opciones, fetchImpl: async (url, init) => {
      consultas++;
      assert.equal(url.href, 'https://auth.invalid/auth/v1/user');
      assert.equal(init.redirect, 'error');
      assert.deepEqual(init.headers, { apikey: opciones.clavePublicable, Authorization: credencial });
      if (!proveedor) throw new Error('fallo sintético');
      return Response.json({ id: proveedor === 201 ? 'inválido' : id, role: 'simulado' }, { status: proveedor });
    } });
    let estado;
    const req = { get: k => k === 'authorization' ? credencial : 'actor-falso', body: { idUsuario: 'actor-falso' } };
    const res = { locals: {}, sendStatus: valor => { estado = valor; } };
    await exigirSesion(verificar)(req, res, () => { estado = 200; });
    assert.equal(estado, esperado);
    assert.equal(consultas, credencial ? 1 : 0);
    assert.deepEqual(res.locals.actor, esperado === 200 ? { idUsuario: id } : undefined);
  });
}

test('rechaza origen inseguro y clave privada', () => {
  assert.throws(() => crearVerificadorSupabase({ ...opciones, urlProyecto: 'http://auth.invalid' }));
  assert.throws(() => crearVerificadorSupabase({ ...opciones, clavePublicable: 'sb_secret_sintetica' }));
});
