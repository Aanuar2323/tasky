#!/usr/bin/env bash
set -euo pipefail
cd "$(dirname "$0")/../.."
nombre=tasky-trabajador-qa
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
psql_local < supabase/pruebas/trabajadorLaboratorio.sql
psql_local <<'SQL'
insert into auth.users(id) values ('00000000-0000-4000-8000-000000000001');
select set_config('request.jwt.claim.sub','00000000-0000-4000-8000-000000000001',false);
create table public."fixtureTrabajo" as select public."crearOrganizacion"('Carrera') org;
alter table public."fixtureTrabajo" add column proyecto text,add column area text,add column chat text,add column mensaje text;
update public."fixtureTrabajo" set proyecto=public."crearProyectoV2"(org,'P');
update public."fixtureTrabajo" set area=public."crearAreaV2"(org,proyecto,'A');
update public."fixtureTrabajo" set chat=public."crearChatV2"(org,proyecto,area,'C');
update public."fixtureTrabajo" set mensaje=(select "ID_mensaje" from public."anexarMensajeUsuarioV2"(org,proyecto,area,chat,'M'));
insert into identidad."permisosRol" ("ID_organizacion","CD_rol","CD_permiso") select org,'propietario','solicitarRespuestaAsistente' from public."fixtureTrabajo";
select public."solicitarRespuestaV2"(org,proyecto,area,chat,mensaje) from public."fixtureTrabajo";
SQL
psql_local -At <<'SQL' > "$tmp/primero" &
begin; set local role tasky_trabajador_laboratorio;
select count(*) from identidad."reclamarEjecucionLaboratorio"();
select pg_sleep(3); commit;
SQL
pid=$!
sleep 1
psql_local -At <<'SQL' > "$tmp/segundo"
set role tasky_trabajador_laboratorio;
select count(*) from identidad."reclamarEjecucionLaboratorio"();
SQL
wait "$pid"
grep -qx 1 "$tmp/primero"
grep -qx 0 "$tmp/segundo"
psql_local <<'SQL'
select set_config('request.jwt.claim.sub','00000000-0000-4000-8000-000000000001',false);
create table public."fixtureOtra" as select public."crearOrganizacion"('Otra') org;
alter table public."fixtureOtra" add column proyecto text,add column area text;
update public."fixtureOtra" set proyecto=public."crearProyectoV2"(org,'P');
update public."fixtureOtra" set area=public."crearAreaV2"(org,proyecto,'A');
select public."guardarcontextoArea"(org,proyecto,area,null,'Otra','C',0,true) from public."fixtureOtra";
SQL
psql_local -Atc 'select "ID_revision" from identidad."versionesContextoArea" where "ID_organizacion"=(select org from public."fixtureOtra")' > "$tmp/otra-antes"
psql_local -At <<'SQL' > "$tmp/contextoA" &
begin;
select set_config('request.jwt.claim.sub','00000000-0000-4000-8000-000000000001',true);
select public."guardarreglasArea"(org,proyecto,area,null,'R1','C1',0,true) from public."fixtureTrabajo";
select "ID_revision" from identidad."versionesContextoArea" where "ID_organizacion"=(select org from public."fixtureTrabajo");
select pg_sleep(3);
commit;
SQL
primero=$!
sleep 1
psql_local -At <<'SQL' > "$tmp/contextoB" &
begin;
select set_config('request.jwt.claim.sub','00000000-0000-4000-8000-000000000001',true);
select public."guardarcontextoArea"(org,proyecto,area,null,'C2','C2',0,true) from public."fixtureTrabajo";
select "ID_revision" from identidad."versionesContextoArea" where "ID_organizacion"=(select org from public."fixtureTrabajo");
commit;
SQL
segundo=$!
sleep 1
psql_local -Atc "select exists(select from pg_stat_activity where wait_event_type='Lock' and query like '%guardarcontextoArea%')" | grep -qx t
wait "$primero"
wait "$segundo"
primera=$(grep -E '^[0-9a-f-]{36}$' "$tmp/contextoA" | tail -1)
segunda=$(grep -E '^[0-9a-f-]{36}$' "$tmp/contextoB" | tail -1)
[[ -n "$primera" && -n "$segunda" && "$primera" != "$segunda" ]]
psql_local -Atc 'select "ID_revision" from identidad."versionesContextoArea" where "ID_organizacion"=(select org from public."fixtureTrabajo")' | grep -qx "$segunda"
psql_local -Atc 'select "ID_revision" from identidad."versionesContextoArea" where "ID_organizacion"=(select org from public."fixtureOtra")' > "$tmp/otra-despues"
diff -u "$tmp/otra-antes" "$tmp/otra-despues"
if psql_local > "$tmp/cambio" 2>&1 <<'SQL'
update public."reglasArea" set "ID_organizacion"=(select org from public."fixtureOtra"),"ID_proyecto"=(select proyecto from public."fixtureOtra"),"ID_area"=(select area from public."fixtureOtra") where "DS_nombre"='R1';
SQL
then
 echo 'Cambio de ámbito aceptado' >&2; exit 1
fi
grep -q 'ámbito del contenido es inmutable' "$tmp/cambio"
echo 'Reclamo, captura, límites, permisos, revisiones concurrentes y aislamiento verificados.'
