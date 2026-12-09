#!/usr/bin/env bash
# Ejecutar desde cualquier directorio con Docker, Node, Playwright y /usr/bin/chromium.
set -euo pipefail
cd "$(dirname "$0")/../../.."
if [[ "${TASKY_PILOTO_LOCAL:-}" != 1 ]]; then echo "Piloto deshabilitado: requiere TASKY_PILOTO_LOCAL=1" >&2; exit 1; fi
case "${1:-}" in ""|--servir) ;; *) exit 2 ;; esac
unset TASKY_SUPABASE_URL TASKY_SUPABASE_SECRET_KEY TASKY_CHAT_STORAGE
if [[ -n $(ss -H -ltn '( sport = :3350 or sport = :3351 or sport = :3352 or sport = :3353 or sport = :3354 or sport = :3355 )') ]]; then
 echo "Un puerto del piloto ya está ocupado" >&2; exit 1
fi

raiz=$PWD
red=tasky-piloto-repro
artefactos=$(mktemp -d)
cp apps/web/tsconfig.json "$artefactos/tsconfig.json"
if [[ -f apps/web/next-env.d.ts ]]; then cp apps/web/next-env.d.ts "$artefactos/next-env.d.ts"; fi
build_propia=0
red_creada=0
contenedores=()
gateway=
next=
registro=$(mktemp)
limpiar() {
  local resultado=$?
  trap '' INT TERM
  set +e
  if [[ -n "$next" ]]; then kill "$next" 2>/dev/null || true; fi
  if [[ -n "$gateway" ]]; then kill "$gateway" 2>/dev/null || true; fi
  wait "$next" "$gateway" 2>/dev/null || true
  for nombre in "${contenedores[@]}"; do
    volumenes=$(docker inspect --format '{{range .Mounts}}{{if eq .Type "volume"}}{{println .Name}}{{end}}{{end}}' "$nombre") || resultado=1
    docker rm -fv "$nombre" >/dev/null || resultado=1
    while IFS= read -r volumen; do
      if [[ -n "$volumen" ]] && docker volume inspect "$volumen" >/dev/null 2>&1; then
        echo "Quedó el volumen de prueba $volumen" >&2
        resultado=1
      fi
    done <<< "$volumenes"
  done
  if [[ "$red_creada" == 1 ]]; then docker network rm "$red" >/dev/null || resultado=1; fi
  rm -f "$registro" || resultado=1
  if [[ "$build_propia" == 1 ]]; then
    rm -rf "$raiz/apps/web/.next-integracion" || resultado=1
    cp "$artefactos/tsconfig.json" "$raiz/apps/web/tsconfig.json" || resultado=1
    if [[ -f "$artefactos/next-env.d.ts" ]]; then
      cp "$artefactos/next-env.d.ts" "$raiz/apps/web/next-env.d.ts" || resultado=1
    else
      rm -f "$raiz/apps/web/next-env.d.ts" || resultado=1
    fi
  fi
  rm -rf "$artefactos" || resultado=1
  if [[ -n $(ss -H -ltn '( sport = :3350 or sport = :3351 or sport = :3352 or sport = :3353 or sport = :3354 or sport = :3355 )') ]]; then
    echo 'Quedaron puertos de integración abiertos' >&2
    resultado=1
  fi
  exit "$resultado"
}
trap limpiar EXIT
trap 'exit 130' INT
trap 'exit 143' TERM
docker network create "$red" >/dev/null
red_creada=1

arrancar() {
  local nombre=$1
  shift
  docker run --pull=never -d --name "$nombre" --network "$red" "$@" >/dev/null
  contenedores=("$nombre" "${contenedores[@]}")
}

arrancar tasky-piloto-db -e POSTGRES_HOST_AUTH_METHOD=trust postgres:16-alpine
for i in {1..30}; do docker exec tasky-piloto-db pg_isready -h 127.0.0.1 -U postgres >/dev/null 2>&1 && break; sleep 1; done
docker exec tasky-piloto-db pg_isready -h 127.0.0.1 -U postgres
psql_local() { docker exec -i tasky-piloto-db psql -U postgres -q -v ON_ERROR_STOP=1 "$@"; }
psql_local <<'SQL'
create role anon;
create role authenticated;
create role service_role;
create role authenticator login;
grant anon, authenticated to authenticator;
create role authadmin login;
create schema auth authorization authadmin;
alter role authadmin set search_path=auth,public;
create extension pgcrypto;
SQL
firma=synthetic-only-test-signing-material-123456
arrancar tasky-piloto-mail -p 127.0.0.1:3352:8025 axllent/mailpit:v1.27
arrancar tasky-piloto-auth -p 127.0.0.1:3351:9999 \
  -e GOTRUE_DB_DRIVER=postgres -e DATABASE_URL=postgres://authadmin@tasky-piloto-db/postgres \
  -e GOTRUE_JWT_SECRET="$firma" -e GOTRUE_JWT_EXP=110 -e GOTRUE_JWT_AUD=authenticated \
  -e GOTRUE_JWT_DEFAULT_GROUP_NAME=authenticated -e GOTRUE_SITE_URL=http://127.0.0.1:3350 \
  -e 'GOTRUE_URI_ALLOW_LIST=http://127.0.0.1:3350/laboratorio/cuenta/confirmar**' \
  -e API_EXTERNAL_URL=http://127.0.0.1:3354/auth/v1 -e GOTRUE_API_HOST=0.0.0.0 -e GOTRUE_API_PORT=9999 \
  -e GOTRUE_EXTERNAL_EMAIL_ENABLED=true -e GOTRUE_SMTP_HOST=tasky-piloto-mail -e GOTRUE_SMTP_PORT=1025 \
  -e GOTRUE_SMTP_ADMIN_EMAIL=tasky@example.invalid -e GOTRUE_SMTP_MAX_FREQUENCY=0s supabase/gotrue:v2.177.0
for i in {1..30}; do curl -fsS http://127.0.0.1:3351/health >/dev/null 2>&1 && break; sleep 1; done
curl -fsS http://127.0.0.1:3351/health >/dev/null
for f in supabase/migrations/20261205213448* supabase/migrations/20261205214132* supabase/migrations/20261206*.sql; do psql_local < "$f"; done
arrancar tasky-piloto-rest -p 127.0.0.1:3353:3000 \
  -e PGRST_DB_URI=postgres://authenticator@tasky-piloto-db/postgres -e PGRST_DB_SCHEMAS=public \
  -e PGRST_DB_ANON_ROLE=anon -e PGRST_JWT_SECRET="$firma" postgrest/postgrest:v13.0.7
for i in {1..30}; do curl -fsS http://127.0.0.1:3353/ >/dev/null 2>&1 && break; sleep 1; done

cd apps/web
if [[ -e .next-integracion ]]; then
  echo 'Ya existe una build de integración' >&2
  exit 1
fi
build_propia=1
export TASKY_LAB_BUILD_INTEGRACION=1 TASKY_LAB_CUENTA=1 TASKY_LAB_PUBLICABLE=sb_publishable_sintetica
export TASKY_LAB_WEB_ORIGIN=http://127.0.0.1:3350 TASKY_LAB_SUPABASE_ORIGIN=http://127.0.0.1:3354
../../node_modules/.bin/next build --webpack
node piloto-local/frontera.cjs &
gateway=$!
../../node_modules/.bin/next start -H 127.0.0.1 -p 3355 > "$registro" 2>&1 &
next=$!
for i in {1..30}; do curl -fsS http://127.0.0.1:3350/laboratorio/cuenta >/dev/null 2>&1 && break; sleep 1; done
curl -fsS http://127.0.0.1:3350/laboratorio/cuenta >/dev/null
if [[ "${1:-}" == --servir ]]; then
  echo 'Piloto local: http://127.0.0.1:3350/laboratorio/cuenta (Ctrl-C para limpiar)'
  wait -n "$next" "$gateway"
  exit
fi
node piloto-local/frontera.test.cjs
node piloto-local/cuenta.browser.cjs
node piloto-local/contratos.cjs --navegador
if grep -Eq 'confirmar\?[^ ]*code=|token=.*|Sintetica-2026-password' "$registro"; then
  echo 'Next registró una credencial sintética' >&2
  exit 1
fi
