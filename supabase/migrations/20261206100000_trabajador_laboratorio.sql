begin;
create role tasky_trabajador_laboratorio nologin noinherit;
grant usage on schema identidad to tasky_trabajador_laboratorio;

create table identidad."concesionesAsistente" (
 "ID_organizacion" integer not null,
 "ID_ejecucion" uuid not null,
 "CD_estado" text not null default 'pendiente' check ("CD_estado" in ('pendiente','reclamada')),
 "ID_concesion" uuid,
 "DT_vencimiento" timestamptz,
 "NU_intento" integer not null default 0 check ("NU_intento">=0),
 "ID_respuesta" text,
 "BL_estado" boolean not null default true,
 "DT_fechaCreacion" timestamptz not null default statement_timestamp(),
 "DS_programaCreacion" text not null default 'trabajadorLaboratorio',
 "DT_fechaModificacion" timestamptz not null default statement_timestamp(),
 "DS_programaModificacion" text not null default 'trabajadorLaboratorio',
 primary key ("ID_organizacion","ID_ejecucion"),
 foreign key ("ID_organizacion","ID_ejecucion") references identidad."ejecucionesAsistente",
 check (("CD_estado"='pendiente' and "ID_concesion" is null and "DT_vencimiento" is null)
     or ("CD_estado"='reclamada' and "ID_concesion" is not null and "DT_vencimiento" is not null))
);
alter table identidad."concesionesAsistente" enable row level security;
revoke all on identidad."concesionesAsistente" from public,anon,authenticated,service_role,tasky_trabajador_laboratorio;
create trigger "auditarCambios" before insert or update on identidad."concesionesAsistente" for each row execute function public."auditarFila"();

create function identidad."reclamarEjecucionLaboratorio"()
returns table ("ID_organizacion" integer,"ID_ejecucion" uuid,"ID_concesion" uuid,"DT_vencimiento" timestamptz,"NU_intento" integer)
language plpgsql security definer set search_path='' as $$
declare e identidad."ejecucionesAsistente"; c identidad."concesionesAsistente"; llave uuid:=gen_random_uuid();
begin
 select x.* into e from identidad."ejecucionesAsistente" x
 left join identidad."concesionesAsistente" l on (l."ID_organizacion",l."ID_ejecucion")=(x."ID_organizacion",x."ID_ejecucion")
 where x."BL_estado" and x."CD_estado"='pendiente'
   and (l."ID_ejecucion" is null or (l."BL_estado" and (l."CD_estado"='pendiente' or l."DT_vencimiento"<=clock_timestamp())))
 order by x."DT_fechaCreacion",x."ID_organizacion",x."ID_ejecucion"
 for update of x skip locked limit 1;
 if not found then return; end if;
 insert into identidad."concesionesAsistente" as l ("ID_organizacion","ID_ejecucion","CD_estado","ID_concesion","DT_vencimiento","NU_intento")
 values (e."ID_organizacion",e."ID_ejecucion",'reclamada',llave,clock_timestamp()+interval '60 seconds',1)
 on conflict on constraint "concesionesAsistente_pkey" do update
 set "CD_estado"='reclamada',"ID_concesion"=excluded."ID_concesion","DT_vencimiento"=excluded."DT_vencimiento",
     "NU_intento"=l."NU_intento"+1,"DS_programaModificacion"='reclamarEjecucionLaboratorio'
 where l."BL_estado" and (l."CD_estado"='pendiente' or l."DT_vencimiento"<=clock_timestamp())
 returning * into c;
 if not found then return; end if;
 return query select c."ID_organizacion",c."ID_ejecucion",c."ID_concesion",c."DT_vencimiento",c."NU_intento";
end $$;

create function identidad."prepararEjecucionLaboratorio"(org integer, ejecucion uuid, concesion uuid)
returns jsonb language plpgsql security definer set search_path='' as $$
declare e identidad."ejecucionesAsistente"; datos jsonb; total bigint; origen bigint;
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
 select jsonb_build_object(
   'reglas',coalesce((select jsonb_agg(jsonb_build_object('nombre',r."DS_nombre",'contenido',r."DS_contenido") order by r."NU_orden",r."ID_regla") from public."reglasArea" r where r."ID_organizacion"=org and r."ID_proyecto"=e."ID_proyecto" and r."ID_area"=e."ID_area" and r."BL_estado"),'[]'::jsonb),
   'contexto',coalesce((select jsonb_agg(jsonb_build_object('nombre',c."DS_nombre",'contenido',c."DS_contenido") order by c."NU_orden",c."ID_contexto") from public."contextoArea" c where c."ID_organizacion"=org and c."ID_proyecto"=e."ID_proyecto" and c."ID_area"=e."ID_area" and c."BL_estado"),'[]'::jsonb),
   'mensajes',coalesce((select jsonb_agg(jsonb_build_object('rol',m."CD_rol",'contenido',m."DS_contenido") order by m."NU_orden") from public.mensajes m where m."ID_organizacion"=org and m."ID_proyecto"=e."ID_proyecto" and m."ID_area"=e."ID_area" and m."ID_chat"=e."ID_chat" and m."BL_estado" and m."NU_orden"<=origen),'[]'::jsonb)
 ) into datos;
 total:=octet_length(datos::text);
 if total>262144 or jsonb_array_length(datos->'mensajes')>200 or jsonb_array_length(datos->'reglas')>100 or jsonb_array_length(datos->'contexto')>100 then
  raise exception 'Captura excede los límites';
 end if;
 return datos;
end $$;

revoke all on function identidad."reclamarEjecucionLaboratorio"(),identidad."prepararEjecucionLaboratorio"(integer,uuid,uuid) from public,anon,authenticated,service_role,tasky_trabajador_laboratorio;
grant execute on function identidad."reclamarEjecucionLaboratorio"(),identidad."prepararEjecucionLaboratorio"(integer,uuid,uuid) to tasky_trabajador_laboratorio;
commit;
