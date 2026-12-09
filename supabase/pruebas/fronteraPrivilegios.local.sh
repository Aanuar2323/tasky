#!/usr/bin/env bash
set -euo pipefail
cd "$(dirname "$0")/../.."
nombre="tasky-frontera-qa-$$"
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
create role anon; create role authenticated; create role service_role bypassrls;
create schema storage; create table storage.buckets (id text primary key,name text not null,public boolean not null);
create schema auth; create table auth.users(id uuid primary key,email text,email_confirmed_at timestamptz);
create function auth.uid() returns uuid language sql stable as $$select nullif(current_setting('request.jwt.claim.sub',true),'')::uuid$$;
SQL
for f in supabase/migrations/202612052*.sql supabase/migrations/20261206*.sql; do psql_local < "$f"; done
psql_local < supabase/pruebas/fase1Fixtures.sql
psql_local < supabase/pruebas/fronteraPrivilegios.sql
