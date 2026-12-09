#!/usr/bin/env bash
set -euo pipefail
cd "$(dirname "$0")/../.."
nombre="tasky-guard-qa-$$"
tmp=$(mktemp -d)
creado=0
limpiar() {
 local estado=$?
 set +e
 if [[ "$creado" == 1 ]]; then
  volumen=$(docker inspect --format '{{range .Mounts}}{{if eq .Type "volume"}}{{.Name}}{{end}}{{end}}' "$nombre") || estado=1
  docker rm -fv "$nombre" >/dev/null || estado=1
  if docker inspect "$nombre" >/dev/null 2>&1; then estado=1; fi
  if [[ -n "$volumen" ]] && docker volume inspect "$volumen" >/dev/null 2>&1; then estado=1; fi
 fi
 rm -rf "$tmp" || estado=1
 exit "$estado"
}
trap limpiar EXIT
docker run --pull=never -d --network none --name "$nombre" -e POSTGRES_HOST_AUTH_METHOD=trust postgres:16-alpine >/dev/null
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
psql_local <<'SQL'
-- El trigger debe rechazar una revisión de área inactiva sin reactivarla.
begin;
insert into identidad."versionesContextoArea" ("ID_organizacion","ID_proyecto","ID_area","BL_estado")
 select org,proyecto,area,false from public."fixtureTrabajo"
 on conflict ("ID_organizacion","ID_proyecto","ID_area") do update set "BL_estado"=false;
do $$ begin
 begin
  insert into public."reglasArea" ("ID_organizacion","ID_proyecto","ID_area","DS_nombre","DS_contenido","NU_orden")
  select org,proyecto,area,'inactivo','prueba',0 from public."fixtureTrabajo";
  raise exception 'Se aceptó una revisión inactiva';
 exception when raise_exception then
  if sqlerrm <> 'Revisión de contexto inactiva' then raise; end if;
 end;
 if exists (select 1 from identidad."versionesContextoArea" v, public."fixtureTrabajo" f
    where (v."ID_organizacion",v."ID_proyecto",v."ID_area")=(f.org,f.proyecto,f.area) and v."BL_estado")
 then raise exception 'La revisión fue reactivada'; end if;
end $$;
rollback;
SQL
psql_local <<'SQL'
-- Guard y trigger de diagnóstico exclusivamente en esta base desechable.
create table public."fixtureGuard" (id integer primary key, revision uuid not null default gen_random_uuid());
insert into public."fixtureGuard" (id) values (1);
create function public."fixtureRevisarMensaje"() returns trigger language plpgsql as $$
begin update public."fixtureGuard" set revision=gen_random_uuid() where id=1; return new; end $$;
create trigger "fixtureRevisar" after update on public.mensajes for each row execute function public."fixtureRevisarMensaje"();
SQL
# A representa la finalización: chat, guard, luego mensaje. B es DML normal.
psql_local -At > "$tmp/a" 2>&1 <<'SQL' &
\set VERBOSITY verbose
begin;
select 1 from public.chats c, public."fixtureTrabajo" f where (c."ID_organizacion",c."ID_proyecto",c."ID_area",c."ID_chat")=(f.org,f.proyecto,f.area,f.chat) for update of c;
select 1 from public."fixtureGuard" where id=1 for update;
select pg_sleep(3);
select 1 from public.mensajes m, public."fixtureTrabajo" f where (m."ID_organizacion",m."ID_proyecto",m."ID_area",m."ID_chat",m."ID_mensaje")=(f.org,f.proyecto,f.area,f.chat,f.mensaje) for share of m;
commit;
SQL
primero=$!
sleep 1
psql_local -At > "$tmp/b" 2>&1 <<'SQL' &
\set VERBOSITY verbose
begin;
update public.mensajes m set "DS_contenido"='editado' from public."fixtureTrabajo" f where (m."ID_organizacion",m."ID_proyecto",m."ID_area",m."ID_chat",m."ID_mensaje")=(f.org,f.proyecto,f.area,f.chat,f.mensaje);
commit;
SQL
segundo=$!
set +e
wait "$primero"; estado_a=$?
wait "$segundo"; estado_b=$?
set -e
if ! { [[ "$estado_a" -ne 0 && "$estado_b" -eq 0 ]] || [[ "$estado_b" -ne 0 && "$estado_a" -eq 0 ]]; }; then
 cat "$tmp/a" "$tmp/b" >&2; echo 'No se reprodujo el resultado esperado' >&2; exit 1
fi
if ! grep -q '40P01' "$tmp/a" "$tmp/b"; then cat "$tmp/a" "$tmp/b" >&2; exit 1; fi
echo 'Confirmado: deadlock 40P01 entre guard -> mensaje y mensaje -> trigger -> guard.'
