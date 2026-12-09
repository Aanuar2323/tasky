#!/usr/bin/env bash
set -euo pipefail
cd "$(dirname "$0")/../.."
nombre=tasky-ejecucion-qa
tmp=$(mktemp -d)
creado=0
limpiar() {
 local estado=$?
 set +e
 if [[ "$creado" == 1 ]]; then
  volumen=$(docker inspect --format '{{range .Mounts}}{{if eq .Type "volume"}}{{.Name}}{{end}}{{end}}' "$nombre") || estado=1
  docker rm -fv "$nombre" >/dev/null || estado=1
  if [[ -n "$volumen" ]] && docker volume inspect "$volumen" >/dev/null 2>&1; then estado=1; fi
 fi
 rm -rf "$tmp" || estado=1
 exit "$estado"
}
trap limpiar EXIT
docker run -d --network none --name "$nombre" -e POSTGRES_HOST_AUTH_METHOD=trust postgres:16-alpine >/dev/null
creado=1
for i in {1..30}; do docker exec "$nombre" pg_isready -h 127.0.0.1 -U postgres >/dev/null 2>&1 && break; sleep 1; done
psql_local() { docker exec -i "$nombre" psql -X -q -U postgres -v ON_ERROR_STOP=1 "$@"; }
psql_local <<'SQL'
create role anon; create role authenticated; create role service_role;
create schema auth; create table auth.users(id uuid primary key,email text,email_confirmed_at timestamptz);
create function auth.uid() returns uuid language sql stable as $$select nullif(current_setting('request.jwt.claim.sub',true),'')::uuid$$;
SQL
for f in supabase/migrations/20261205213448* supabase/migrations/20261205214132* supabase/migrations/20261206*.sql; do psql_local < "$f"; done
psql_local < supabase/pruebas/solicitudesAsistente.sql
psql_local <<'SQL'
insert into auth.users(id) values ('00000000-0000-4000-8000-000000000001');
select set_config('request.jwt.claim.sub','00000000-0000-4000-8000-000000000001',false);
create table public."fixtureEjecucion" as select public."crearOrganizacion"('Carrera') org;
alter table public."fixtureEjecucion" add column proyecto text, add column area text, add column chat text, add column mensaje text;
update public."fixtureEjecucion" set proyecto=public."crearProyectoV2"(org,'P');
update public."fixtureEjecucion" set area=public."crearAreaV2"(org,proyecto,'A');
update public."fixtureEjecucion" set chat=public."crearChatV2"(org,proyecto,area,'C');
update public."fixtureEjecucion" set mensaje=(select "ID_mensaje" from public."anexarMensajeUsuarioV2"(org,proyecto,area,chat,'M'));
insert into identidad."permisosRol" ("ID_organizacion","CD_rol","CD_permiso") select org,'propietario','solicitarRespuestaAsistente' from public."fixtureEjecucion";
grant select on public."fixtureEjecucion" to authenticated;
SQL
psql_local -At <<'SQL' > "$tmp/a" &
begin; set local role authenticated;
select set_config('request.jwt.claim.sub','00000000-0000-4000-8000-000000000001',true);
select public."solicitarRespuestaV2"(org,proyecto,area,chat,mensaje) from public."fixtureEjecucion";
select pg_sleep(3); commit;
SQL
a=$!
sleep 1
psql_local -At <<'SQL' > "$tmp/b" &
begin; set local role authenticated;
select set_config('request.jwt.claim.sub','00000000-0000-4000-8000-000000000001',true);
select public."solicitarRespuestaV2"(org,proyecto,area,chat,mensaje) from public."fixtureEjecucion";
commit;
SQL
b=$!
sleep 1
psql_local -Atc "select exists(select from pg_stat_activity where wait_event_type='Lock' and query like '%solicitarRespuestaV2%')" | grep -qx t
if psql_local -c "set statement_timeout='500ms'; update identidad.\"permisosRol\" set \"BL_estado\"=false where \"CD_permiso\"='solicitarRespuestaAsistente'" > "$tmp/revocacion" 2>&1; then echo 'No se bloqueó revocación' >&2; exit 1; fi
grep -q 'statement timeout' "$tmp/revocacion"
wait "$a"
wait "$b"
grep -E '^[0-9a-f-]{36}$' "$tmp/a" > "$tmp/ida"
grep -E '^[0-9a-f-]{36}$' "$tmp/b" > "$tmp/idb"
diff -u "$tmp/ida" "$tmp/idb"
psql_local -c "update identidad.\"permisosRol\" set \"BL_estado\"=false where \"CD_permiso\"='solicitarRespuestaAsistente'"
if psql_local -c "set role authenticated; select set_config('request.jwt.claim.sub','00000000-0000-4000-8000-000000000001',false); select public.\"solicitarRespuestaV2\"(org,proyecto,area,chat,mensaje) from public.\"fixtureEjecucion\"" > "$tmp/rechazo" 2>&1; then echo 'Revocación ignorada' >&2; exit 1; fi
grep -q 'Acceso denegado' "$tmp/rechazo"
echo 'Concurrencia idempotente y revocación verificadas.'
