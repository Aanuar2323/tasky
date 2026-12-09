#!/usr/bin/env bash
set -euo pipefail
cd "$(dirname "$0")/../.."
nombre=tasky-contenido-locks-qa
log=$(mktemp)
limpiar() {
  local estado=$?
  set +e
  volumen=$(docker inspect --format '{{range .Mounts}}{{if eq .Type "volume"}}{{.Name}}{{end}}{{end}}' "$nombre")
  docker rm -fv "$nombre" >/dev/null || estado=1
  if [[ -n "$volumen" ]] && docker volume inspect "$volumen" >/dev/null 2>&1; then estado=1; fi
  rm -f "$log"
  exit "$estado"
}
docker run -d --name "$nombre" -e POSTGRES_HOST_AUTH_METHOD=trust postgres:16-alpine >/dev/null
trap limpiar EXIT
for i in {1..30}; do docker exec "$nombre" pg_isready -h 127.0.0.1 -U postgres >/dev/null 2>&1 && break; sleep 1; done
psql_local() { docker exec -i "$nombre" psql -X -q -U postgres -v ON_ERROR_STOP=1 "$@"; }
psql_local <<'SQL'
create role anon; create role authenticated; create role service_role;
create schema auth;
create table auth.users (id uuid primary key,email text,email_confirmed_at timestamptz);
create function auth.uid() returns uuid language sql stable as $$select nullif(current_setting('request.jwt.claim.sub',true),'')::uuid$$;
SQL
for f in supabase/migrations/20261205213448* supabase/migrations/20261205214132* supabase/migrations/20261206*.sql; do psql_local < "$f"; done
psql_local <<'SQL'
insert into auth.users(id) values ('00000000-0000-4000-8000-000000000001');
select set_config('request.jwt.claim.sub','00000000-0000-4000-8000-000000000001',false);
select public."crearOrganizacion"('Sintética');
insert into public.proyectos ("ID_organizacion","ID_proyecto","DS_nombre","DS_programaCreacion","DS_programaModificacion") values (2,'p','P','test','test'),(2,'otro','P2','test','test');
insert into public.areas ("ID_organizacion","ID_proyecto","ID_area","DS_nombre","NU_orden","DS_programaCreacion","DS_programaModificacion") values (2,'p','a','A',0,'test','test'),(2,'otro','a','A',0,'test','test');
SQL
for campo in permiso area; do
  psql_local <<'SQL' > "$log" 2>&1 &
begin;
set local role authenticated;
select set_config('request.jwt.claim.sub','00000000-0000-4000-8000-000000000001',true);
select public."guardarreglasArea"(2,'p','a',null,'Regla','Contenido',0,true);
select pg_sleep(3);
commit;
SQL
  pid=$!
  sleep 1
  if [[ "$campo" == permiso ]]; then
    sentencia="update identidad.\"permisosRol\" set \"BL_estado\"=false where \"ID_organizacion\"=2 and \"CD_permiso\"='editarContenidoArea'"
  else
    sentencia="update public.areas set \"BL_estado\"=false where \"ID_organizacion\"=2 and \"ID_proyecto\"='p' and \"ID_area\"='a'"
  fi
  if psql_local -c "set statement_timeout='500ms'; $sentencia" >> "$log" 2>&1; then echo "No esperó $campo" >&2; wait "$pid"; exit 1; fi
  grep -q 'statement timeout' "$log"
  wait "$pid"
  psql_local -c "$sentencia"
  if psql_local -c "set role authenticated; select set_config('request.jwt.claim.sub','00000000-0000-4000-8000-000000000001',false); select public.\"guardarcontextoArea\"(2,'p','a',null,'C','C',0,true)" >> "$log" 2>&1; then echo "Escribió tras baja de $campo" >&2; exit 1; fi
  if [[ "$campo" == permiso ]]; then
    psql_local -c "update identidad.\"permisosRol\" set \"BL_estado\"=true where \"ID_organizacion\"=2 and \"CD_permiso\"='editarContenidoArea'"
  else
    psql_local -c "update public.areas set \"BL_estado\"=true where \"ID_organizacion\"=2 and \"ID_proyecto\"='p' and \"ID_area\"='a'"
  fi
done
psql_local <<'SQL'
begin;
set local role authenticated;
select set_config('request.jwt.claim.sub','00000000-0000-4000-8000-000000000001',true);
do $$
declare id uuid;
begin
 id:=public."guardarcontextoArea"(2,'p','a',null,'C','C',0,true);
 begin perform public."guardarcontextoArea"(2,'otro','a',id,'C','C',0,true); raise exception 'Cruce permitido';
 exception when raise_exception then if sqlerrm='Cruce permitido' then raise; end if; end;
 perform public."guardarcontextoArea"(2,'p','a',id,'C','C',0,false);
 begin perform public."guardarcontextoArea"(2,'p','a',id,'C','C',0,true); raise exception 'Reactivación permitida';
 exception when raise_exception then if sqlerrm='Reactivación permitida' then raise; end if; end;
end $$;
rollback;
SQL
echo 'Bloqueos, desactivación y alcance verificados.'
