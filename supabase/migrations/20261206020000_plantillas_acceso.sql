begin;
create table identidad."plantillaRoles" (
  "CD_rol" text primary key,
  "BL_estado" boolean not null default true,
  "DT_fechaCreacion" timestamptz not null default transaction_timestamp(),
  "DS_programaCreacion" text not null default 'identidadTasky',
  "DT_fechaModificacion" timestamptz not null default transaction_timestamp(),
  "DS_programaModificacion" text not null default 'identidadTasky'
);
alter table identidad."plantillaRoles" enable row level security;
create table identidad."plantillaPermisosRol" (
  "CD_rol" text references identidad."plantillaRoles",
  "CD_permiso" text references identidad.permisos,
  primary key ("CD_rol","CD_permiso"),
  "BL_estado" boolean not null default true,
  "DT_fechaCreacion" timestamptz not null default transaction_timestamp(),
  "DS_programaCreacion" text not null default 'identidadTasky',
  "DT_fechaModificacion" timestamptz not null default transaction_timestamp(),
  "DS_programaModificacion" text not null default 'identidadTasky'
);
alter table identidad."plantillaPermisosRol" enable row level security;
create table identidad."plantillaInvitaciones" (
  "CD_rol" text primary key references identidad."plantillaRoles",
  "CD_permiso" text not null references identidad.permisos,
  "NR_vigencia" interval not null check ("NR_vigencia">interval '0'),
  "BL_estado" boolean not null default true,
  "DT_fechaCreacion" timestamptz not null default transaction_timestamp(),
  "DS_programaCreacion" text not null default 'identidadTasky',
  "DT_fechaModificacion" timestamptz not null default transaction_timestamp(),
  "DS_programaModificacion" text not null default 'identidadTasky'
);
alter table identidad."plantillaInvitaciones" enable row level security;

do $$
declare tabla regclass;
begin
  for tabla in select c.oid::regclass from pg_class c where c.relkind='r'
    and (c.relnamespace='identidad'::regnamespace or c.oid='public.organizaciones'::regclass)
  loop
    execute format('create trigger "auditarIdentidad" before insert or update on %s for each row execute function public."auditarFila"()',tabla);
  end loop;
end $$;
insert into identidad."plantillaRoles" ("CD_rol") values ('propietario'),('miembro');
insert into identidad."plantillaPermisosRol" ("CD_rol","CD_permiso") values
 ('propietario','consultarOrganizacion'),('propietario','invitarMiembro');
insert into identidad."plantillaInvitaciones" ("CD_rol","CD_permiso","NR_vigencia")
 values ('miembro','invitarMiembro',interval '48 hours');
create or replace function identidad."crearOrganizacion"(nombre text) returns integer
language plpgsql security definer set search_path = '' as $$
declare
  usuario uuid := auth.uid();
  nueva integer;
begin
  if usuario is null or nullif(btrim(nombre), '') is null or length(nombre)>200 then
    raise exception 'Usuario o nombre ausente';
  end if;
  insert into identidad."perfilesUsuario" ("ID_usuario") values (usuario) on conflict do nothing;
  perform 1 from identidad."perfilesUsuario" where "ID_usuario" = usuario and "BL_estado" for share;
  if not found then raise exception 'Perfil inactivo'; end if;
  insert into public.organizaciones ("DS_nombre", "DS_programaCreacion", "DS_programaModificacion")
    values (btrim(nombre), 'crearOrganizacion', 'crearOrganizacion') returning "ID_organizacion" into nueva;
  insert into identidad."rolesOrganizacion" ("ID_organizacion","CD_rol")
    select nueva,"CD_rol" from identidad."plantillaRoles" where "BL_estado";
  insert into identidad."permisosRol" ("ID_organizacion","CD_rol","CD_permiso")
    select nueva,pr."CD_rol",pr."CD_permiso" from identidad."plantillaPermisosRol" pr
    join identidad."rolesOrganizacion" r using ("CD_rol") join identidad.permisos p using ("CD_permiso")
    where r."ID_organizacion"=nueva and r."BL_estado" and p."BL_estado" and pr."BL_estado";
  insert into identidad."membresiasOrganizacion" ("ID_organizacion","ID_usuario","CD_rol") values (nueva,usuario,'propietario');
  insert into identidad."titularesOrganizacion" ("ID_organizacion","ID_usuario") values (nueva,usuario);
  return nueva;
end;
$$;
create or replace function identidad."configurarInvitaciones"(org integer) returns void
language sql set search_path='' as $$
  insert into identidad."reglasInvitacion" ("ID_organizacion","CD_rol","CD_permiso","NR_vigencia")
  select org,i."CD_rol",i."CD_permiso",i."NR_vigencia" from identidad."plantillaInvitaciones" i
  join identidad."rolesOrganizacion" r using ("CD_rol") join identidad.permisos p using ("CD_permiso")
  where r."ID_organizacion"=org and r."BL_estado" and p."BL_estado" and i."BL_estado";
$$;

-- El archivo conserva el titular histórico. Al reactivar vuelven a exigirse los tres padres activos.
alter table public.organizaciones add unique ("ID_organizacion","BL_estado");
alter table identidad."titularesOrganizacion"
  drop constraint "titularesOrganizacion_BL_estado_check",
  alter column "BL_vigente" drop not null,
  add check ("BL_vigente" is not distinct from nullif("BL_estado",false)),
  add foreign key ("ID_organizacion","BL_estado") references public.organizaciones ("ID_organizacion","BL_estado") on update cascade;
create function identidad."vigenciaTitular"() returns trigger language plpgsql set search_path='' as $$
begin
  if tg_op='DELETE' then raise exception 'Se requiere baja lógica'; end if;
  if tg_op='UPDATE' and old."ID_organizacion"<>new."ID_organizacion" then raise exception 'Organización inmutable'; end if;
  new."BL_vigente":=nullif(new."BL_estado",false);
  return new;
end $$;
create trigger "vigenciaTitular" before insert or update or delete on identidad."titularesOrganizacion"
for each row execute function identidad."vigenciaTitular"();
create or replace function identidad."emitirInvitacion"(org integer, rol text, correo text)
returns table ("ID_invitacion" uuid, token text)
language plpgsql security definer set search_path = '' as $$
declare
  vigencia interval := identidad."vigenciaAutorizada"(org,rol,auth.uid());
  secreto text;
begin
  if vigencia is null or correo is null or length(correo)>254 or btrim(correo) !~ '^[^[:space:]@]+@[^[:space:]@]+[.][^[:space:]@]+$' then raise exception 'Invitación no disponible'; end if;
  secreto := replace(gen_random_uuid()::text || gen_random_uuid()::text,'-','');
  return query insert into identidad."invitacionesOrganizacion" as i
    ("ID_organizacion","CD_rol","ID_emisor","DS_correo","DS_huella","DT_vencimiento")
    values (org,rol,auth.uid(),lower(btrim(correo)),sha256(sha256(convert_to(secreto,'UTF8'))),clock_timestamp()+vigencia)
    returning i."ID_invitacion", secreto;
end $$;
create or replace function identidad."canjearInvitacion"(prueba text) returns integer
language plpgsql security definer set search_path = '' as $$
declare
  i identidad."invitacionesOrganizacion";
  usuario uuid := auth.uid();
begin
  if prueba is null or prueba !~ '^[a-f0-9]{64}$' then raise exception 'Invitación no disponible'; end if;
  select * into i from identidad."invitacionesOrganizacion"
    where "DS_huella"=sha256(decode(prueba,'hex')) and "BL_estado" for update;
  if not found or usuario is null or (i."ID_usuarioCanje" is not null and i."ID_usuarioCanje" <> usuario)
    then raise exception 'Invitación no disponible'; end if;
  perform 1 from auth.users where id=usuario and email_confirmed_at is not null and lower(email)=i."DS_correo" for share;
  if not found then raise exception 'Invitación no disponible'; end if;
  if i."ID_usuarioCanje" is null and identidad."vigenciaAutorizada"(i."ID_organizacion",i."CD_rol",i."ID_emisor") is null
    then raise exception 'Invitación no disponible'; end if;
  perform 1 from identidad."rolesOrganizacion" r join identidad."reglasInvitacion" g using ("ID_organizacion","CD_rol")
    join identidad.permisos p using ("CD_permiso")
    where r."ID_organizacion"=i."ID_organizacion" and r."CD_rol"=i."CD_rol"
      and r."BL_estado" and g."BL_estado" and p."BL_estado" for share;
  if not found then raise exception 'Invitación no disponible'; end if;
  insert into identidad."perfilesUsuario" ("ID_usuario") values (usuario) on conflict do nothing;
  if i."ID_usuarioCanje" is null then
    insert into identidad."membresiasOrganizacion" ("ID_organizacion","ID_usuario","CD_rol")
      values (i."ID_organizacion",usuario,i."CD_rol") on conflict do nothing;
  end if;
  perform 1 from identidad."membresiasOrganizacion" m
    join identidad."rolesOrganizacion" r using ("ID_organizacion","CD_rol")
    join identidad."perfilesUsuario" u using ("ID_usuario")
    join public.organizaciones o using ("ID_organizacion")
    where m."ID_organizacion"=i."ID_organizacion" and m."ID_usuario"=usuario and
      m."BL_estado" and r."BL_estado" and u."BL_estado" and o."BL_estado" for share;
  if not found then raise exception 'Invitación no disponible'; end if;
  if i."ID_usuarioCanje" is null then
    if i."DT_vencimiento" <= clock_timestamp() then raise exception 'Invitación no disponible'; end if;
    update identidad."invitacionesOrganizacion" set "ID_usuarioCanje"=usuario, "DT_fechaModificacion"=clock_timestamp(),
      "DS_programaModificacion"='canjearInvitacion' where "ID_invitacion"=i."ID_invitacion";
  end if;
  return i."ID_organizacion";
end $$;

-- La organización histórica 1 conserva su titularidad pendiente de migración.
create function identidad."exigirTitular"() returns trigger language plpgsql security definer set search_path='' as $$
begin
  if exists(select from public.organizaciones o where o."ID_organizacion"=new."ID_organizacion"
    and o."ID_organizacion"<>1 and o."BL_estado" and not exists(select from identidad."titularesOrganizacion" t
      where t."ID_organizacion"=o."ID_organizacion" and t."BL_estado")) then
    raise exception 'Se requiere titular activo';
  end if;
  return null;
end $$;
create constraint trigger "exigirTitular" after insert or update on public.organizaciones
deferrable initially deferred for each row execute function identidad."exigirTitular"();

revoke all on schema identidad from authenticated, anon, public;
revoke all on all tables in schema identidad from authenticated, anon, public, service_role;
revoke all on all functions in schema identidad from authenticated, anon, public, service_role;
create function public."misOrganizaciones"() returns table ("ID_organizacion" integer,"DS_nombre" text)
language sql stable security definer set search_path='' as $$
  select o."ID_organizacion",o."DS_nombre" from public.organizaciones o
  join identidad."membresiasOrganizacion" m using ("ID_organizacion")
  join identidad."rolesOrganizacion" r using ("ID_organizacion","CD_rol")
  join identidad."perfilesUsuario" u using ("ID_usuario")
  where m."ID_usuario"=auth.uid() and o."BL_estado" and m."BL_estado" and r."BL_estado" and u."BL_estado"
  order by o."DS_nombre",o."ID_organizacion";
$$;
create function public."crearOrganizacion"(nombre text) returns integer
language sql security definer set search_path='' as $$
  select * from identidad."crearOrganizacion"(nombre);
$$;
create function public."canjearInvitacion"(prueba text) returns integer
language sql security definer set search_path='' as $$
  select * from identidad."canjearInvitacion"(prueba);
$$;
create function public."emitirInvitacion"(org integer,rol text,correo text) returns table ("ID_invitacion" uuid,token text)
language sql security definer set search_path='' as $$
  select * from identidad."emitirInvitacion"(org,rol,correo);
$$;
create function public."revocarInvitacion"(id uuid) returns void
language sql security definer set search_path='' as $$
  select * from identidad."revocarInvitacion"(id);
$$;
revoke all on function public."misOrganizaciones"() from public, anon, authenticated, service_role;
grant execute on function public."misOrganizaciones"() to authenticated;
revoke all on function public."crearOrganizacion"(text) from public, anon, authenticated, service_role;
grant execute on function public."crearOrganizacion"(text) to authenticated;
revoke all on function public."canjearInvitacion"(text) from public, anon, authenticated, service_role;
grant execute on function public."canjearInvitacion"(text) to authenticated;
revoke all on function public."emitirInvitacion"(integer,text,text) from public, anon, authenticated, service_role;
grant execute on function public."emitirInvitacion"(integer,text,text) to authenticated;
revoke all on function public."revocarInvitacion"(uuid) from public, anon, authenticated, service_role;
grant execute on function public."revocarInvitacion"(uuid) to authenticated;
commit;
