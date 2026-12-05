-- Synthetic verification, leaves no data.
begin;
insert into public.proyectos ("ID_proyecto","DS_nombre","DS_programaCreacion")
values ('pruebaArchivosTasky','Archivos','pruebaArchivos');
do $$
declare
  v_proyecto text := 'pruebaArchivosTasky';
  v_hash text := repeat('a', 64);
  v_uno jsonb := jsonb_build_object('files/a.txt',v_hash);
  v_dos jsonb := jsonb_build_object('files/b.txt',v_hash);
  v_bytes jsonb := '{"files/a.txt":12}'::jsonb;
  v_segundos jsonb := '{"files/b.txt":12}'::jsonb;
begin
  if public.tasky_chat_archivos_guardar(v_proyecto,null,v_uno,v_bytes) is distinct from 'saved' then
    raise exception 'No pudo cargar el primer archivo';
  end if;
  if public.tasky_chat_archivos_guardar(v_proyecto,null,v_uno,v_bytes) is distinct from 'unchanged' then
    raise exception 'La repetición exacta no es idempotente';
  end if;
  if public.tasky_chat_archivos_guardar(v_proyecto,null,v_dos,v_segundos) is distinct from 'conflict' then
    raise exception 'No detectó el manifiesto local desactualizado';
  end if;
  if public.tasky_chat_archivos_guardar(v_proyecto,v_uno,v_dos,v_segundos) is distinct from 'saved' then
    raise exception 'No pudo reemplazar el índice esperado';
  end if;
  if not (public.tasky_chat_archivos_listar() @>
      jsonb_build_array(jsonb_build_object('projectId',v_proyecto,'manifest',v_dos))) then
    raise exception 'El RPC no devuelve el manifiesto nuevo';
  end if;
  if not exists (select 1 from public.archivos
    where "ID_proyecto"=v_proyecto and "DS_rutaOriginal"='files/a.txt'
      and "DS_rutaObjeto"=v_proyecto||'/'||v_hash and "NU_bytes"=12 and not "BL_estado") then
    raise exception 'No se preservó el registro desactivado y sus metadatos';
  end if;
  begin
    perform public.tasky_chat_archivos_guardar('proyectoAusente',null,v_uno,v_bytes);
    raise exception 'Se aceptó escribir en un proyecto que no existe';
  exception when raise_exception then
    if sqlerrm <> 'El proyecto no existe' then raise; end if;
  end;
  begin
    perform public.tasky_chat_archivos_guardar(v_proyecto,v_dos,v_uno,'{}'::jsonb);
    raise exception 'Se aceptó un archivo sin tamaño conocido';
  exception when raise_exception then
    if sqlerrm <> 'Índice de archivos inválido' then raise; end if;
  end;
  begin
    perform public.tasky_chat_archivos_guardar(v_proyecto,v_dos,
      jsonb_build_object('files/../secret',v_hash),'{"files/../secret":12}'::jsonb);
    raise exception 'Se aceptó una ruta inválida';
  exception when raise_exception then
    if sqlerrm <> 'Índice de archivos inválido' then raise; end if;
  end;
  if has_function_privilege('anon','public.tasky_chat_archivos_listar()','EXECUTE')
      or not has_function_privilege('service_role','public.tasky_chat_archivos_listar()','EXECUTE')
      or exists (select 1 from storage.buckets where id='tasky-private-workspace' and public) then
    raise exception 'Permisos de almacenamiento incorrectos';
  end if;
end;
$$;
set local role service_role;
do $$
declare
  v_actual jsonb := jsonb_build_object('files/b.txt',repeat('a',64));
begin
  if public.tasky_chat_archivos_guardar('pruebaArchivosTasky',v_actual,'{}'::jsonb,'{}'::jsonb)
      is distinct from 'saved' then raise exception 'El backend no pudo guardar el manifiesto'; end if;
  if not (public.tasky_chat_archivos_listar() @>
      '[{"projectId":"pruebaArchivosTasky","manifest":{}}]'::jsonb) then
    raise exception 'El backend no pudo recuperar el manifiesto vacío';
  end if;
end;
$$;
reset role;
rollback;
