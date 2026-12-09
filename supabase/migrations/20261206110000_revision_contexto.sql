begin;
create table identidad."versionesContextoArea" (
 "ID_organizacion" integer not null references public.organizaciones,
 "ID_proyecto" text not null,
 "ID_area" text not null,
 "ID_revision" uuid not null default gen_random_uuid(),
 "BL_estado" boolean not null default true,
 "DT_fechaCreacion" timestamptz not null default statement_timestamp(),
 "DS_programaCreacion" text not null default 'revisionContexto',
 "DT_fechaModificacion" timestamptz not null default statement_timestamp(),
 "DS_programaModificacion" text not null default 'revisionContexto',
 primary key ("ID_organizacion","ID_proyecto","ID_area"),
 foreign key ("ID_organizacion","ID_proyecto","ID_area") references public.areas
);
alter table identidad."versionesContextoArea" enable row level security;
revoke all on identidad."versionesContextoArea" from public,anon,authenticated,service_role,tasky_trabajador_laboratorio;
create trigger "auditarCambios" before insert or update on identidad."versionesContextoArea" for each row execute function public."auditarFila"();
insert into identidad."versionesContextoArea" ("ID_organizacion","ID_proyecto","ID_area")
select "ID_organizacion","ID_proyecto","ID_area" from public.areas;

create function identidad."revisarContextoArea"() returns trigger
language plpgsql security definer set search_path='' as $$
declare org integer; proyecto text; area text;
begin
 if tg_op='UPDATE' and (old."ID_organizacion",old."ID_proyecto",old."ID_area") is distinct from
   (new."ID_organizacion",new."ID_proyecto",new."ID_area") then
   raise exception 'El ámbito del contenido es inmutable';
 end if;
 if tg_op='DELETE' then org:=old."ID_organizacion"; proyecto:=old."ID_proyecto"; area:=old."ID_area";
 else org:=new."ID_organizacion"; proyecto:=new."ID_proyecto"; area:=new."ID_area"; end if;
 insert into identidad."versionesContextoArea" as v ("ID_organizacion","ID_proyecto","ID_area","ID_revision")
 values (org,proyecto,area,gen_random_uuid())
 on conflict ("ID_organizacion","ID_proyecto","ID_area") do update
 set "ID_revision"=excluded."ID_revision","DS_programaModificacion"='revisionContexto';
 if tg_op='DELETE' then return old; end if;
 return new;
end $$;
revoke all on function identidad."revisarContextoArea"() from public,anon,authenticated,service_role,tasky_trabajador_laboratorio;
create trigger "revisarContexto" after insert or update or delete on public."reglasArea"
for each row execute function identidad."revisarContextoArea"();
create trigger "revisarContexto" after insert or update or delete on public."contextoArea"
for each row execute function identidad."revisarContextoArea"();
create or replace function identidad."prepararEjecucionLaboratorio"(org integer, ejecucion uuid, concesion uuid)
returns jsonb language plpgsql security definer set search_path='' as $$
declare e identidad."ejecucionesAsistente"; datos jsonb; origen bigint;
begin
 -- Lectura inicial para localizar el ámbito. Se revalida tras bloquear la cadena.
 select * into e from identidad."ejecucionesAsistente" x where x."ID_organizacion"=org and x."ID_ejecucion"=ejecucion;
 if not found then raise exception 'Ejecución no disponible'; end if;
 perform 1 from identidad."membresiasOrganizacion" m
 join identidad."perfilesUsuario" u using ("ID_usuario")
 join public.organizaciones o using ("ID_organizacion")
 join identidad."rolesOrganizacion" r using ("ID_organizacion","CD_rol")
 join identidad."permisosRol" pr using ("ID_organizacion","CD_rol")
 join identidad.permisos p using ("CD_permiso")
 join identidad."permisosRol" pc on (pc."ID_organizacion",pc."CD_rol")=(m."ID_organizacion",m."CD_rol") and pc."CD_permiso"='usarChatPrivado'
 join identidad.permisos pp on pp."CD_permiso"=pc."CD_permiso"
 join public.proyectos pj on pj."ID_organizacion"=m."ID_organizacion"
 join public.areas a on (a."ID_organizacion",a."ID_proyecto")=(pj."ID_organizacion",pj."ID_proyecto")
 join public.chats c on (c."ID_organizacion",c."ID_proyecto",c."ID_area")=(a."ID_organizacion",a."ID_proyecto",a."ID_area")
 join identidad."propietariosChat" t on (t."ID_organizacion",t."ID_proyecto",t."ID_area",t."ID_chat")=(c."ID_organizacion",c."ID_proyecto",c."ID_area",c."ID_chat")
 where m."ID_organizacion"=org and m."ID_usuario"=e."ID_usuarioSolicitante" and p."CD_permiso"='solicitarRespuestaAsistente'
 and pj."ID_proyecto"=e."ID_proyecto" and a."ID_area"=e."ID_area" and c."ID_chat"=e."ID_chat"
 and t."ID_usuarioPropietario"=e."ID_usuarioSolicitante"
 and m."BL_estado" and u."BL_estado" and o."BL_estado" and r."BL_estado" and pr."BL_estado" and p."BL_estado" and pc."BL_estado" and pp."BL_estado"
 and pj."BL_estado" and a."BL_estado" and c."BL_estado" and t."BL_estado" for share;
 if not found then raise exception 'Ejecución no disponible'; end if;
 perform 1 from identidad."ejecucionesAsistente" x join identidad."concesionesAsistente" l using ("ID_organizacion","ID_ejecucion")
 where x."ID_organizacion"=org and x."ID_ejecucion"=ejecucion and x."BL_estado" and x."CD_estado"='pendiente'
 and x."ID_usuarioSolicitante"=e."ID_usuarioSolicitante" and x."ID_proyecto"=e."ID_proyecto"
 and x."ID_area"=e."ID_area" and x."ID_chat"=e."ID_chat" and x."ID_mensajeOrigen"=e."ID_mensajeOrigen"
 and l."BL_estado" and l."CD_estado"='reclamada' and l."ID_concesion"=concesion and l."DT_vencimiento">clock_timestamp() for share;
 if not found then raise exception 'Ejecución no disponible'; end if;
 select m."NU_orden" into origen from public.mensajes m
 where m."ID_organizacion"=org and m."ID_proyecto"=e."ID_proyecto" and m."ID_area"=e."ID_area"
 and m."ID_chat"=e."ID_chat" and m."ID_mensaje"=e."ID_mensajeOrigen" and m."CD_rol"='usuario' and m."BL_estado" for share;
 if not found then raise exception 'Ejecución no disponible'; end if;

 -- Las filas se acotan y se mide su JSON antes de construir los arrays.
 with reglas as materialized (
   select r."ID_regla",r."NU_orden",r."DS_nombre",r."DS_contenido"
   from public."reglasArea" r where r."ID_organizacion"=org and r."ID_proyecto"=e."ID_proyecto" and r."ID_area"=e."ID_area" and r."BL_estado"
   order by r."NU_orden",r."ID_regla" limit 101
 ), contexto as materialized (
   select c."ID_contexto",c."NU_orden",c."DS_nombre",c."DS_contenido"
   from public."contextoArea" c where c."ID_organizacion"=org and c."ID_proyecto"=e."ID_proyecto" and c."ID_area"=e."ID_area" and c."BL_estado"
   order by c."NU_orden",c."ID_contexto" limit 101
 ), mensajes as materialized (
   select m."NU_orden",m."CD_rol",m."DS_contenido"
   from public.mensajes m where m."ID_organizacion"=org and m."ID_proyecto"=e."ID_proyecto" and m."ID_area"=e."ID_area"
   and m."ID_chat"=e."ID_chat" and m."BL_estado" and m."NU_orden"<=origen order by m."NU_orden" limit 201
 ), piezas as materialized (
   select 'r' tipo,"NU_orden" orden,"ID_regla"::text clave,
     jsonb_build_object('nombre',"DS_nombre",'contenido',"DS_contenido") valor from reglas
   union all
   select 'c',"NU_orden","ID_contexto"::text,jsonb_build_object('nombre',"DS_nombre",'contenido',"DS_contenido") from contexto
   union all
   select 'm',"NU_orden",''::text,jsonb_build_object('rol',"CD_rol",'contenido',"DS_contenido") from mensajes
 ), limites as (
   select count(*) filter (where tipo='r') nr,count(*) filter (where tipo='c') nc,
     count(*) filter (where tipo='m') nm,coalesce(sum(octet_length(valor::text)),0) bytes from piezas
 )
 select case when nr<=100 and nc<=100 and nm<=200 and
   bytes + 2*greatest(nr-1,0) + 2*greatest(nc-1,0) + 2*greatest(nm-1,0) +
     octet_length(jsonb_build_object('reglas','[]'::jsonb,'contexto','[]'::jsonb,'mensajes','[]'::jsonb)::text) <=262144 then
   jsonb_build_object(
     'reglas',coalesce((select jsonb_agg(valor order by orden,clave) from piezas where tipo='r'),'[]'::jsonb),
     'contexto',coalesce((select jsonb_agg(valor order by orden,clave) from piezas where tipo='c'),'[]'::jsonb),
     'mensajes',coalesce((select jsonb_agg(valor order by orden,clave) from piezas where tipo='m'),'[]'::jsonb))
   else null end into datos from limites;
 if datos is null or octet_length(datos::text)>262144 then raise exception 'Captura excede los límites'; end if;
 return datos;
end $$;

commit;
