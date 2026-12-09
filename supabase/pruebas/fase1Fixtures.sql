-- Datos sintéticos para una base de ensayo vacía.
insert into public.tasky_chat_history values ('p','a','legacy','[{"text":"histórico sintético"}]','{"text":"resumen sintético"}');
insert into public.proyectos ("ID_proyecto","DS_nombre","BL_estado","DS_programaCreacion","DS_programaModificacion")
values ('p','Proyecto activo',true,'fixture','fixture'),('inactivo','Proyecto inactivo',false,'fixture','fixture');
insert into public.areas ("ID_proyecto","ID_area","DS_nombre","NU_orden","BL_estado","DS_programaCreacion","DS_programaModificacion")
values ('p','a','Área activa',0,true,'fixture','fixture'),('p','b','Área inactiva',1,false,'fixture','fixture'),
('inactivo','a','Área bajo padre inactivo',0,true,'fixture','fixture');
insert into public.chats ("ID_proyecto","ID_area","ID_chat","DS_nombre","NU_orden","BL_estado","DS_programaCreacion","DS_programaModificacion")
values ('p','a','c','Chat activo',0,true,'fixture','fixture'),('p','b','c','Chat bajo área inactiva',0,true,'fixture','fixture'),
('inactivo','a','c','Chat bajo proyecto inactivo',0,true,'fixture','fixture'),('p','a','baja','Chat inactivo',1,false,'fixture','fixture');
insert into public.mensajes ("ID_proyecto","ID_area","ID_chat","ID_mensaje","NU_orden","CD_rol","DS_contenido","BL_estado","DS_programaCreacion","DS_programaModificacion")
values ('p','a','c','m',0,'usuario','Mensaje activo',true,'fixture','fixture'),('p','a','c','m2',1,'asistente','Mensaje inactivo',false,'fixture','fixture'),
('p','b','c','m',0,'usuario','Mensaje bajo área inactiva',true,'fixture','fixture');
insert into public."resumenChat" ("ID_proyecto","ID_area","ID_chat","DS_contenido","BL_estado","DS_programaCreacion","DS_programaModificacion")
values ('p','a','c','Resumen activo',true,'fixture','fixture'),('p','b','c','Resumen inactivo',false,'fixture','fixture');
insert into public.archivos ("ID_proyecto","ID_archivo","ID_area","DS_rutaOriginal","DS_rutaObjeto","DS_hash","NU_bytes","BL_estado","DS_programaCreacion","DS_programaModificacion")
values ('p','reglas','a','rules.md','p/reglas',repeat('a',64),5,true,'fixture','fixture'),
('p','contexto','a','info/context.md','p/contexto',repeat('b',64),7,true,'fixture','fixture'),
('p','adjunto','a','files/adjunto.txt','p/adjunto',repeat('c',64),9,true,'fixture','fixture'),
('p','baja','b','files/baja.txt','p/baja',repeat('d',64),2,false,'fixture','fixture');
insert into public."archivosMensaje" ("ID_proyecto","ID_area","ID_chat","ID_mensaje","ID_archivo","CD_vinculo","DS_programaCreacion","DS_programaModificacion")
values ('p','a','c','m','adjunto','adjunto','fixture','fixture');
do $$ begin
 begin
  insert into public.areas ("ID_proyecto","ID_area","DS_nombre","NU_orden","DS_programaCreacion","DS_programaModificacion") values ('ausente','a','Inválida',0,'fixture','fixture');
  raise exception 'Área huérfana aceptada';
 exception when foreign_key_violation then null; end;
 begin
  insert into public."archivosMensaje" ("ID_proyecto","ID_area","ID_chat","ID_mensaje","ID_archivo","CD_vinculo","DS_programaCreacion","DS_programaModificacion")
  values ('p','b','c','m','desconocido','adjunto','fixture','fixture');
  raise exception 'Archivo huérfano aceptado';
 exception when foreign_key_violation then null; end;
end $$;
