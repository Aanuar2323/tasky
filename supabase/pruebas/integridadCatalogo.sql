-- Synthetic probe: run as database owner; this transaction leaves no records.
begin;
select public."guardarCatalogoProyecto"('pruebaTaskyCatalogo','Prueba Tasky',
'{"activeAreaId":"a2","areas":[{"id":"a1","name":"Primera","activeChatId":"c1","chats":[{"id":"c1","name":"Chat 1"}]},{"id":"a2","name":"Segunda","activeChatId":"c1","chats":[{"id":"c1","name":"Chat 2"}]}]}'::jsonb,'pruebaCreacion');

do $$
declare
  doc jsonb := public."leerCatalogoProyecto"('pruebaTaskyCatalogo');
begin
  if doc->>'activeAreaId' is distinct from 'a2'
     or jsonb_array_length(doc->'areas') is distinct from 2
     or doc#>>'{areas,1,chats,0,id}' is distinct from 'c1'
     or doc#>>'{areas,1,chats,0,name}' is distinct from 'Chat 2' then
    raise exception 'El catálogo no conservó la estructura ni los IDs locales';
  end if;
  if public."leerCatalogoProyecto"('pruebaInexistente') is not null then
    raise exception 'La lectura de un proyecto inexistente no devolvió null';
  end if;
  if not exists (select 1 from public.proyectos where "ID_proyecto"='pruebaTaskyCatalogo'
      and "ID_organizacion"=1 and "DT_fechaCreacion"="DT_fechaModificacion"
      and "DS_programaCreacion"="DS_programaModificacion") then
    raise exception 'La auditoría inicial no coincide';
  end if;
  begin
    insert into public.areas ("ID_organizacion","ID_proyecto","ID_area","DS_nombre","NU_orden","DS_programaCreacion")
    values (1900000000,'pruebaTaskyCatalogo','invalida','Inválida',0,'pruebaIntegridad');
    raise exception 'Se aceptó un área sin organización válida';
  exception when foreign_key_violation then null;
  end;
  begin
    insert into public.mensajes ("ID_proyecto","ID_area","ID_chat","ID_mensaje","NU_orden","CD_rol","DS_contenido","DS_programaCreacion")
    values ('pruebaTaskyCatalogo','a1','c2','m1',0,'usuario','Prueba','pruebaIntegridad');
    raise exception 'Se aceptó un mensaje sin chat padre';
  exception when foreign_key_violation then null;
  end;
  if has_table_privilege('anon','public.proyectos','SELECT')
      or has_function_privilege('authenticated','public."leerCatalogoProyecto"(text)','EXECUTE')
      or not has_function_privilege('service_role','public."guardarCatalogoProyecto"(text,text,jsonb,text)','EXECUTE') then
    raise exception 'Permisos de catálogo incorrectos';
  end if;
end;
$$;

update public.proyectos set "DS_nombre"='Prueba renombrada',
  "DS_programaModificacion"='pruebaModificacion', "DS_programaCreacion"='intentoModificarCreacion'
where "ID_organizacion"=1 and "ID_proyecto"='pruebaTaskyCatalogo';

do $$
begin
  if not exists (select 1 from public.proyectos where "ID_proyecto"='pruebaTaskyCatalogo'
      and "DS_programaCreacion"='pruebaCreacion' and "DS_programaModificacion"='pruebaModificacion'
      and "DT_fechaModificacion" >= "DT_fechaCreacion") then
    raise exception 'Se alteró la auditoría de creación al modificar';
  end if;
end;
$$;
rollback;
