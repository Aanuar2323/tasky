begin;

insert into identidad.permisos ("CD_permiso") values ('solicitarRespuestaAsistente') on conflict do nothing;

create table identidad."ejecucionesAsistente" (
  "ID_organizacion" integer not null references public.organizaciones,
  "ID_ejecucion" uuid not null default gen_random_uuid(),
  "ID_proyecto" text not null,
  "ID_area" text not null,
  "ID_chat" text not null,
  "ID_usuarioSolicitante" uuid not null,
  "ID_mensajeOrigen" text not null,
  "CD_estado" text not null default 'pendiente' check ("CD_estado"='pendiente'),
  "BL_estado" boolean not null default true,
  "DT_fechaCreacion" timestamptz not null default statement_timestamp(),
  "DS_programaCreacion" text not null default 'solicitarRespuestaV2',
  "DT_fechaModificacion" timestamptz not null default statement_timestamp(),
  "DS_programaModificacion" text not null default 'solicitarRespuestaV2',
  primary key ("ID_organizacion","ID_ejecucion"),
  unique ("ID_organizacion","ID_proyecto","ID_area","ID_chat","ID_mensajeOrigen"),
  foreign key ("ID_organizacion","ID_proyecto","ID_area","ID_chat","ID_mensajeOrigen")
    references public.mensajes ("ID_organizacion","ID_proyecto","ID_area","ID_chat","ID_mensaje"),
  foreign key ("ID_organizacion","ID_proyecto","ID_area","ID_chat","ID_usuarioSolicitante")
    references identidad."propietariosChat" ("ID_organizacion","ID_proyecto","ID_area","ID_chat","ID_usuarioPropietario")
);
alter table identidad."ejecucionesAsistente" enable row level security;
revoke all on identidad."ejecucionesAsistente" from public,anon,authenticated,service_role;
create trigger "auditarCambios" before insert or update on identidad."ejecucionesAsistente"
for each row execute function public."auditarFila"();

create function public."solicitarRespuestaV2"(org integer, proyecto text, area text, chat text, mensaje text)
returns uuid language plpgsql security definer set search_path='' as $$
declare resultado uuid;
begin
  perform identidad."bloquearChatPropio"(org,proyecto,area,chat);
  perform 1 from identidad."membresiasOrganizacion" m
    join identidad."permisosRol" pr using ("ID_organizacion","CD_rol")
    join identidad.permisos p using ("CD_permiso")
    where m."ID_organizacion"=org and m."ID_usuario"=auth.uid()
      and p."CD_permiso"='solicitarRespuestaAsistente'
      and m."BL_estado" and pr."BL_estado" and p."BL_estado" for share;
  if not found then raise exception 'Acceso denegado' using errcode='42501'; end if;

  perform 1 from public.mensajes m
    where m."ID_organizacion"=org and m."ID_proyecto"=proyecto and m."ID_area"=area
      and m."ID_chat"=chat and m."ID_mensaje"=mensaje and m."CD_rol"='usuario' and m."BL_estado" for share;
  if not found then raise exception 'Mensaje no disponible'; end if;

  insert into identidad."ejecucionesAsistente"
    ("ID_organizacion","ID_proyecto","ID_area","ID_chat","ID_usuarioSolicitante","ID_mensajeOrigen")
    values (org,proyecto,area,chat,auth.uid(),mensaje)
    on conflict ("ID_organizacion","ID_proyecto","ID_area","ID_chat","ID_mensajeOrigen") do nothing;
  select e."ID_ejecucion" into resultado from identidad."ejecucionesAsistente" e
    where e."ID_organizacion"=org and e."ID_proyecto"=proyecto and e."ID_area"=area
      and e."ID_chat"=chat and e."ID_mensajeOrigen"=mensaje
      and e."ID_usuarioSolicitante"=auth.uid() and e."BL_estado" for share;
  if not found then raise exception 'Ejecución no disponible'; end if;
  return resultado;
end $$;
revoke all on function public."solicitarRespuestaV2"(integer,text,text,text,text) from public,anon,authenticated,service_role;
grant execute on function public."solicitarRespuestaV2"(integer,text,text,text,text) to authenticated;
commit;
