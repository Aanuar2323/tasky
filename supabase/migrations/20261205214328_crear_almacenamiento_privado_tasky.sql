-- Storage owns bytes; Tasky's relational metadata is the authoritative manifest.
insert into storage.buckets (id, name, public)
values ('tasky-private-workspace', 'tasky-private-workspace', false)
on conflict (id) do nothing;
do $$
begin
  if not exists (
    select 1 from storage.buckets
    where id = 'tasky-private-workspace' and name = 'tasky-private-workspace' and public is false
  ) then raise exception 'El depósito de Tasky debe ser privado'; end if;
end;
$$;

create function public.tasky_chat_archivos_listar()
returns jsonb language sql stable security invoker set search_path = '' as $$
  select coalesce(jsonb_agg(jsonb_build_object(
    'projectId', p."ID_proyecto",
    'manifest', coalesce((
      select jsonb_object_agg(f."DS_rutaOriginal", f."DS_hash")
      from public.archivos f
      where f."ID_organizacion" = p."ID_organizacion"
        and f."ID_proyecto" = p."ID_proyecto" and f."BL_estado"
    ), '{}'::jsonb)
  ) order by p."ID_proyecto"), '[]'::jsonb)
  from public.proyectos p
  where p."ID_organizacion" = 1 and p."BL_estado";
$$;

create function public.tasky_chat_archivos_guardar(
  p_proyecto text, p_esperado jsonb, p_indice jsonb, p_bytes jsonb
)
returns text language plpgsql security invoker set search_path = '' as $$
declare
  v_actual jsonb;
  v_programa text := 'archivosTasky';
begin
  if jsonb_typeof(p_indice) is distinct from 'object'
     or jsonb_typeof(p_bytes) is distinct from 'object'
     or (p_esperado is not null and jsonb_typeof(p_esperado) <> 'object')
     or exists (
       select 1 from jsonb_each(p_indice) x
       where jsonb_typeof(x.value) <> 'string'
         or (x.value #>> '{}') !~ '^[a-f0-9]{64}$'
         or x.key = any (array['info/areas.json','info/name.txt'])
         or x.key !~ '^(info/|ai/|files/|tasks/|history/|rules[.]md$)'
         or x.key ~ '(^|/)[.]{1,2}(/|$)|//|/$'
         or strpos(x.key, chr(92)) > 0
         or jsonb_typeof(p_bytes->x.key) is distinct from 'number'
         or (p_bytes->>x.key) !~ '^[0-9]{1,19}$'
         or case when (p_bytes->>x.key) ~ '^[0-9]{1,19}$'
                 then (p_bytes->>x.key)::numeric > 9223372036854775807::numeric
                 else false end
     ) or exists (
       select 1 from jsonb_object_keys(p_bytes) k where not (p_indice ? k)
     ) then raise exception 'Índice de archivos inválido'; end if;

  perform 1 from public.proyectos
    where "ID_organizacion" = 1 and "ID_proyecto" = p_proyecto and "BL_estado"
    for update;
  if not found then raise exception 'El proyecto no existe'; end if;

  select coalesce(jsonb_object_agg(f."DS_rutaOriginal", f."DS_hash"), '{}'::jsonb) into v_actual
  from public.archivos f
  where f."ID_organizacion" = 1 and f."ID_proyecto" = p_proyecto and f."BL_estado";

  if v_actual = p_indice then return 'unchanged'; end if;
  if v_actual is distinct from coalesce(p_esperado, '{}'::jsonb) then return 'conflict'; end if;

  update public.archivos f
  set "BL_estado" = false, "DS_programaModificacion" = v_programa
  where f."ID_organizacion" = 1 and f."ID_proyecto" = p_proyecto and f."BL_estado"
    and not (p_indice ? f."DS_rutaOriginal");

  insert into public.archivos as f (
    "ID_organizacion", "ID_proyecto", "ID_archivo", "DS_rutaOriginal", "DS_rutaObjeto", "DS_hash",
    "NU_bytes", "DS_programaCreacion", "DS_programaModificacion"
  )
  select 1, p_proyecto, encode(sha256(convert_to(x.key, 'UTF8')), 'hex'),
         x.key, p_proyecto || '/' || x.value, x.value, (p_bytes->>x.key)::bigint, v_programa, v_programa
  from jsonb_each_text(p_indice) x
  on conflict ("ID_organizacion", "ID_proyecto", "DS_rutaOriginal") do update
  set "BL_estado" = true, "DS_rutaObjeto" = excluded."DS_rutaObjeto", "DS_hash" = excluded."DS_hash",
    "NU_bytes" = excluded."NU_bytes", "DS_programaModificacion" = v_programa
  where not f."BL_estado" or
    (f."DS_rutaObjeto", f."DS_hash", f."NU_bytes") is distinct from
    (excluded."DS_rutaObjeto", excluded."DS_hash", excluded."NU_bytes");
  return 'saved';
end;
$$;

revoke all on function public.tasky_chat_archivos_listar(),
  public.tasky_chat_archivos_guardar(text,jsonb,jsonb,jsonb) from public, anon, authenticated, service_role;
grant execute on function public.tasky_chat_archivos_listar(),
  public.tasky_chat_archivos_guardar(text,jsonb,jsonb,jsonb) to service_role;
