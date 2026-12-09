begin;
create table identidad."accesosArchivo" (
  "ID_organizacion" integer not null references public.organizaciones,
  "ID_proyecto" text not null,
  "ID_archivo" text not null,
  "ID_area" text not null,
  "CD_visibilidad" text not null check ("CD_visibilidad" in ('privado','compartido')),
  "ID_chatPrivado" text,
  "ID_usuarioPropietario" uuid,
  "DT_fechaPublicacion" timestamptz,
  "BL_estado" boolean not null default true,
  "DT_fechaCreacion" timestamptz not null default statement_timestamp(),
  "DS_programaCreacion" text not null default 'accesoArchivo',
  "DT_fechaModificacion" timestamptz not null default statement_timestamp(),
  "DS_programaModificacion" text not null default 'accesoArchivo',
  primary key ("ID_organizacion","ID_proyecto","ID_archivo"),
  foreign key ("ID_organizacion","ID_proyecto","ID_archivo") references public.archivos,
  foreign key ("ID_organizacion","ID_proyecto","ID_area") references public.areas,
  foreign key ("ID_organizacion","ID_usuarioPropietario") references identidad."membresiasOrganizacion",
  foreign key ("ID_organizacion","ID_proyecto","ID_area","ID_chatPrivado","ID_usuarioPropietario")
    references identidad."propietariosChat" ("ID_organizacion","ID_proyecto","ID_area","ID_chat","ID_usuarioPropietario"),
  check (("CD_visibilidad"='privado' and "ID_chatPrivado" is not null and "ID_usuarioPropietario" is not null)
      or ("CD_visibilidad"='compartido' and "ID_chatPrivado" is null and "ID_usuarioPropietario" is null))
);
alter table identidad."accesosArchivo" enable row level security;
revoke all on identidad."accesosArchivo" from public,anon,authenticated,service_role;
create trigger "auditarCambios" before insert or update on identidad."accesosArchivo"
for each row execute function public."auditarFila"();

create function public."resolverArchivoV2"(org integer, proyecto text, archivo text)
returns table ("ID_archivo" text,"ID_area" text,"CD_visibilidad" text,"NU_bytes" bigint,"DS_tipoMime" text)
language plpgsql security definer set search_path='' as $$
declare acceso identidad."accesosArchivo";
begin
 select x.* into acceso from identidad."accesosArchivo" x
 join public.archivos f using ("ID_organizacion","ID_proyecto","ID_archivo")
 join public.areas a on (a."ID_organizacion",a."ID_proyecto",a."ID_area")=(x."ID_organizacion",x."ID_proyecto",x."ID_area")
 join public.proyectos p on (p."ID_organizacion",p."ID_proyecto")=(x."ID_organizacion",x."ID_proyecto")
 where x."ID_organizacion"=org and x."ID_proyecto"=proyecto and x."ID_archivo"=archivo
 and x."BL_estado" and x."DT_fechaPublicacion" is not null and f."BL_estado" and a."BL_estado" and p."BL_estado"
 and f."ID_area"=x."ID_area";
 if not found then return; end if;
 if acceso."CD_visibilidad"='privado' then
   begin
     perform identidad."bloquearChatPropio"(org,proyecto,acceso."ID_area",acceso."ID_chatPrivado");
   exception when insufficient_privilege or raise_exception then return;
   end;
 elsif not identidad."permisoCompartido"(org,'consultarCatalogoCompartido') then
   return;
 end if;
 return query select f."ID_archivo",acceso."ID_area",acceso."CD_visibilidad",f."NU_bytes",f."DS_tipoMime"
 from public.archivos f where f."ID_organizacion"=org and f."ID_proyecto"=proyecto and f."ID_archivo"=archivo and f."BL_estado";
end $$;
revoke all on function public."resolverArchivoV2"(integer,text,text) from public,anon,authenticated,service_role;
grant execute on function public."resolverArchivoV2"(integer,text,text) to authenticated;
commit;
