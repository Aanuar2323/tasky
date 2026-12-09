begin;

create table identidad."reglasInvitacion" (
  "ID_organizacion" integer not null,
  "CD_rol" text not null check ("CD_rol" <> 'propietario'),
  "CD_permiso" text not null references identidad.permisos,
  "NR_vigencia" interval not null check ("NR_vigencia" > interval '0'),
  primary key ("ID_organizacion","CD_rol"),
  foreign key ("ID_organizacion","CD_rol") references identidad."rolesOrganizacion",
  "BL_estado" boolean not null default true,
  "DT_fechaCreacion" timestamptz not null default transaction_timestamp(),
  "DS_programaCreacion" text not null default 'invitaciones',
  "DT_fechaModificacion" timestamptz not null default transaction_timestamp(),
  "DS_programaModificacion" text not null default 'invitaciones'
);

create table identidad."invitacionesOrganizacion" (
  "ID_organizacion" integer not null,
  "ID_invitacion" uuid primary key default gen_random_uuid(),
  "CD_rol" text not null,
  "ID_emisor" uuid not null,
  "DS_correo" text not null,
  "DS_huella" bytea not null unique,
  "DT_vencimiento" timestamptz not null,
  "ID_usuarioCanje" uuid references identidad."perfilesUsuario",
  foreign key ("ID_organizacion","CD_rol") references identidad."reglasInvitacion",
  foreign key ("ID_organizacion","ID_emisor") references identidad."membresiasOrganizacion",
  "BL_estado" boolean not null default true,
  "DT_fechaCreacion" timestamptz not null default transaction_timestamp(),
  "DS_programaCreacion" text not null default 'invitaciones',
  "DT_fechaModificacion" timestamptz not null default transaction_timestamp(),
  "DS_programaModificacion" text not null default 'invitaciones'
);
alter table identidad."reglasInvitacion" enable row level security;
alter table identidad."invitacionesOrganizacion" enable row level security;
revoke all on identidad."reglasInvitacion", identidad."invitacionesOrganizacion" from public, anon, authenticated, service_role;

insert into identidad.permisos ("CD_permiso") values ('invitarMiembro');
create function identidad."configurarInvitaciones"(org integer) returns void
language plpgsql set search_path = '' as $$
begin
  insert into identidad."reglasInvitacion" ("ID_organizacion","CD_rol","CD_permiso","NR_vigencia")
    values (org,'miembro','invitarMiembro',interval '48 hours');
  insert into identidad."permisosRol" ("ID_organizacion","CD_rol","CD_permiso")
    values (org,'propietario','invitarMiembro');
end $$;
select identidad."configurarInvitaciones"("ID_organizacion") from identidad."titularesOrganizacion";
create function identidad."iniciarInvitaciones"() returns trigger
language plpgsql set search_path = '' as $$
begin
  perform identidad."configurarInvitaciones"(new."ID_organizacion");
  return new;
end $$;
create trigger "iniciarInvitaciones" after insert on identidad."titularesOrganizacion"
for each row execute function identidad."iniciarInvitaciones"();

-- Bloquear la autorización completa hasta que termine la operación.
create function identidad."vigenciaAutorizada"(org integer, rol text, actor uuid) returns interval
language sql volatile set search_path = '' as $$
  select regla."NR_vigencia"
  from identidad."reglasInvitacion" regla
  join identidad."rolesOrganizacion" destino using ("ID_organizacion","CD_rol")
  join public.organizaciones o using ("ID_organizacion")
  join identidad.permisos p using ("CD_permiso")
  join identidad."permisosRol" pr on pr."ID_organizacion"=org and pr."CD_permiso"=p."CD_permiso"
  join identidad."rolesOrganizacion" origen on (origen."ID_organizacion",origen."CD_rol")=(org,pr."CD_rol")
  join identidad."membresiasOrganizacion" m on (m."ID_organizacion",m."CD_rol",m."ID_usuario")=(org,origen."CD_rol",actor)
  join identidad."perfilesUsuario" u on u."ID_usuario"=actor
  where regla."ID_organizacion"=org and regla."CD_rol"=rol and regla."BL_estado" and destino."BL_estado"
    and o."BL_estado" and p."BL_estado" and pr."BL_estado" and origen."BL_estado" and m."BL_estado" and u."BL_estado"
  for share;
$$;

create function identidad."emitirInvitacion"(org integer, rol text, correo text)
returns table ("ID_invitacion" uuid, token text)
language plpgsql security definer set search_path = '' as $$
declare
  vigencia interval := identidad."vigenciaAutorizada"(org,rol,auth.uid());
  secreto text;
begin
  if vigencia is null or nullif(btrim(correo),'') is null then raise exception 'Invitación no disponible'; end if;
  secreto := replace(gen_random_uuid()::text || gen_random_uuid()::text,'-','');
  return query insert into identidad."invitacionesOrganizacion" as i
    ("ID_organizacion","CD_rol","ID_emisor","DS_correo","DS_huella","DT_vencimiento")
    values (org,rol,auth.uid(),lower(btrim(correo)),sha256(sha256(convert_to(secreto,'UTF8'))),clock_timestamp()+vigencia)
    returning i."ID_invitacion", secreto;
end $$;

create function identidad."revocarInvitacion"(id uuid) returns void
language plpgsql security definer set search_path = '' as $$
declare i identidad."invitacionesOrganizacion";
begin
  select * into i from identidad."invitacionesOrganizacion" where "ID_invitacion"=id and "BL_estado" for update;
  if not found or i."ID_usuarioCanje" is not null or identidad."vigenciaAutorizada"(i."ID_organizacion",i."CD_rol",auth.uid()) is null
    then raise exception 'Invitación no disponible'; end if;
  update identidad."invitacionesOrganizacion" set "BL_estado"=false, "DT_fechaModificacion"=clock_timestamp(),
    "DS_programaModificacion"='revocarInvitacion' where "ID_invitacion"=id;
end $$;

create function identidad."canjearInvitacion"(prueba text) returns integer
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

revoke all on function identidad."configurarInvitaciones"(integer), identidad."iniciarInvitaciones"(),
  identidad."vigenciaAutorizada"(integer,text,uuid), identidad."emitirInvitacion"(integer,text,text),
  identidad."revocarInvitacion"(uuid), identidad."canjearInvitacion"(text) from public, anon, authenticated, service_role;
grant execute on function identidad."emitirInvitacion"(integer,text,text), identidad."revocarInvitacion"(uuid),
  identidad."canjearInvitacion"(text) to authenticated;
commit;
