-- Fixture with colliding legacy IDs; rolls back all synthetic data.
begin;
select public."guardarCatalogoProyecto"('pruebaHistorial','Prueba historial',
  '{"activeAreaId":"a1","areas":[{"id":"a1","name":"Uno","activeChatId":"c1","chats":[{"id":"c1","name":"Chat 1"}]},{"id":"a2","name":"Dos","activeChatId":"c1","chats":[{"id":"c1","name":"Chat 1"}]}]}'::jsonb,'pruebaTasky');
insert into public.archivos (
  "ID_proyecto","ID_area","ID_archivo","DS_rutaOriginal","DS_rutaObjeto","DS_hash","NU_bytes",
  "DS_programaCreacion","DS_programaModificacion"
) values (
  'pruebaHistorial','a1','archivo1','files/generated/doc.docx','prueba/archivo',repeat('a',64),5,'pruebaTasky','pruebaTasky'
);

do $$
declare
  v_user jsonb := '{"id":"duplicado","role":"user","content":"Pregunta","ts":1760000000000}';
  v_assistant jsonb := '{"id":"duplicado","role":"assistant","content":"Respuesta","ts":1760000000000,
    "file":{"path":"files/generated/doc.docx","filename":"doc.docx"},
    "files":[{"url":"files/generated/doc.docx","name":"doc.docx"}],"meta":{"original":true}}';
  v_summary jsonb := '{"text":"Resumen","uptoTs":1760000000000,"updatedAt":"2026-12-01T01:00:00.123Z"}';
  v_current jsonb;
  v_entries jsonb := jsonb_build_array(v_user,v_assistant);
begin
  if has_function_privilege('anon','public."historialLeer"(text,text,text)','EXECUTE')
    or has_function_privilege('authenticated','public."historialAnexar"(text,text,text,jsonb)','EXECUTE')
    or not has_function_privilege('service_role','public."historialImportar"(text,text,text,jsonb,jsonb)','EXECUTE') then
    raise exception 'Permisos de historial inesperados';
  end if;
  if public."historialImportar"('pruebaHistorial','a1','c1',v_entries,v_summary) <> 'imported' then
    raise exception 'No importó mensajes y resumen';
  end if;
  if public."historialImportar"('pruebaHistorial','a1','c1',v_entries,v_summary) <> 'unchanged' then
    raise exception 'La repetición no es idempotente';
  end if;
  if public."historialImportar"('pruebaHistorial','a1','c1',jsonb_build_array(v_user),null) <> 'conflict' then
    raise exception 'Una segunda importación no debe sobreescribir';
  end if;
  v_current := public."historialLeer"('pruebaHistorial','a1','c1');
  if v_current->'entries' is distinct from v_entries or v_current->'summary' is distinct from v_summary then
    raise exception 'El historial no conservó el JSON ni el orden';
  end if;
  if public."historialLeer"('pruebaHistorial','a2','c1') is distinct from '{"entries":[],"summary":null}'::jsonb then
    raise exception 'El historial se mezcló entre dos áreas';
  end if;
  if public."historialListar"('pruebaHistorial','a1') is distinct from
    jsonb_build_array(jsonb_build_object('chatId','c1','entries',jsonb_build_array(v_assistant))) then
    raise exception 'Listar archivos no conservó el contrato';
  end if;
  if (select count(*) from public."archivosMensaje" where "ID_proyecto"='pruebaHistorial' and "BL_estado") <> 1 then
    raise exception 'La relación de archivo faltó o se repitió';
  end if;
  if public."historialTruncar"('pruebaHistorial','a1','c1') is distinct from
    jsonb_build_object('lastUser',v_user,'removed',1) then
    raise exception 'Truncar no conservó el último mensaje del usuario';
  end if;
  v_current := public."historialLeer"('pruebaHistorial','a1','c1');
  if v_current is distinct from jsonb_build_object('entries',jsonb_build_array(v_user),'summary',null) then
    raise exception 'Truncar no invalidó el resumen';
  end if;
  if exists (select 1 from public."archivosMensaje" where "ID_proyecto"='pruebaHistorial' and "BL_estado") then
    raise exception 'Truncar dejó una relación de archivo activa';
  end if;
  perform public."historialAnexar"('pruebaHistorial','a1','c1',v_assistant);
  if not exists (select 1 from public.mensajes where "ID_proyecto"='pruebaHistorial' and "BL_estado" and "ID_mensaje"='m2'
    and "DS_programaCreacion"='backendTasky' and "DT_fechaOriginal"=to_timestamp(1760000000)) then
    raise exception 'Anexar reutilizó un ID o no preservó auditoría/fecha';
  end if;
  perform public."historialGuardarResumen"('pruebaHistorial','a2','c1',v_summary);
  perform public."historialEliminar"('pruebaHistorial','a1',null);
  if public."historialLeer"('pruebaHistorial','a1','c1') is distinct from '{"entries":[],"summary":null}'::jsonb
    or public."historialLeer"('pruebaHistorial','a2','c1')->'summary' is distinct from v_summary then
    raise exception 'Eliminar no respetó el ámbito';
  end if;
  if public."historialImportar"('pruebaHistorial','a1','c1',v_entries,v_summary) <> 'conflict' then
    raise exception 'La importación no debe restaurar un historial eliminado';
  end if;
  begin
    perform public."historialImportar"('pruebaHistorial','a2','c1',jsonb_build_array(v_user),v_summary || '{"extension":true}');
    raise exception 'Se descartó silenciosamente una extensión desconocida de resumen';
  exception when invalid_parameter_value then null;
  end;
  begin
    perform public."historialAnexar"('pruebaHistorial','a2','inexistente',v_user);
    raise exception 'Se aceptó un mensaje sin padre';
  exception when foreign_key_violation then null;
  end;
end;
$$;
rollback;
