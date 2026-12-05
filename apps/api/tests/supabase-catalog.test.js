import assert from 'node:assert/strict';
import { test } from 'node:test';
import { createRemoteCatalog } from '../src/persistence/supabase-catalog.js';

const URL_ORIGIN = 'https://tasky-test.supabase.co';
const KEY = 'sb_secret_mock';
const doc = { areas: [{ id: 'a1', name: 'Área', chats: [{ id: 'c1', name: 'Chat' }], activeChatId: 'c1' }], activeAreaId: 'a1' };

function createHarness(responses, key = KEY) {
  const requests = [];
  const catalog = createRemoteCatalog({
    url: URL_ORIGIN, key,
    async fetcher(url, options) {
      requests.push({ url: new URL(url), ...options });
      assert.ok(responses.length, 'Unexpected HTTP request');
      const response = responses.shift();
      return response instanceof Response ? response : Response.json(response);
    },
  });
  return { catalog, requests };
}

test('catalog lists organization 1 only, filters inactive projects, and pages', async () => {
  const { catalog, requests } = createHarness([
    [{ ID_proyecto: 'a1' }, { ID_proyecto: 'b2' }],
    [{ ID_proyecto: 'c3' }], [],
  ]);
  assert.deepEqual(await catalog.listProjects(), [{ id: 'a1' }, { id: 'b2' }, { id: 'c3' }]);
  for (const request of requests) {
    assert.equal(request.url.origin, URL_ORIGIN);
    assert.equal(request.url.pathname, '/rest/v1/proyectos');
    assert.equal(request.url.searchParams.get('ID_organizacion'), 'eq.1');
    assert.equal(request.url.searchParams.get('BL_estado'), 'eq.true');
    assert.equal(request.url.searchParams.get('select'), 'ID_proyecto');
    assert.equal(request.url.searchParams.get('order'), 'ID_proyecto.asc');
    assert.equal(request.url.searchParams.get('limit'), '200');
    assert.equal(request.method, 'GET');
    assert.equal(request.redirect, 'error');
    assert.equal(request.headers.apikey, KEY);
    assert.equal(request.headers.Authorization, undefined);
  }
  assert.deepEqual(requests.map(({ url }) => url.searchParams.get('ID_proyecto')), [null, 'gt.b2', 'gt.c3']);
});

test('catalog writes project creation and updates via single atomic RPCs', async () => {
  const { catalog, requests } = createHarness([new Response(null, { status: 204 }), null]);
  assert.deepEqual(await catalog.createProject('project1', undefined, doc), { id: 'project1' });
  await catalog.saveAreas('project1', doc);
  assert.equal(requests.length, 2);
  for (const [i, { url, method, headers, body }] of requests.entries()) {
    assert.equal(url.pathname, '/rest/v1/rpc/guardarCatalogoProyecto');
    assert.equal(method, 'POST');
    assert.equal(headers['Content-Type'], 'application/json');
    assert.deepEqual(JSON.parse(body), {
      p_proyecto: 'project1', p_nombre: i === 0 ? 'Tasky' : null,
      p_catalogo: doc, p_programa: 'backendTasky',
    });
  }
});

test('catalog preserves the frontend read contract and distinguishes absent projects', async () => {
  const response = { ...doc, projectName: 'Mi proyecto' };
  const { catalog, requests } = createHarness([response, response, null, null, [{ ID_proyecto: 'p1' }], []], 'legacy-service-role-mock');
  assert.deepEqual(await catalog.getAreas('p1'), doc);
  assert.equal(await catalog.getProjectName('p1'), 'Mi proyecto');
  assert.equal(await catalog.getAreas('missing'), null);
  assert.equal(await catalog.getProjectName('missing'), null);
  assert.equal(await catalog.projectExists('p1'), true);
  assert.equal(await catalog.projectExists('missing'), false);
  assert.equal(requests[0].url.pathname, '/rest/v1/rpc/leerCatalogoProyecto');
  assert.deepEqual(JSON.parse(requests[0].body), { p_proyecto: 'p1' });
  assert.equal(requests[0].headers.Authorization, 'Bearer legacy-service-role-mock');
  assert.equal(requests[4].url.searchParams.get('ID_proyecto'), 'eq.p1');
  assert.equal(requests[4].url.searchParams.get('ID_organizacion'), 'eq.1');
});

test('catalog rejects bad configuration and invalid input before attempting HTTP', async () => {
  assert.throws(() => createRemoteCatalog({ url: URL_ORIGIN, key: 'sb_publishable_mock' }), /clave privada/);
  assert.throws(() => createRemoteCatalog({ url: 'http://example.test', key: KEY }), /clave privada/);
  const { catalog, requests } = createHarness([]);
  await assert.rejects(catalog.projectExists('../p1'), /ID de proyecto inválido/);
  await assert.rejects(catalog.createProject('p1'), /Catálogo de áreas inválido/);
  assert.equal(requests.length, 0);
});

test('catalog request, HTTP and response-shape failures never fall back to local data or leak details', async () => {
  const { catalog } = createHarness([
    new Response('private server error', { status: 500 }),
    { detail: 'unexpected malformed response' },
  ]);
  for (let i = 0; i < 2; i++) {
    await assert.rejects(catalog.getAreas('p1'), {
      message: 'No se pudo acceder al catálogo de proyectos en Supabase.',
      code: 'TASKY_CATALOG_UNAVAILABLE',
    });
  }
});
