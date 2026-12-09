begin;
create table identidad."propietariosChat" (
 "ID_organizacion" integer not null references public.organizaciones,
 "ID_proyecto" text not null,
 "ID_area" text not null,
 "ID_chat" text not null,
 "ID_usuarioPropietario" uuid not null,
 "BL_estado" boolean not null default true,
 "DT_fechaCreacion" timestamptz not null default statement_timestamp(),
 "DS_programaCreacion" text not null default 'chatPrivado',
 "DT_fechaModificacion" timestamptz not null default statement_timestamp(),
 "DS_programaModificacion" text not null default 'chatPrivado',
 primary key ("ID_organizacion","ID_proyecto","ID_area","ID_chat"),
 unique ("ID_organizacion","ID_proyecto","ID_area","ID_chat","ID_usuarioPropietario"),
 foreign key ("ID_organizacion","ID_proyecto","ID_area","ID_chat") references public.chats,
 foreign key ("ID_organizacion","ID_usuarioPropietario") references identidad."membresiasOrganizacion"
);
create index "chatsPorPropietario" on identidad."propietariosChat" ("ID_organizacion","ID_usuarioPropietario","ID_proyecto","ID_area","BL_estado","ID_chat");
alter table identidad."propietariosChat" enable row level security;
revoke all on identidad."propietariosChat" from public,anon,authenticated,service_role;
create trigger "auditarCambios" before insert or update on identidad."propietariosChat" for each row execute function public."auditarFila"();
insert into identidad.permisos ("CD_permiso") values ('usarChatPrivado') on conflict do nothing;
insert into identidad."plantillaPermisosRol" ("CD_rol","CD_permiso") values ('propietario','usarChatPrivado'),('miembro','usarChatPrivado') on conflict do nothing;
insert into identidad."permisosRol" ("ID_organizacion","CD_rol","CD_permiso")
select r."ID_organizacion",r."CD_rol",p."CD_permiso" from identidad."rolesOrganizacion" r
join identidad."plantillaPermisosRol" p using ("CD_rol") where p."CD_permiso"='usarChatPrivado' on conflict do nothing;

create function identidad."bloquearAccesoChat"(org integer, proyecto text, area text) returns void
language plpgsql security definer set search_path='' as $$
begin
 perform 1 from identidad."membresiasOrganizacion" m
 join identidad."perfilesUsuario" u using ("ID_usuario")
 join public.organizaciones o using ("ID_organizacion")
 join identidad."rolesOrganizacion" r using ("ID_organizacion","CD_rol")
 join identidad."permisosRol" pr using ("ID_organizacion","CD_rol")
 join identidad.permisos p using ("CD_permiso")
 join public.proyectos pj using ("ID_organizacion")
 join public.areas a using ("ID_organizacion","ID_proyecto")
 where m."ID_organizacion"=org and m."ID_usuario"=auth.uid() and p."CD_permiso"='usarChatPrivado'
 and pj."ID_proyecto"=proyecto and a."ID_area"=area and m."BL_estado" and u."BL_estado" and o."BL_estado"
 and r."BL_estado" and pr."BL_estado" and p."BL_estado" and pj."BL_estado" and a."BL_estado" for share;
 if not found then raise exception 'Acceso denegado' using errcode='42501'; end if;
end $$;
revoke all on function identidad."bloquearAccesoChat"(integer,text,text) from public,anon,authenticated,service_role;

create function public."crearChatV2"(org integer, proyecto text, area text, nombre text) returns text
language plpgsql security definer set search_path='' as $$
declare nuevo text := gen_random_uuid()::text;
begin
 perform identidad."bloquearAccesoChat"(org,proyecto,area);
 insert into public.chats ("ID_organizacion","ID_proyecto","ID_area","ID_chat","DS_nombre","NU_orden","DS_programaCreacion","DS_programaModificacion")
 values (org,proyecto,area,nuevo,nombre,0,'crearChatV2','crearChatV2');
 insert into identidad."propietariosChat" ("ID_organizacion","ID_proyecto","ID_area","ID_chat","ID_usuarioPropietario") values (org,proyecto,area,nuevo,auth.uid());
 return nuevo;
end $$;

create function public."listarChatsV2"(org integer, proyecto text, area text, despues text default '', limite integer default 50)
returns table ("ID_chat" text,"DS_nombre" text)
language plpgsql security definer set search_path='' as $$
begin
 if limite is null or limite not between 1 and 100 or despues is null then raise exception 'Paginación inválida'; end if;
 perform identidad."bloquearAccesoChat"(org,proyecto,area);
 return query select c."ID_chat",c."DS_nombre" from public.chats c join identidad."propietariosChat" t using ("ID_organizacion","ID_proyecto","ID_area","ID_chat")
 where c."ID_organizacion"=org and c."ID_proyecto"=proyecto and c."ID_area"=area
 and t."ID_usuarioPropietario"=auth.uid() and t."BL_estado" and c."BL_estado" and c."ID_chat">despues
 order by c."ID_chat" limit limite;
end $$;

create function identidad."bloquearChatPropio"(org integer, proyecto text, area text, chat text) returns void
language plpgsql security definer set search_path='' as $$
begin
 perform identidad."bloquearAccesoChat"(org,proyecto,area);
 perform 1 from public.chats c join identidad."propietariosChat" t using ("ID_organizacion","ID_proyecto","ID_area","ID_chat") where c."ID_organizacion"=org and c."ID_proyecto"=proyecto and c."ID_area"=area
 and c."ID_chat"=chat and t."ID_usuarioPropietario"=auth.uid() and t."BL_estado" and c."BL_estado" for share;
 if not found then raise exception 'Chat no disponible'; end if;
end $$;
revoke all on function identidad."bloquearChatPropio"(integer,text,text,text) from public,anon,authenticated,service_role;

create function public."leerChatV2"(org integer, proyecto text, area text, chat text) returns table ("ID_chat" text,"DS_nombre" text)
language plpgsql security definer set search_path='' as $$
begin
 perform identidad."bloquearChatPropio"(org,proyecto,area,chat);
 return query select c."ID_chat",c."DS_nombre" from public.chats c where c."ID_organizacion"=org and c."ID_proyecto"=proyecto and c."ID_area"=area and c."ID_chat"=chat and c."BL_estado";
end $$;

create function public."archivarChatV2"(org integer, proyecto text, area text, chat text) returns void
language plpgsql security definer set search_path='' as $$
begin
 perform identidad."bloquearChatPropio"(org,proyecto,area,chat);
 update public.chats c set "BL_estado"=false,"DS_programaModificacion"='archivarChatV2'
 where c."ID_organizacion"=org and c."ID_proyecto"=proyecto and c."ID_area"=area
 and c."ID_chat"=chat and c."BL_estado";
 if not found then raise exception 'Chat no disponible'; end if;
end $$;

create function public."mensajesChatV2"(org integer, proyecto text, area text, chat text, despues bigint default -1, limite integer default 50)
returns table ("ID_mensaje" text,"NU_orden" bigint,"CD_rol" text,"DS_contenido" text)
language plpgsql security definer set search_path='' as $$
begin
 if limite is null or limite not between 1 and 100 or despues is null or despues < -1 then raise exception 'Paginación inválida'; end if;
 perform identidad."bloquearChatPropio"(org,proyecto,area,chat);
 return query select m."ID_mensaje",m."NU_orden",m."CD_rol",m."DS_contenido" from public.mensajes m
 where m."ID_organizacion"=org and m."ID_proyecto"=proyecto and m."ID_area"=area and m."ID_chat"=chat and m."BL_estado" and m."NU_orden">despues
 order by m."NU_orden" limit limite;
end $$;

create function public."resumenChatV2"(org integer, proyecto text, area text, chat text) returns table ("DS_contenido" text,"NU_limite" bigint)
language plpgsql security definer set search_path='' as $$
begin
 perform identidad."bloquearChatPropio"(org,proyecto,area,chat);
 return query select r."DS_contenido",r."NU_limite" from public."resumenChat" r
 where r."ID_organizacion"=org and r."ID_proyecto"=proyecto and r."ID_area"=area and r."ID_chat"=chat and r."BL_estado";
end $$;
revoke all on function public."crearChatV2"(integer,text,text,text) from public,anon,authenticated,service_role;
grant execute on function public."crearChatV2"(integer,text,text,text) to authenticated;
revoke all on function public."listarChatsV2"(integer,text,text,text,integer) from public,anon,authenticated,service_role;
grant execute on function public."listarChatsV2"(integer,text,text,text,integer) to authenticated;
revoke all on function public."leerChatV2"(integer,text,text,text) from public,anon,authenticated,service_role;
grant execute on function public."leerChatV2"(integer,text,text,text) to authenticated;
revoke all on function public."archivarChatV2"(integer,text,text,text) from public,anon,authenticated,service_role;
grant execute on function public."archivarChatV2"(integer,text,text,text) to authenticated;
revoke all on function public."mensajesChatV2"(integer,text,text,text,bigint,integer) from public,anon,authenticated,service_role;
grant execute on function public."mensajesChatV2"(integer,text,text,text,bigint,integer) to authenticated;
revoke all on function public."resumenChatV2"(integer,text,text,text) from public,anon,authenticated,service_role;
grant execute on function public."resumenChatV2"(integer,text,text,text) to authenticated;
commit;
