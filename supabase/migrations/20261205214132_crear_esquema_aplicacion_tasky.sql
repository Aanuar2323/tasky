-- Phase 1 application data; the old draft and local files are left intact until cutover.
create function public."auditarFila"() returns trigger
language plpgsql security invoker set search_path = '' as $$
begin
  if tg_op = 'INSERT' then
    if nullif(btrim(new."DS_programaCreacion"), '') is null then
      raise exception 'Se requiere programa de creación';
    end if;
    new."DT_fechaCreacion" := statement_timestamp();
    new."DT_fechaModificacion" := new."DT_fechaCreacion";
    new."DS_programaModificacion" := new."DS_programaCreacion";
  else
    if nullif(btrim(new."DS_programaModificacion"), '') is null then
      raise exception 'Se requiere programa de modificación';
    end if;
    new."DT_fechaCreacion" := old."DT_fechaCreacion";
    new."DS_programaCreacion" := old."DS_programaCreacion";
    new."DT_fechaModificacion" := statement_timestamp();
  end if;
  return new;
end;
$$;
revoke all on function public."auditarFila"() from public, anon, authenticated;
grant execute on function public."auditarFila"() to service_role;

create table public.proyectos (
  "ID_organizacion" integer not null default 1,
  "ID_proyecto" text not null check ("ID_proyecto" ~ '^[A-Za-z0-9_-]{1,64}$'),
  "DS_nombre" text not null check (length("DS_nombre") between 1 and 120),
  "ID_areaActiva" text,
  "BL_estado" boolean not null default true,
  "DT_fechaCreacion" timestamptz not null default statement_timestamp(),
  "DS_programaCreacion" text not null,
  "DT_fechaModificacion" timestamptz not null default statement_timestamp(),
  "DS_programaModificacion" text not null,
  foreign key ("ID_organizacion") references public.organizaciones ("ID_organizacion"),
  primary key ("ID_organizacion", "ID_proyecto")
);
alter table public.proyectos enable row level security;
revoke all on table public.proyectos from public, anon, authenticated, service_role;
grant select, insert, update on table public.proyectos to service_role;
create trigger "auditarCambios" before insert or update on public.proyectos
for each row execute function public."auditarFila"();
create table public.areas (
  "ID_organizacion" integer not null default 1,
  "ID_proyecto" text not null check ("ID_proyecto" ~ '^[A-Za-z0-9_-]{1,64}$'),
  "ID_area" text not null check ("ID_area" ~ '^[A-Za-z0-9_-]{1,64}$'),
  "DS_nombre" text not null check (length("DS_nombre") between 1 and 120),
  "NU_orden" integer not null check ("NU_orden" >= 0),
  "BL_fijado" boolean not null default false,
  "ID_chatActivo" text,
  "BL_estado" boolean not null default true,
  "DT_fechaCreacion" timestamptz not null default statement_timestamp(),
  "DS_programaCreacion" text not null,
  "DT_fechaModificacion" timestamptz not null default statement_timestamp(),
  "DS_programaModificacion" text not null,
  foreign key ("ID_organizacion") references public.organizaciones ("ID_organizacion"),
  primary key ("ID_organizacion", "ID_proyecto", "ID_area"),
  foreign key ("ID_organizacion", "ID_proyecto") references public.proyectos ("ID_organizacion", "ID_proyecto")
);
alter table public.areas enable row level security;
revoke all on table public.areas from public, anon, authenticated, service_role;
grant select, insert, update on table public.areas to service_role;
create trigger "auditarCambios" before insert or update on public.areas
for each row execute function public."auditarFila"();
create table public.chats (
  "ID_organizacion" integer not null default 1,
  "ID_proyecto" text not null check ("ID_proyecto" ~ '^[A-Za-z0-9_-]{1,64}$'),
  "ID_area" text not null check ("ID_area" ~ '^[A-Za-z0-9_-]{1,64}$'),
  "ID_chat" text not null check ("ID_chat" ~ '^[A-Za-z0-9_-]{1,64}$'),
  "DS_nombre" text not null check (length("DS_nombre") between 1 and 120),
  "NU_orden" integer not null check ("NU_orden" >= 0),
  "BL_fijado" boolean not null default false,
  "BL_estado" boolean not null default true,
  "DT_fechaCreacion" timestamptz not null default statement_timestamp(),
  "DS_programaCreacion" text not null,
  "DT_fechaModificacion" timestamptz not null default statement_timestamp(),
  "DS_programaModificacion" text not null,
  foreign key ("ID_organizacion") references public.organizaciones ("ID_organizacion"),
  primary key ("ID_organizacion", "ID_proyecto", "ID_area", "ID_chat"),
  foreign key ("ID_organizacion", "ID_proyecto", "ID_area") references public.areas ("ID_organizacion", "ID_proyecto", "ID_area")
);
alter table public.chats enable row level security;
revoke all on table public.chats from public, anon, authenticated, service_role;
grant select, insert, update on table public.chats to service_role;
create trigger "auditarCambios" before insert or update on public.chats
for each row execute function public."auditarFila"();
alter table public.proyectos add foreign key ("ID_organizacion", "ID_proyecto", "ID_areaActiva") references public.areas ("ID_organizacion", "ID_proyecto", "ID_area");
alter table public.areas add foreign key ("ID_organizacion", "ID_proyecto", "ID_area", "ID_chatActivo") references public.chats ("ID_organizacion", "ID_proyecto", "ID_area", "ID_chat");
create table public.mensajes (
  "ID_organizacion" integer not null default 1,
  "ID_proyecto" text not null check ("ID_proyecto" ~ '^[A-Za-z0-9_-]{1,64}$'),
  "ID_area" text not null check ("ID_area" ~ '^[A-Za-z0-9_-]{1,64}$'),
  "ID_chat" text not null check ("ID_chat" ~ '^[A-Za-z0-9_-]{1,64}$'),
  "ID_mensaje" text not null check (length("ID_mensaje") between 1 and 256),
  "NU_orden" bigint not null check ("NU_orden" >= 0),
  "CD_rol" text not null check ("CD_rol" in ('usuario','asistente','sistema')),
  "DT_fechaOriginal" timestamptz,
  "DS_contenido" text not null,
  "JS_datos" jsonb not null default '{}'::jsonb check (jsonb_typeof("JS_datos") = 'object'),
  "BL_estado" boolean not null default true,
  "DT_fechaCreacion" timestamptz not null default statement_timestamp(),
  "DS_programaCreacion" text not null,
  "DT_fechaModificacion" timestamptz not null default statement_timestamp(),
  "DS_programaModificacion" text not null,
  foreign key ("ID_organizacion") references public.organizaciones ("ID_organizacion"),
  primary key ("ID_organizacion", "ID_proyecto", "ID_area", "ID_chat", "ID_mensaje"),
  unique ("ID_organizacion", "ID_proyecto", "ID_area", "ID_chat", "NU_orden"),
  foreign key ("ID_organizacion", "ID_proyecto", "ID_area", "ID_chat") references public.chats ("ID_organizacion", "ID_proyecto", "ID_area", "ID_chat")
);
alter table public.mensajes enable row level security;
revoke all on table public.mensajes from public, anon, authenticated, service_role;
grant select, insert, update on table public.mensajes to service_role;
create trigger "auditarCambios" before insert or update on public.mensajes
for each row execute function public."auditarFila"();
create table public."resumenChat" (
  "ID_organizacion" integer not null default 1,
  "ID_proyecto" text not null check ("ID_proyecto" ~ '^[A-Za-z0-9_-]{1,64}$'),
  "ID_area" text not null check ("ID_area" ~ '^[A-Za-z0-9_-]{1,64}$'),
  "ID_chat" text not null check ("ID_chat" ~ '^[A-Za-z0-9_-]{1,64}$'),
  "DS_contenido" text not null,
  "NU_limite" bigint,
  "DT_fechaOriginal" timestamptz,
  "BL_estado" boolean not null default true,
  "DT_fechaCreacion" timestamptz not null default statement_timestamp(),
  "DS_programaCreacion" text not null,
  "DT_fechaModificacion" timestamptz not null default statement_timestamp(),
  "DS_programaModificacion" text not null,
  foreign key ("ID_organizacion") references public.organizaciones ("ID_organizacion"),
  primary key ("ID_organizacion", "ID_proyecto", "ID_area", "ID_chat"),
  foreign key ("ID_organizacion", "ID_proyecto", "ID_area", "ID_chat") references public.chats ("ID_organizacion", "ID_proyecto", "ID_area", "ID_chat")
);
alter table public."resumenChat" enable row level security;
revoke all on table public."resumenChat" from public, anon, authenticated, service_role;
grant select, insert, update on table public."resumenChat" to service_role;
create trigger "auditarCambios" before insert or update on public."resumenChat"
for each row execute function public."auditarFila"();
create table public.archivos (
  "ID_organizacion" integer not null default 1,
  "ID_proyecto" text not null check ("ID_proyecto" ~ '^[A-Za-z0-9_-]{1,64}$'),
  "ID_archivo" text not null check ("ID_archivo" ~ '^[A-Za-z0-9_-]{1,64}$'),
  "ID_area" text,
  "DS_rutaOriginal" text not null,
  "DS_rutaObjeto" text not null,
  "DS_hash" text not null check ("DS_hash" ~ '^[a-f0-9]{64}$'),
  "NU_bytes" bigint not null check ("NU_bytes" >= 0),
  "DS_tipoMime" text,
  "BL_estado" boolean not null default true,
  "DT_fechaCreacion" timestamptz not null default statement_timestamp(),
  "DS_programaCreacion" text not null,
  "DT_fechaModificacion" timestamptz not null default statement_timestamp(),
  "DS_programaModificacion" text not null,
  foreign key ("ID_organizacion") references public.organizaciones ("ID_organizacion"),
  primary key ("ID_organizacion", "ID_proyecto", "ID_archivo"),
  unique ("ID_organizacion", "ID_proyecto", "DS_rutaOriginal"),
  foreign key ("ID_organizacion", "ID_proyecto") references public.proyectos ("ID_organizacion", "ID_proyecto"),
  foreign key ("ID_organizacion", "ID_proyecto", "ID_area") references public.areas ("ID_organizacion", "ID_proyecto", "ID_area")
);
alter table public.archivos enable row level security;
revoke all on table public.archivos from public, anon, authenticated, service_role;
grant select, insert, update on table public.archivos to service_role;
create trigger "auditarCambios" before insert or update on public.archivos
for each row execute function public."auditarFila"();
create table public."archivosMensaje" (
  "ID_organizacion" integer not null default 1,
  "ID_proyecto" text not null check ("ID_proyecto" ~ '^[A-Za-z0-9_-]{1,64}$'),
  "ID_area" text not null check ("ID_area" ~ '^[A-Za-z0-9_-]{1,64}$'),
  "ID_chat" text not null check ("ID_chat" ~ '^[A-Za-z0-9_-]{1,64}$'),
  "ID_mensaje" text not null,
  "ID_archivo" text not null check ("ID_archivo" ~ '^[A-Za-z0-9_-]{1,64}$'),
  "CD_vinculo" text not null check ("CD_vinculo" in ('adjunto','generado')),
  "BL_estado" boolean not null default true,
  "DT_fechaCreacion" timestamptz not null default statement_timestamp(),
  "DS_programaCreacion" text not null,
  "DT_fechaModificacion" timestamptz not null default statement_timestamp(),
  "DS_programaModificacion" text not null,
  foreign key ("ID_organizacion") references public.organizaciones ("ID_organizacion"),
  primary key ("ID_organizacion", "ID_proyecto", "ID_area", "ID_chat", "ID_mensaje", "ID_archivo", "CD_vinculo"),
  foreign key ("ID_organizacion", "ID_proyecto", "ID_area", "ID_chat", "ID_mensaje") references public.mensajes ("ID_organizacion", "ID_proyecto", "ID_area", "ID_chat", "ID_mensaje"),
  foreign key ("ID_organizacion", "ID_proyecto", "ID_archivo") references public.archivos ("ID_organizacion", "ID_proyecto", "ID_archivo")
);
alter table public."archivosMensaje" enable row level security;
revoke all on table public."archivosMensaje" from public, anon, authenticated, service_role;
grant select, insert, update on table public."archivosMensaje" to service_role;
create trigger "auditarCambios" before insert or update on public."archivosMensaje"
for each row execute function public."auditarFila"();
create index "archivosPorArea" on public.archivos ("ID_organizacion", "ID_proyecto", "ID_area") where "ID_area" is not null;
create index "vinculosPorArchivo" on public."archivosMensaje" ("ID_organizacion", "ID_proyecto", "ID_archivo");
-- Catalog reads and writes are serialized per project; deletion from the catalog is reversible.
create function public."guardarCatalogoProyecto"(
  p_proyecto text, p_nombre text, p_catalogo jsonb, p_programa text
) returns void language plpgsql security invoker set search_path = '' as $$
declare
  v_area jsonb;
  v_chat jsonb;
  v_pos_area bigint;
  v_pos_chat bigint;
  v_area_activa text;
  v_chat_activo text;
begin
  if nullif(btrim(p_programa), '') is null
     or jsonb_typeof(p_catalogo->'areas') is distinct from 'array' then
    raise exception 'Catálogo inválido';
  end if;
  if p_nombre is not null then
    insert into public.proyectos ("ID_proyecto","DS_nombre","DS_programaCreacion","DS_programaModificacion")
    values (p_proyecto,p_nombre,p_programa,p_programa);
  end if;
  perform 1 from public.proyectos
    where "ID_organizacion" = 1 and "ID_proyecto" = p_proyecto and "BL_estado"
    for update;
  if not found then raise exception 'El proyecto no existe'; end if;
  if exists (
    select 1 from jsonb_array_elements(p_catalogo->'areas') as a
    group by a.value->>'id' having count(*) > 1
  ) then raise exception 'Áreas repetidas'; end if;

  update public.areas x set "BL_estado" = false, "DS_programaModificacion" = p_programa
  where x."ID_organizacion" = 1 and x."ID_proyecto" = p_proyecto and x."BL_estado"
    and not exists (select 1 from jsonb_array_elements(p_catalogo->'areas') a where a.value->>'id' = x."ID_area");

  for v_area, v_pos_area in select value, ordinality from jsonb_array_elements(p_catalogo->'areas') with ordinality loop
    if jsonb_typeof(v_area->'chats') is distinct from 'array' or exists (
      select 1 from jsonb_array_elements(v_area->'chats') c group by c.value->>'id' having count(*) > 1
    ) then raise exception 'Chats inválidos o repetidos'; end if;
    insert into public.areas ("ID_proyecto","ID_area","DS_nombre","NU_orden","BL_fijado","DS_programaCreacion","DS_programaModificacion")
    values (p_proyecto,v_area->>'id',v_area->>'name',v_pos_area-1,coalesce((v_area->>'pinned')::boolean,false),p_programa,p_programa)
    on conflict ("ID_organizacion","ID_proyecto","ID_area") do update
    set "DS_nombre" = excluded."DS_nombre", "NU_orden" = excluded."NU_orden",
        "BL_fijado" = excluded."BL_fijado", "BL_estado" = true, "DS_programaModificacion" = p_programa;
    update public.chats x set "BL_estado" = false, "DS_programaModificacion" = p_programa
    where x."ID_organizacion" = 1 and x."ID_proyecto" = p_proyecto and x."ID_area" = v_area->>'id' and x."BL_estado"
      and not exists (select 1 from jsonb_array_elements(v_area->'chats') c where c.value->>'id' = x."ID_chat");

    for v_chat, v_pos_chat in select value, ordinality from jsonb_array_elements(v_area->'chats') with ordinality loop
      insert into public.chats ("ID_proyecto","ID_area","ID_chat","DS_nombre","NU_orden","BL_fijado","DS_programaCreacion","DS_programaModificacion")
      values (p_proyecto,v_area->>'id',v_chat->>'id',v_chat->>'name',v_pos_chat-1,coalesce((v_chat->>'pinned')::boolean,false),p_programa,p_programa)
      on conflict ("ID_organizacion","ID_proyecto","ID_area","ID_chat") do update
      set "DS_nombre" = excluded."DS_nombre", "NU_orden" = excluded."NU_orden",
          "BL_fijado" = excluded."BL_fijado", "BL_estado" = true, "DS_programaModificacion" = p_programa;
    end loop;

    select c."ID_chat" into v_chat_activo from public.chats c
     where c."ID_organizacion" = 1 and c."ID_proyecto" = p_proyecto and c."ID_area" = v_area->>'id' and c."BL_estado"
     order by (c."ID_chat" = (v_area->>'activeChatId')) desc nulls last, c."NU_orden" limit 1;
    update public.areas set "ID_chatActivo" = v_chat_activo, "DS_programaModificacion" = p_programa
     where "ID_organizacion" = 1 and "ID_proyecto" = p_proyecto and "ID_area" = v_area->>'id'
       and "ID_chatActivo" is distinct from v_chat_activo;
  end loop;

  select a."ID_area" into v_area_activa from public.areas a
   where a."ID_organizacion" = 1 and a."ID_proyecto" = p_proyecto and a."BL_estado"
   order by (a."ID_area" = (p_catalogo->>'activeAreaId')) desc nulls last, a."NU_orden" limit 1;
  update public.proyectos set "ID_areaActiva" = v_area_activa, "DS_programaModificacion" = p_programa
   where "ID_organizacion" = 1 and "ID_proyecto" = p_proyecto and "ID_areaActiva" is distinct from v_area_activa;
end;
$$;
create function public."leerCatalogoProyecto"(p_proyecto text) returns jsonb
language sql stable security invoker set search_path = '' as $$
  select jsonb_build_object(
    'projectName', p."DS_nombre",
    'activeAreaId', coalesce(p."ID_areaActiva",'a1'),
    'areas', coalesce((
      select jsonb_agg(jsonb_build_object(
        'id', a."ID_area", 'name', a."DS_nombre", 'pinned', a."BL_fijado",
        'activeChatId', coalesce(a."ID_chatActivo",'c1'),
        'chats', coalesce((
          select jsonb_agg(jsonb_build_object(
            'id', c."ID_chat", 'name', c."DS_nombre", 'pinned', c."BL_fijado"
          ) order by c."NU_orden", c."ID_chat")
          from public.chats c
          where c."ID_organizacion" = a."ID_organizacion" and c."ID_proyecto" = a."ID_proyecto"
            and c."ID_area" = a."ID_area" and c."BL_estado"
        ), '[]'::jsonb)
      ) order by a."NU_orden", a."ID_area")
      from public.areas a
      where a."ID_organizacion" = p."ID_organizacion" and a."ID_proyecto" = p."ID_proyecto" and a."BL_estado"
    ), '[]'::jsonb)
  )
  from public.proyectos p
  where p."ID_organizacion" = 1 and p."ID_proyecto" = p_proyecto and p."BL_estado";
$$;

revoke all on function public."guardarCatalogoProyecto"(text,text,jsonb,text), public."leerCatalogoProyecto"(text)
from public, anon, authenticated, service_role;
grant execute on function public."guardarCatalogoProyecto"(text,text,jsonb,text), public."leerCatalogoProyecto"(text)
to service_role;
