\pset pager off
\pset format unaligned
\pset tuples_only on
select 'TABLE|'||n.nspname||'.'||c.relname||'|rls='||c.relrowsecurity||'|'||r.rolname||'|'||
 concat_ws(',', case when has_table_privilege(r.oid,c.oid,'SELECT') then 'SELECT' end,
 case when has_table_privilege(r.oid,c.oid,'INSERT') then 'INSERT' end,
 case when has_table_privilege(r.oid,c.oid,'UPDATE') then 'UPDATE' end,
 case when has_table_privilege(r.oid,c.oid,'DELETE') then 'DELETE' end)
from pg_class c join pg_namespace n on n.oid=c.relnamespace
cross join pg_roles r where r.rolname in ('anon','authenticated','service_role','tasky_trabajador_laboratorio','postgres')
and c.relkind in ('r','p') and ((n.nspname='public' and c.relname in ('organizaciones','proyectos','areas','chats','mensajes','resumenChat','archivos','archivosMensaje','reglasArea','contextoArea','tasky_chat_history')) or
(n.nspname='identidad' and c.relname in ('membresiasOrganizacion','propietariosChat','accesosArchivo','ejecucionesAsistente','concesionesAsistente','versionesContextoArea')))
order by n.nspname,c.relname,r.rolname;
select 'RPC|'||n.nspname||'.'||p.proname||'('||pg_get_function_identity_arguments(p.oid)||')|definer='||p.prosecdef||'|'||r.rolname
from pg_proc p join pg_namespace n on n.oid=p.pronamespace cross join pg_roles r
where n.nspname in ('public','identidad') and r.rolname in ('anon','authenticated','service_role','tasky_trabajador_laboratorio')
and has_function_privilege(r.oid,p.oid,'EXECUTE') and (n.nspname='identidad' or p.proname not in ('auditarFila'))
order by n.nspname,p.proname,r.rolname;
-- Test de privilegios por rol: usa SET ROLE y no modifica filas.
set role anon;
do $$begin if has_table_privilege(current_user,'public.mensajes','UPDATE') then raise exception 'anon puede modificar mensajes'; end if; end$$;
reset role;
set role authenticated;
do $$begin if has_table_privilege(current_user,'public.mensajes','UPDATE') then raise exception 'authenticated puede modificar mensajes'; end if; end$$;
reset role;
set role tasky_trabajador_laboratorio;
do $$begin if has_table_privilege(current_user,'public.mensajes','UPDATE') then raise exception 'trabajador puede modificar mensajes directamente'; end if; end$$;
reset role;

-- Comprueba DML real en una fila sintética, y revierte la transacción.
begin;
set local role service_role;
do $$declare n integer; begin
 update public.mensajes set "DS_contenido"='modificado en prueba' where "ID_organizacion"=1 and "ID_proyecto"='p' and "ID_area"='a' and "ID_chat"='c' and "ID_mensaje"='m';
 get diagnostics n = row_count; if n<>1 then raise exception 'service_role no pudo modificar la fila sintética'; end if;
end$$;
rollback;
do $$begin if (select "DS_contenido" from public.mensajes where "ID_organizacion"=1 and "ID_proyecto"='p' and "ID_area"='a' and "ID_chat"='c' and "ID_mensaje"='m') <> 'Mensaje activo' then raise exception 'Falló rollback'; end if; end$$;
begin;
set local role authenticated;
do $$begin
 begin update public.mensajes set "DS_contenido"='no permitido' where false; raise exception 'UPDATE inesperadamente permitido';
 exception when insufficient_privilege then null; end;
end$$;
rollback;
select 'ASSERT|service_role actualiza; authenticated rechazado; rollback verificado';

-- Identidad sintética: registrarse no concede la organización histórica.
begin;
insert into auth.users (id,email,email_confirmed_at) values ('00000000-0000-4000-8000-000000000091','frontera@example.invalid',now());
select set_config('request.jwt.claim.sub','00000000-0000-4000-8000-000000000091',true);
set local role authenticated;
do $$ begin
 if exists (select 1 from public."misOrganizaciones"()) then raise exception 'Organización inesperada al alta'; end if;
 perform public."crearOrganizacion"('Sintética');
 if exists (select 1 from public."misOrganizaciones"() where "ID_organizacion"=1) then raise exception 'Asignación automática de organización 1'; end if;
 if (select count(*) from public."misOrganizaciones"())<>1 then raise exception 'Organización nueva ausente'; end if;
end $$;
rollback;
select 'ASSERT|identidad nueva sin organización 1 y organización propia creada; rollback';
