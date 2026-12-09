begin;
insert into identidad.permisos ("CD_permiso") values ('editarCatalogoCompartido') on conflict do nothing;
insert into identidad."plantillaPermisosRol" ("CD_rol","CD_permiso")
values ('propietario','editarCatalogoCompartido') on conflict do nothing;
insert into identidad."permisosRol" ("ID_organizacion","CD_rol","CD_permiso")
select r."ID_organizacion",r."CD_rol",p."CD_permiso"
from identidad."rolesOrganizacion" r join identidad."plantillaPermisosRol" p using ("CD_rol")
where p."CD_permiso"='editarCatalogoCompartido' on conflict do nothing;

create function public."crearProyectoV2"(org integer, nombre text) returns text
language plpgsql security definer set search_path='' as $$
declare nuevo text := gen_random_uuid()::text;
begin
 if nombre is null or length(btrim(nombre)) not between 1 and 120 then raise exception 'Nombre inválido' using errcode='22023'; end if;
 perform 1 from identidad."membresiasOrganizacion" m
 join identidad."perfilesUsuario" u using ("ID_usuario")
 join public.organizaciones o using ("ID_organizacion")
 join identidad."rolesOrganizacion" r using ("ID_organizacion","CD_rol")
 join identidad."permisosRol" pr using ("ID_organizacion","CD_rol")
 join identidad.permisos p using ("CD_permiso")
 where m."ID_organizacion"=org and m."ID_usuario"=auth.uid() and p."CD_permiso"='editarCatalogoCompartido'
 and m."BL_estado" and u."BL_estado" and o."BL_estado" and r."BL_estado" and pr."BL_estado" and p."BL_estado" for share;
 if not found then raise exception 'Acceso denegado' using errcode='42501'; end if;
 insert into public.proyectos ("ID_organizacion","ID_proyecto","DS_nombre","DS_programaCreacion","DS_programaModificacion")
 values (org,nuevo,btrim(nombre),'crearProyectoV2','crearProyectoV2');
 return nuevo;
end $$;

create function public."crearAreaV2"(org integer, proyecto text, nombre text) returns text
language plpgsql security definer set search_path='' as $$
declare nueva text := gen_random_uuid()::text;
begin
 if nombre is null or length(btrim(nombre)) not between 1 and 120 then raise exception 'Nombre inválido' using errcode='22023'; end if;
 perform 1 from identidad."membresiasOrganizacion" m
 join identidad."perfilesUsuario" u using ("ID_usuario")
 join public.organizaciones o using ("ID_organizacion")
 join identidad."rolesOrganizacion" r using ("ID_organizacion","CD_rol")
 join identidad."permisosRol" pr using ("ID_organizacion","CD_rol")
 join identidad.permisos p using ("CD_permiso")
 join public.proyectos pj using ("ID_organizacion")
 where m."ID_organizacion"=org and m."ID_usuario"=auth.uid() and p."CD_permiso"='editarCatalogoCompartido'
 and pj."ID_proyecto"=proyecto and m."BL_estado" and u."BL_estado" and o."BL_estado" and r."BL_estado"
 and pr."BL_estado" and p."BL_estado" and pj."BL_estado" for share;
 if not found then raise exception 'Acceso denegado' using errcode='42501'; end if;
 insert into public.areas ("ID_organizacion","ID_proyecto","ID_area","DS_nombre","NU_orden","DS_programaCreacion","DS_programaModificacion")
 values (org,proyecto,nueva,btrim(nombre),0,'crearAreaV2','crearAreaV2');
 return nueva;
end $$;

create function public."anexarMensajeUsuarioV2"(org integer, proyecto text, area text, chat text, contenido text)
returns table ("ID_mensaje" text,"NU_orden" bigint)
language plpgsql security definer set search_path='' as $$
declare nuevo text := gen_random_uuid()::text; orden bigint;
begin
 if contenido is null or length(btrim(contenido))=0 or octet_length(contenido)>65536 then
   raise exception 'Contenido inválido' using errcode='22023';
 end if;
 perform identidad."bloquearAccesoChat"(org,proyecto,area);
 perform 1 from identidad."propietariosChat" t where t."ID_organizacion"=org and t."ID_proyecto"=proyecto
 and t."ID_area"=area and t."ID_chat"=chat and t."ID_usuarioPropietario"=auth.uid() and t."BL_estado" for share;
 if not found then raise exception 'Chat no disponible'; end if;
 perform 1 from public.chats c where c."ID_organizacion"=org and c."ID_proyecto"=proyecto and c."ID_area"=area
 and c."ID_chat"=chat and c."BL_estado" for update;
 if not found then raise exception 'Chat no disponible'; end if;
 select coalesce(max(m."NU_orden"),-1)+1 into orden from public.mensajes m
 where m."ID_organizacion"=org and m."ID_proyecto"=proyecto and m."ID_area"=area and m."ID_chat"=chat;
 insert into public.mensajes ("ID_organizacion","ID_proyecto","ID_area","ID_chat","ID_mensaje","NU_orden","CD_rol","DS_contenido","DS_programaCreacion","DS_programaModificacion")
 values (org,proyecto,area,chat,nuevo,orden,'usuario',contenido,'anexarMensajeUsuarioV2','anexarMensajeUsuarioV2');
 return query select nuevo,orden;
end $$;
revoke all on function public."crearProyectoV2"(integer,text),public."crearAreaV2"(integer,text,text),public."anexarMensajeUsuarioV2"(integer,text,text,text,text) from public,anon,authenticated,service_role;
grant execute on function public."crearProyectoV2"(integer,text),public."crearAreaV2"(integer,text,text),public."anexarMensajeUsuarioV2"(integer,text,text,text,text) to authenticated;
commit;
