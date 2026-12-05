-- Historial de Tasky sobre el esquema relacional. Las credenciales no forman parte de este contrato.
create function public."historialBloquearChat"(p_project text, p_area text, p_chat text)
returns boolean language plpgsql security invoker set search_path = '' as $$
begin
  perform 1 from public.chats c
  join public.areas a using ("ID_organizacion","ID_proyecto","ID_area")
  join public.proyectos p using ("ID_organizacion","ID_proyecto")
  where c."ID_organizacion"=1 and c."ID_proyecto"=p_project
    and c."ID_area"=p_area and c."ID_chat"=p_chat
    and c."BL_estado" and a."BL_estado" and p."BL_estado"
  for update of c;
  return found;
end;
$$;

create function public."historialLeer"(p_project text, p_area text, p_chat text)
returns jsonb language sql stable security invoker set search_path = '' as $$
  select jsonb_build_object(
    'entries', coalesce((
      select jsonb_agg(m."JS_datos" order by m."NU_orden") from public.mensajes m
      where m."ID_organizacion"=1 and m."ID_proyecto"=p_project and m."ID_area"=p_area and m."ID_chat"=p_chat and m."BL_estado"
    ), '[]'::jsonb),
    'summary', (
      select jsonb_build_object('text',r."DS_contenido",'uptoTs',r."NU_limite",
        'updatedAt',to_char(r."DT_fechaOriginal" at time zone 'UTC','YYYY-MM-DD"T"HH24:MI:SS.MS"Z"'))
      from public."resumenChat" r
      where r."ID_organizacion"=1 and r."ID_proyecto"=p_project and r."ID_area"=p_area and r."ID_chat"=p_chat and r."BL_estado"
    )
  ) where exists (
    select 1 from public.chats c
    join public.areas a using ("ID_organizacion","ID_proyecto","ID_area")
    join public.proyectos p using ("ID_organizacion","ID_proyecto")
    where c."ID_organizacion"=1 and c."ID_proyecto"=p_project and c."ID_area"=p_area and c."ID_chat"=p_chat
      and c."BL_estado" and a."BL_estado" and p."BL_estado"
  )
  union all
  select '{"entries":[],"summary":null}'::jsonb where not exists (
    select 1 from public.chats c
    join public.areas a using ("ID_organizacion","ID_proyecto","ID_area")
    join public.proyectos p using ("ID_organizacion","ID_proyecto")
    where c."ID_organizacion"=1 and c."ID_proyecto"=p_project and c."ID_area"=p_area and c."ID_chat"=p_chat
      and c."BL_estado" and a."BL_estado" and p."BL_estado"
  );
$$;

-- An internal ID derived from immutable order avoids collapsing duplicate or absent legacy IDs.
-- The external ID and any provider/file metadata remain in the complete original message payload.
create function public."historialInsertarMensaje"(
  p_project text,p_area text,p_chat text,p_orden bigint,p_entry jsonb,p_programa text
) returns void language plpgsql security invoker set search_path = '' as $$
declare
  v_rol text;
  v_fecha timestamptz;
begin
  if jsonb_typeof(p_entry) is distinct from 'object' then
    raise exception 'Mensaje inválido' using errcode='22023';
  end if;
  v_rol := case p_entry->>'role' when 'user' then 'usuario' when 'assistant' then 'asistente' when 'system' then 'sistema' end;
  if v_rol is null then raise exception 'Rol de mensaje inválido' using errcode='22023'; end if;
  if jsonb_typeof(p_entry->'ts')='number' and abs((p_entry->>'ts')::numeric) <= 8000000000000000 then
    if (p_entry->>'ts')::numeric >= -200000000000000 then
      v_fecha := to_timestamp((p_entry->>'ts')::double precision / 1000.0);
    end if;
  end if;
  insert into public.mensajes (
    "ID_organizacion","ID_proyecto","ID_area","ID_chat","ID_mensaje","NU_orden","CD_rol",
    "DT_fechaOriginal","DS_contenido","JS_datos","DS_programaCreacion","DS_programaModificacion"
  ) values (1,p_project,p_area,p_chat,'m'||p_orden,p_orden,v_rol,v_fecha,coalesce(p_entry->>'content',''),p_entry,p_programa,p_programa);
end;
$$;

create function public."historialVincularArchivos"(
  p_project text,p_area text,p_chat text,p_mensaje text,p_programa text
)
returns void language sql security invoker set search_path = '' as $$
  insert into public."archivosMensaje" (
    "ID_organizacion","ID_proyecto","ID_area","ID_chat","ID_mensaje","ID_archivo","CD_vinculo",
    "DS_programaCreacion","DS_programaModificacion"
  )
  select distinct 1,p_project,p_area,p_chat,m."ID_mensaje",a."ID_archivo",v.tipo,p_programa,p_programa
  from public.mensajes m
  cross join lateral (
    select coalesce(x.value->>'path',x.value->>'url') as ruta,'adjunto'::text as tipo
    from jsonb_array_elements(case jsonb_typeof(m."JS_datos"->'attachments')
      when 'array' then m."JS_datos"->'attachments' else '[]'::jsonb end) x
    union all
    select coalesce(x.value->>'path',x.value->>'url'),'generado'
    from jsonb_array_elements(case when jsonb_typeof(m."JS_datos"->'files') = 'array'
      then m."JS_datos"->'files' else '[]'::jsonb end
      || jsonb_build_array(m."JS_datos"->'file')) x
  ) v
  join public.archivos a on a."ID_organizacion"=m."ID_organizacion" and a."ID_proyecto"=m."ID_proyecto"
    and (a."ID_area" is null or a."ID_area"=m."ID_area") and a."DS_rutaOriginal"=v.ruta and a."BL_estado"
  where m."ID_organizacion"=1 and m."ID_proyecto"=p_project and m."ID_area"=p_area and m."ID_chat"=p_chat and m."BL_estado"
    and (p_mensaje is null or m."ID_mensaje"=p_mensaje)
  on conflict ("ID_organizacion","ID_proyecto","ID_area","ID_chat","ID_mensaje","ID_archivo","CD_vinculo") do nothing;
$$;

create function public."historialAnexar"(p_project text,p_area text,p_chat text,p_entry jsonb)
returns void language plpgsql security invoker set search_path = '' as $$
declare v_orden bigint;
begin
  if not public."historialBloquearChat"(p_project,p_area,p_chat) then
    raise exception 'No existe el chat activo' using errcode='23503';
  end if;
  select coalesce(max(m."NU_orden"),-1)+1 into v_orden from public.mensajes m
    where m."ID_organizacion"=1 and m."ID_proyecto"=p_project and m."ID_area"=p_area and m."ID_chat"=p_chat;
  perform public."historialInsertarMensaje"(p_project,p_area,p_chat,v_orden,p_entry,'backendTasky');
  if p_entry ? 'attachments' or p_entry ? 'file' or p_entry ? 'files' then
    perform public."historialVincularArchivos"(p_project,p_area,p_chat,'m'||v_orden,'backendTasky');
  end if;
end;
$$;

create function public."historialDesactivar"(
  p_project text,p_area text,p_chat text,p_despues bigint
) returns integer language plpgsql security invoker set search_path = '' as $$
declare v_cantidad integer;
begin
  update public."archivosMensaje" v set "BL_estado"=false,"DS_programaModificacion"='backendTasky'
    where v."ID_organizacion"=1 and v."ID_proyecto"=p_project and v."ID_area"=p_area
      and v."ID_chat"=p_chat and v."BL_estado" and (
        p_despues is null or exists (
          select 1 from public.mensajes m where m."ID_organizacion"=v."ID_organizacion"
            and m."ID_proyecto"=v."ID_proyecto" and m."ID_area"=v."ID_area" and m."ID_chat"=v."ID_chat"
            and m."ID_mensaje"=v."ID_mensaje" and m."NU_orden">p_despues
        )
      );
  update public.mensajes m set "BL_estado"=false,"DS_programaModificacion"='backendTasky'
    where m."ID_organizacion"=1 and m."ID_proyecto"=p_project and m."ID_area"=p_area
      and m."ID_chat"=p_chat and m."BL_estado" and (p_despues is null or m."NU_orden">p_despues);
  get diagnostics v_cantidad = row_count;
  if p_despues is null or v_cantidad>0 then
    update public."resumenChat" r set "BL_estado"=false,"DS_programaModificacion"='backendTasky'
      where r."ID_organizacion"=1 and r."ID_proyecto"=p_project and r."ID_area"=p_area
        and r."ID_chat"=p_chat and r."BL_estado";
  end if;
  return v_cantidad;
end;
$$;

create function public."historialTruncar"(p_project text,p_area text,p_chat text)
returns jsonb language plpgsql security invoker set search_path = '' as $$
declare v_orden bigint; v_usuario jsonb; v_cantidad integer;
begin
  if not public."historialBloquearChat"(p_project,p_area,p_chat) then
    return '{"lastUser":null,"removed":0}'::jsonb;
  end if;
  select m."NU_orden",m."JS_datos" into v_orden,v_usuario from public.mensajes m
    where m."ID_organizacion"=1 and m."ID_proyecto"=p_project and m."ID_area"=p_area
      and m."ID_chat"=p_chat and m."BL_estado" and m."CD_rol"='usuario'
    order by m."NU_orden" desc limit 1;
  if not found then return '{"lastUser":null,"removed":0}'::jsonb; end if;
  v_cantidad := public."historialDesactivar"(p_project,p_area,p_chat,v_orden);
  return jsonb_build_object('lastUser',v_usuario,'removed',v_cantidad);
end;
$$;

create function public."historialEscribirResumen"(
  p_project text,p_area text,p_chat text,p_summary jsonb,p_programa text
) returns void language plpgsql security invoker set search_path = '' as $$
declare v_limite bigint; v_fecha timestamptz;
begin
  if p_summary is null or p_summary='null'::jsonb then
    update public."resumenChat" r set "BL_estado"=false,"DS_programaModificacion"=p_programa
    where r."ID_organizacion"=1 and r."ID_proyecto"=p_project and r."ID_area"=p_area
      and r."ID_chat"=p_chat and r."BL_estado";
    return;
  end if;
  if jsonb_typeof(p_summary) is distinct from 'object' or jsonb_typeof(p_summary->'text') is distinct from 'string'
    or (p_summary - array['text','uptoTs','updatedAt']) <> '{}'::jsonb
    or coalesce(jsonb_typeof(p_summary->'uptoTs'),'null') not in ('number','null')
    or coalesce(jsonb_typeof(p_summary->'updatedAt'),'null') not in ('string','null') then
    raise exception 'Formato de resumen no reconocido; no se guardó información parcial' using errcode='22023';
  end if;
  v_limite := (p_summary->>'uptoTs')::bigint;
  v_fecha := (p_summary->>'updatedAt')::timestamptz;
  if v_fecha is not null and (not isfinite(v_fecha)
    or to_char(v_fecha at time zone 'UTC','YYYY-MM-DD"T"HH24:MI:SS.MS"Z"') <> p_summary->>'updatedAt') then
    raise exception 'Fecha de resumen no reconocida' using errcode='22023';
  end if;
  insert into public."resumenChat" (
    "ID_organizacion","ID_proyecto","ID_area","ID_chat","DS_contenido","NU_limite","DT_fechaOriginal",
    "DS_programaCreacion","DS_programaModificacion"
  ) values (1,p_project,p_area,p_chat,p_summary->>'text',v_limite,v_fecha,p_programa,p_programa)
  on conflict ("ID_organizacion","ID_proyecto","ID_area","ID_chat") do update
    set "DS_contenido"=excluded."DS_contenido","NU_limite"=excluded."NU_limite",
      "DT_fechaOriginal"=excluded."DT_fechaOriginal","BL_estado"=true,"DS_programaModificacion"=p_programa;
end;
$$;

create function public."historialGuardarResumen"(p_project text,p_area text,p_chat text,p_summary jsonb)
returns void language plpgsql security invoker set search_path = '' as $$
begin
  if not public."historialBloquearChat"(p_project,p_area,p_chat) then
    raise exception 'No existe el chat activo' using errcode='23503';
  end if;
  perform public."historialEscribirResumen"(p_project,p_area,p_chat,p_summary,'backendTasky');
end;
$$;

create function public."historialListar"(p_project text,p_area text)
returns jsonb language sql stable security invoker set search_path = '' as $$
  select coalesce(jsonb_agg(jsonb_build_object('chatId',x.chat,'entries',x.entries) order by x.chat),'[]'::jsonb)
  from (
    select m."ID_chat" as chat,jsonb_agg(m."JS_datos" order by m."NU_orden") as entries
    from public.mensajes m
    join public.chats c using ("ID_organizacion","ID_proyecto","ID_area","ID_chat")
    join public.areas a using ("ID_organizacion","ID_proyecto","ID_area")
    join public.proyectos p using ("ID_organizacion","ID_proyecto")
    where m."ID_organizacion"=1 and m."ID_proyecto"=p_project and m."ID_area"=p_area
      and m."BL_estado" and c."BL_estado" and a."BL_estado" and p."BL_estado"
      and (m."JS_datos" ? 'file' or m."JS_datos" ? 'files')
    group by m."ID_chat"
  ) x;
$$;

create function public."historialEliminar"(p_project text,p_area text,p_chat text)
returns void language plpgsql security invoker set search_path = '' as $$
declare v_chat text;
begin
  for v_chat in
    select c."ID_chat" from public.chats c where c."ID_organizacion"=1 and c."ID_proyecto"=p_project
      and c."ID_area"=p_area and (p_chat is null or c."ID_chat"=p_chat)
    order by c."ID_chat" for update
  loop
    perform public."historialDesactivar"(p_project,p_area,v_chat,null);
  end loop;
end;
$$;

create function public."historialImportar"(
  p_project text,p_area text,p_chat text,p_entries jsonb,p_summary jsonb
) returns text language plpgsql security invoker set search_path = '' as $$
declare v_actual jsonb; v_entrada jsonb; v_orden bigint; v_resumen jsonb;
begin
  if not public."historialBloquearChat"(p_project,p_area,p_chat) then
    raise exception 'No existe el chat activo' using errcode='23503';
  end if;
  if jsonb_typeof(p_entries) is distinct from 'array' then
    raise exception 'Historial de importación inválido' using errcode='22023';
  end if;
  v_resumen := case when p_summary is null or p_summary='null'::jsonb then 'null'::jsonb
    else jsonb_build_object('text',p_summary->'text','uptoTs',p_summary->'uptoTs','updatedAt',p_summary->'updatedAt') end;
  if v_resumen <> 'null'::jsonb and (
    jsonb_typeof(p_summary) is distinct from 'object' or (p_summary - array['text','uptoTs','updatedAt']) <> '{}'::jsonb
  ) then raise exception 'Formato de resumen de importación no reconocido' using errcode='22023'; end if;
  v_actual := public."historialLeer"(p_project,p_area,p_chat);
  if v_actual->'entries'=p_entries and v_actual->'summary'=v_resumen then
    perform public."historialVincularArchivos"(p_project,p_area,p_chat,null,'migracionTasky');
    return 'unchanged';
  end if;
  if exists (select 1 from public.mensajes m where m."ID_organizacion"=1 and m."ID_proyecto"=p_project
      and m."ID_area"=p_area and m."ID_chat"=p_chat)
    or exists (select 1 from public."resumenChat" r where r."ID_organizacion"=1 and r."ID_proyecto"=p_project
      and r."ID_area"=p_area and r."ID_chat"=p_chat) then
    return 'conflict';
  end if;
  for v_entrada,v_orden in select value,ordinality from jsonb_array_elements(p_entries) with ordinality loop
    perform public."historialInsertarMensaje"(p_project,p_area,p_chat,v_orden-1,v_entrada,'migracionTasky');
  end loop;
  perform public."historialEscribirResumen"(p_project,p_area,p_chat,p_summary,'migracionTasky');
  perform public."historialVincularArchivos"(p_project,p_area,p_chat,null,'migracionTasky');
  return 'imported';
end;
$$;

revoke all on function
  public."historialBloquearChat"(text,text,text),
  public."historialLeer"(text,text,text),
  public."historialInsertarMensaje"(text,text,text,bigint,jsonb,text),
  public."historialVincularArchivos"(text,text,text,text,text),
  public."historialAnexar"(text,text,text,jsonb),
  public."historialDesactivar"(text,text,text,bigint),
  public."historialTruncar"(text,text,text),
  public."historialEscribirResumen"(text,text,text,jsonb,text),
  public."historialGuardarResumen"(text,text,text,jsonb),
  public."historialListar"(text,text),
  public."historialEliminar"(text,text,text),
  public."historialImportar"(text,text,text,jsonb,jsonb)
from public, anon, authenticated, service_role;
grant execute on function
  public."historialBloquearChat"(text,text,text),
  public."historialLeer"(text,text,text),
  public."historialInsertarMensaje"(text,text,text,bigint,jsonb,text),
  public."historialVincularArchivos"(text,text,text,text,text),
  public."historialAnexar"(text,text,text,jsonb),
  public."historialDesactivar"(text,text,text,bigint),
  public."historialTruncar"(text,text,text),
  public."historialEscribirResumen"(text,text,text,jsonb,text),
  public."historialGuardarResumen"(text,text,text,jsonb),
  public."historialListar"(text,text),
  public."historialEliminar"(text,text,text),
  public."historialImportar"(text,text,text,jsonb,jsonb)
to service_role;
-- Preserve the old task/archive event stream as a private project file, not as chat messages.
create or replace function public.tasky_chat_archivos_guardar(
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
         or (x.key !~ '^(info/|ai/|files/|tasks/|history/|rules[.]md$)' and x.key <> 'chat/history.jsonl')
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
