#!/usr/bin/env bash
# Ensayo aislado. Requiere Docker y la imagen postgres:16-alpine ya disponible.
set -euo pipefail
cd "$(dirname "$0")/../.."
nombre=tasky-fase1-upgrade-qa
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
docker image inspect postgres:16-alpine >/dev/null
docker run -d --network none --name "$nombre" -e POSTGRES_HOST_AUTH_METHOD=trust postgres:16-alpine >/dev/null
creado=1
for i in {1..30}; do docker exec "$nombre" pg_isready -h 127.0.0.1 -U postgres >/dev/null 2>&1 && break; sleep 1; done
docker exec "$nombre" pg_isready -h 127.0.0.1 -U postgres
psql_local() { local db=$1; shift; docker exec -i "$nombre" psql -X -q -U postgres -d "$db" -v ON_ERROR_STOP=1 "$@"; }
psql_local postgres <<'SQL'
create role anon; create role authenticated; create role service_role;
create database fase1;
SQL
psql_local fase1 <<'SQL'
create schema auth;
create table auth.users (id uuid primary key,email text,email_confirmed_at timestamptz);
create function auth.uid() returns uuid language sql stable as $$select nullif(current_setting('request.jwt.claim.sub',true),'')::uuid$$;
-- Contrato mínimo de buckets para aplicar la migración de fase 1; no es Storage.
create schema storage;
create table storage.buckets (id text primary key,name text not null,public boolean not null);
SQL
for f in supabase/migrations/202612052*.sql; do
  printf 'Fase 1 %s\n' "$f"
  psql_local fase1 < "$f"
done
psql_local fase1 < supabase/pruebas/fase1Fixtures.sql
psql_local postgres -c 'create database actualizada template fase1'
tablas=(organizaciones tasky_chat_history proyectos areas chats mensajes resumenChat archivos archivosMensaje)
inventario() {
  local db=$1
  for tabla in "${tablas[@]}"; do
    printf '%s\n' "$tabla"
    psql_local "$db" -At -v tabla="$tabla" <<'SQL'
select count(*) from public.:"tabla";
select coalesce(string_agg(row_to_json(x)::text, E'\n' order by row_to_json(x)::text),'') from public.:"tabla" x;
SQL
  done
}
restricciones() {
  local db=$1
  psql_local "$db" -At <<'SQL'
select c.relname || '|' || k.contype::text || '|' || pg_get_constraintdef(k.oid)
from pg_constraint k join pg_class c on c.oid=k.conrelid
join pg_namespace n on n.oid=c.relnamespace
where n.nspname='public' and c.relname=any(array['organizaciones','tasky_chat_history','proyectos','areas','chats','mensajes','resumenChat','archivos','archivosMensaje']) and k.contype in ('p','f')
order by 1;
SQL
}
inventario fase1 > "$tmp/antes"
restricciones fase1 > "$tmp/fk-antes"
for f in supabase/migrations/20261206*.sql; do
  printf 'Identidad %s\n' "$f"
  psql_local actualizada < "$f"
done
inventario actualizada > "$tmp/despues"
restricciones actualizada > "$tmp/fk-despues"
diff -u "$tmp/antes" "$tmp/despues"
diff -u "$tmp/fk-antes" "$tmp/fk-despues"
printf 'Conteos y estados antes y después:\n'
for db in fase1 actualizada; do
  printf '%s\n' "$db"
  psql_local "$db" -At <<'SQL'
select 'organizaciones|' || count(*) || '|activas=' || count(*) filter (where "BL_estado") from public.organizaciones
union all select 'proyectos|' || count(*) || '|activos=' || count(*) filter (where "BL_estado") from public.proyectos
union all select 'areas|' || count(*) || '|activas=' || count(*) filter (where "BL_estado") from public.areas
union all select 'chats|' || count(*) || '|activos=' || count(*) filter (where "BL_estado") from public.chats
union all select 'mensajes|' || count(*) || '|activos=' || count(*) filter (where "BL_estado") from public.mensajes
union all select 'resumenChat|' || count(*) || '|activos=' || count(*) filter (where "BL_estado") from public."resumenChat"
union all select 'archivos|' || count(*) || '|activos=' || count(*) filter (where "BL_estado") from public.archivos
union all select 'archivosMensaje|' || count(*) || '|activos=' || count(*) filter (where "BL_estado") from public."archivosMensaje"
union all select 'tasky_chat_history|' || count(*) || '|sin BL_estado' from public.tasky_chat_history;
SQL
done
printf 'Restricciones PK/FK históricas:\n'
cat "$tmp/fk-antes"
psql_local actualizada < supabase/pruebas/fase1Despues.sql
psql_local actualizada -At <<'SQL'
select 'Sin dueños laterales: ' || count(*) from identidad."propietariosChat";
select 'Sin accesos de archivos: ' || count(*) from identidad."accesosArchivo";
select 'Sin membresías históricas: ' || count(*) from identidad."membresiasOrganizacion" where "ID_organizacion"=1;
SQL
printf 'Inventarios íntegros y restricciones históricas idénticas.\n'
