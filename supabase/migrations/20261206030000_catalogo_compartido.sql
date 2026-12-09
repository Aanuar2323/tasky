begin;
insert into identidad.permisos ("CD_permiso") values ('consultarCatalogoCompartido'),('editarContenidoArea') on conflict do nothing;
insert into identidad."plantillaPermisosRol" ("CD_rol","CD_permiso") values
 ('propietario','consultarCatalogoCompartido'),('propietario','editarContenidoArea'),('miembro','consultarCatalogoCompartido') on conflict do nothing;
insert into identidad."permisosRol" ("ID_organizacion","CD_rol","CD_permiso")
select r."ID_organizacion",p."CD_rol",p."CD_permiso" from identidad."rolesOrganizacion" r
join identidad."plantillaPermisosRol" p using ("CD_rol")
where p."CD_permiso" in ('consultarCatalogoCompartido','editarContenidoArea')
on conflict do nothing;

create function identidad."permisoCompartido"(org integer, permiso text) returns boolean
language sql stable security definer set search_path='' as $$
 select exists (select from identidad."membresiasOrganizacion" m
 join identidad."perfilesUsuario" u using ("ID_usuario")
 join public.organizaciones o using ("ID_organizacion")
 join identidad."rolesOrganizacion" r using ("ID_organizacion","CD_rol")
 join identidad."permisosRol" pr using ("ID_organizacion","CD_rol")
 join identidad.permisos p using ("CD_permiso")
 where m."ID_organizacion"=org and m."ID_usuario"=auth.uid() and p."CD_permiso"=permiso
 and m."BL_estado" and u."BL_estado" and o."BL_estado" and r."BL_estado" and pr."BL_estado" and p."BL_estado");
$$;
revoke all on function identidad."permisoCompartido"(integer,text) from public,anon,authenticated,service_role;

create function public."catalogoCompartido"(org integer) returns jsonb
language plpgsql stable security definer set search_path='' as $$
begin
 if not identidad."permisoCompartido"(org,'consultarCatalogoCompartido') then raise exception 'Acceso denegado' using errcode='42501'; end if;
 return coalesce((select jsonb_agg(jsonb_build_object('id',p."ID_proyecto",'nombre',p."DS_nombre",'areas',
  coalesce((select jsonb_agg(jsonb_build_object('id',a."ID_area",'nombre',a."DS_nombre",'orden',a."NU_orden") order by a."NU_orden",a."ID_area")
    from public.areas a where a."ID_organizacion"=org and a."ID_proyecto"=p."ID_proyecto" and a."BL_estado"),'[]'::jsonb)) order by p."ID_proyecto")
 from public.proyectos p where p."ID_organizacion"=org and p."BL_estado"),'[]'::jsonb);
end $$;

create table public."reglasArea" (
 "ID_organizacion" integer not null references public.organizaciones,
 "ID_proyecto" text not null,
 "ID_area" text not null,
 "ID_regla" uuid not null default gen_random_uuid(),
 "DS_nombre" text not null check (length(btrim("DS_nombre")) between 1 and 120),
 "DS_contenido" text not null,
 "NU_orden" integer not null check ("NU_orden">=0),
 "BL_estado" boolean not null default true,
 "DT_fechaCreacion" timestamptz not null default statement_timestamp(),
 "DS_programaCreacion" text not null default 'contenidoCompartido',
 "DT_fechaModificacion" timestamptz not null default statement_timestamp(),
 "DS_programaModificacion" text not null default 'contenidoCompartido',
 primary key ("ID_organizacion","ID_proyecto","ID_area","ID_regla"),
 foreign key ("ID_organizacion","ID_proyecto","ID_area") references public.areas
);
alter table public."reglasArea" enable row level security;
revoke all on public."reglasArea" from public,anon,authenticated,service_role;
create trigger "auditarCambios" before insert or update on public."reglasArea" for each row execute function public."auditarFila"();
create function public."listarreglasArea"(org integer, proyecto text, area text) returns table ("ID_regla" uuid,"DS_nombre" text,"DS_contenido" text,"NU_orden" integer)
language plpgsql stable security definer set search_path='' as $$
begin
 if not identidad."permisoCompartido"(org,'consultarCatalogoCompartido') then raise exception 'Acceso denegado' using errcode='42501'; end if;
 return query select x."ID_regla",x."DS_nombre",x."DS_contenido",x."NU_orden"
 from public."reglasArea" x join public.areas a using ("ID_organizacion","ID_proyecto","ID_area")
 join public.proyectos p using ("ID_organizacion","ID_proyecto")
 where x."ID_organizacion"=org and x."ID_proyecto"=proyecto and x."ID_area"=area and x."BL_estado" and a."BL_estado" and p."BL_estado"
 order by x."NU_orden",x."ID_regla";
end $$;
create function public."guardarreglasArea"(org integer, proyecto text, area text, item uuid, nombre text, contenido text, orden integer, activo boolean) returns uuid
language plpgsql security definer set search_path='' as $$
declare resultado uuid;
begin
 if not identidad."permisoCompartido"(org,'editarContenidoArea') then raise exception 'Acceso denegado' using errcode='42501'; end if;
 perform 1 from public.areas a join public.proyectos p using ("ID_organizacion","ID_proyecto")
 where a."ID_organizacion"=org and a."ID_proyecto"=proyecto and a."ID_area"=area and a."BL_estado" and p."BL_estado" for share;
 if not found then raise exception 'Área no disponible'; end if;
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
revoke all on function public."listarreglasArea"(integer,text,text),public."guardarreglasArea"(integer,text,text,uuid,text,text,integer,boolean) from public,anon,authenticated,service_role;
grant execute on function public."listarreglasArea"(integer,text,text),public."guardarreglasArea"(integer,text,text,uuid,text,text,integer,boolean) to authenticated;

create table public."contextoArea" (
 "ID_organizacion" integer not null references public.organizaciones,
 "ID_proyecto" text not null,
 "ID_area" text not null,
 "ID_contexto" uuid not null default gen_random_uuid(),
 "DS_nombre" text not null check (length(btrim("DS_nombre")) between 1 and 120),
 "DS_contenido" text not null,
 "NU_orden" integer not null check ("NU_orden">=0),
 "BL_estado" boolean not null default true,
 "DT_fechaCreacion" timestamptz not null default statement_timestamp(),
 "DS_programaCreacion" text not null default 'contenidoCompartido',
 "DT_fechaModificacion" timestamptz not null default statement_timestamp(),
 "DS_programaModificacion" text not null default 'contenidoCompartido',
 primary key ("ID_organizacion","ID_proyecto","ID_area","ID_contexto"),
 foreign key ("ID_organizacion","ID_proyecto","ID_area") references public.areas
);
alter table public."contextoArea" enable row level security;
revoke all on public."contextoArea" from public,anon,authenticated,service_role;
create trigger "auditarCambios" before insert or update on public."contextoArea" for each row execute function public."auditarFila"();
create function public."listarcontextoArea"(org integer, proyecto text, area text) returns table ("ID_contexto" uuid,"DS_nombre" text,"DS_contenido" text,"NU_orden" integer)
language plpgsql stable security definer set search_path='' as $$
begin
 if not identidad."permisoCompartido"(org,'consultarCatalogoCompartido') then raise exception 'Acceso denegado' using errcode='42501'; end if;
 return query select x."ID_contexto",x."DS_nombre",x."DS_contenido",x."NU_orden"
 from public."contextoArea" x join public.areas a using ("ID_organizacion","ID_proyecto","ID_area")
 join public.proyectos p using ("ID_organizacion","ID_proyecto")
 where x."ID_organizacion"=org and x."ID_proyecto"=proyecto and x."ID_area"=area and x."BL_estado" and a."BL_estado" and p."BL_estado"
 order by x."NU_orden",x."ID_contexto";
end $$;
create function public."guardarcontextoArea"(org integer, proyecto text, area text, item uuid, nombre text, contenido text, orden integer, activo boolean) returns uuid
language plpgsql security definer set search_path='' as $$
declare resultado uuid;
begin
 if not identidad."permisoCompartido"(org,'editarContenidoArea') then raise exception 'Acceso denegado' using errcode='42501'; end if;
 perform 1 from public.areas a join public.proyectos p using ("ID_organizacion","ID_proyecto")
 where a."ID_organizacion"=org and a."ID_proyecto"=proyecto and a."ID_area"=area and a."BL_estado" and p."BL_estado" for share;
 if not found then raise exception 'Área no disponible'; end if;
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
revoke all on function public."listarcontextoArea"(integer,text,text),public."guardarcontextoArea"(integer,text,text,uuid,text,text,integer,boolean) from public,anon,authenticated,service_role;
grant execute on function public."listarcontextoArea"(integer,text,text),public."guardarcontextoArea"(integer,text,text,uuid,text,text,integer,boolean) to authenticated;
revoke all on function public."catalogoCompartido"(integer) from public,anon,authenticated,service_role;
grant execute on function public."catalogoCompartido"(integer) to authenticated;
commit;
