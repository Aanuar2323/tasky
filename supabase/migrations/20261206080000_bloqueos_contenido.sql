begin;
create or replace function public."guardarreglasArea"(org integer, proyecto text, area text, item uuid, nombre text, contenido text, orden integer, activo boolean) returns uuid
language plpgsql security definer set search_path='' as $$
declare resultado uuid;
begin
 perform 1 from identidad."membresiasOrganizacion" m
 join identidad."perfilesUsuario" u using ("ID_usuario")
 join public.organizaciones o using ("ID_organizacion")
 join identidad."rolesOrganizacion" r using ("ID_organizacion","CD_rol")
 join identidad."permisosRol" pr using ("ID_organizacion","CD_rol")
 join identidad.permisos p using ("CD_permiso")
 join public.proyectos pj using ("ID_organizacion")
 join public.areas a using ("ID_organizacion","ID_proyecto")
 where m."ID_organizacion"=org and m."ID_usuario"=auth.uid() and p."CD_permiso"='editarContenidoArea'
 and pj."ID_proyecto"=proyecto and a."ID_area"=area and m."BL_estado" and u."BL_estado" and o."BL_estado"
 and r."BL_estado" and pr."BL_estado" and p."BL_estado" and pj."BL_estado" and a."BL_estado" for share;
 if not found then raise exception 'Acceso denegado' using errcode='42501'; end if;
 if item is null then
  if activo is distinct from true then raise exception 'Estado inválido'; end if;
  insert into public."reglasArea" ("ID_organizacion","ID_proyecto","ID_area","DS_nombre","DS_contenido","NU_orden") values (org,proyecto,area,nombre,contenido,orden) returning "ID_regla" into resultado;
 else
  update public."reglasArea" set "DS_nombre"=nombre,"DS_contenido"=contenido,"NU_orden"=orden,"BL_estado"=activo,"DS_programaModificacion"='contenidoCompartido'
  where "ID_organizacion"=org and "ID_proyecto"=proyecto and "ID_area"=area and "ID_regla"=item and "BL_estado" and activo is not null returning "ID_regla" into resultado;
  if not found then raise exception 'Contenido no disponible'; end if;
 end if;
 return resultado;
end $$;
create or replace function public."guardarcontextoArea"(org integer, proyecto text, area text, item uuid, nombre text, contenido text, orden integer, activo boolean) returns uuid
language plpgsql security definer set search_path='' as $$
declare resultado uuid;
begin
 perform 1 from identidad."membresiasOrganizacion" m
 join identidad."perfilesUsuario" u using ("ID_usuario")
 join public.organizaciones o using ("ID_organizacion")
 join identidad."rolesOrganizacion" r using ("ID_organizacion","CD_rol")
 join identidad."permisosRol" pr using ("ID_organizacion","CD_rol")
 join identidad.permisos p using ("CD_permiso")
 join public.proyectos pj using ("ID_organizacion")
 join public.areas a using ("ID_organizacion","ID_proyecto")
 where m."ID_organizacion"=org and m."ID_usuario"=auth.uid() and p."CD_permiso"='editarContenidoArea'
 and pj."ID_proyecto"=proyecto and a."ID_area"=area and m."BL_estado" and u."BL_estado" and o."BL_estado"
 and r."BL_estado" and pr."BL_estado" and p."BL_estado" and pj."BL_estado" and a."BL_estado" for share;
 if not found then raise exception 'Acceso denegado' using errcode='42501'; end if;
 if item is null then
  if activo is distinct from true then raise exception 'Estado inválido'; end if;
  insert into public."contextoArea" ("ID_organizacion","ID_proyecto","ID_area","DS_nombre","DS_contenido","NU_orden") values (org,proyecto,area,nombre,contenido,orden) returning "ID_contexto" into resultado;
 else
  update public."contextoArea" set "DS_nombre"=nombre,"DS_contenido"=contenido,"NU_orden"=orden,"BL_estado"=activo,"DS_programaModificacion"='contenidoCompartido'
  where "ID_organizacion"=org and "ID_proyecto"=proyecto and "ID_area"=area and "ID_contexto"=item and "BL_estado" and activo is not null returning "ID_contexto" into resultado;
  if not found then raise exception 'Contenido no disponible'; end if;
 end if;
 return resultado;
end $$;
commit;
