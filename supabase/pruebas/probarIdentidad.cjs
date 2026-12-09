// Desde la raíz: npm install --prefix /tmp/tasky-sql @electric-sql/pglite@0.3.14
// NODE_PATH=/tmp/tasky-sql/node_modules node supabase/pruebas/probarIdentidad.cjs
const { PGlite } = require('@electric-sql/pglite');
const { readFile } = require('node:fs/promises');

async function probar() {
  const db = new PGlite();
  try {
    await db.exec(`
      create role anon;
      create role authenticated;
      create role service_role;
      create schema auth;
      create table auth.users (id uuid primary key);
      create function auth.uid() returns uuid language sql stable as $$
        select nullif(current_setting('request.jwt.claim.sub', true), '')::uuid
      $$;
      set plpgsql.check_asserts = on;
    `);
    for (const archivo of [
      'supabase/migrations/20261205213448_crear_organizaciones.sql',
      'supabase/migrations/20261206000000_identidad_membresias.sql',
      'supabase/pruebas/identidadMembresias.sql',
    ]) {
      await db.exec(await readFile(archivo, 'utf8'));
    }
    console.log('Pruebas de identidad y membresías superadas.');
  } finally {
    await db.close();
  }
}
probar().catch(error => {
  console.error(error.message);
  process.exitCode = 1;
});
