begin;
do $$
declare tabla text; cols text[];
begin
 foreach tabla in array array['propietariosChat','accesosArchivo'] loop
  select array_agg(attname::text order by attnum) into cols from pg_attribute
  where attrelid=format('identidad.%I',tabla)::regclass and attnum>0 and not attisdropped;
  assert cols[1]='ID_organizacion';
  assert cols[array_length(cols,1)-4:array_length(cols,1)]=array['BL_estado','DT_fechaCreacion','DS_programaCreacion','DT_fechaModificacion','DS_programaModificacion'];
 end loop;
end $$;
insert into auth.users(id) values ('00000000-0000-4000-8000-000000000001'),('00000000-0000-4000-8000-000000000002'),('00000000-0000-4000-8000-000000000003');
select set_config('request.jwt.claim.sub','00000000-0000-4000-8000-000000000001',true);
create temp table orgs as select public."crearOrganizacion"('Uno') a,public."crearOrganizacion"('Dos') b;
insert into identidad."perfilesUsuario" ("ID_usuario") values ('00000000-0000-4000-8000-000000000002'),('00000000-0000-4000-8000-000000000003');
insert into identidad."membresiasOrganizacion" ("ID_organizacion","ID_usuario","CD_rol")
select a,'00000000-0000-4000-8000-000000000002'::uuid,'miembro' from orgs union all select a,'00000000-0000-4000-8000-000000000003'::uuid,'propietario' from orgs;
insert into public.proyectos ("ID_organizacion","ID_proyecto","DS_nombre","DS_programaCreacion","DS_programaModificacion") select a,'p','P','test','test' from orgs union all select b,'p','P','test','test' from orgs;
insert into public.areas ("ID_organizacion","ID_proyecto","ID_area","DS_nombre","NU_orden","DS_programaCreacion","DS_programaModificacion") select a,'p','a','A',0,'test','test' from orgs union all select b,'p','a','A',0,'test','test' from orgs;
create temp table chat as select public."crearChatV2"(a,'p','a','Privado') id from orgs;
insert into public.archivos ("ID_organizacion","ID_proyecto","ID_archivo","ID_area","DS_rutaOriginal","DS_rutaObjeto","DS_hash","NU_bytes","DS_programaCreacion","DS_programaModificacion")
select a,'p',x,'a',x,x,repeat('a',64),1,'test','test' from orgs cross join unnest(array['privado','compartido','reserva','legacy']) x;
insert into identidad."accesosArchivo" ("ID_organizacion","ID_proyecto","ID_archivo","ID_area","CD_visibilidad","ID_chatPrivado","ID_usuarioPropietario","DT_fechaPublicacion")
select a,'p','privado','a','privado',id,'00000000-0000-4000-8000-000000000001',now() from orgs,chat;
insert into identidad."accesosArchivo" ("ID_organizacion","ID_proyecto","ID_archivo","ID_area","CD_visibilidad","DT_fechaPublicacion")
select a,'p',x,'a','compartido',case when x='compartido' then now() end from orgs cross join unnest(array['compartido','reserva']) x;
do $$ begin
 begin
  insert into identidad."accesosArchivo" ("ID_organizacion","ID_proyecto","ID_archivo","ID_area","CD_visibilidad","ID_chatPrivado","ID_usuarioPropietario")
  select a,'p','legacy','a','privado',id,'00000000-0000-4000-8000-000000000002' from orgs,chat;
  raise exception 'Dueño incoherente permitido';
 exception when foreign_key_violation then null;
 end;
end $$;
grant select on orgs to authenticated;
set local role authenticated;
do $$ begin
 assert (select count(*)=1 from public."resolverArchivoV2"((select a from orgs),'p','privado'));
 assert (select count(*)=1 from public."resolverArchivoV2"((select a from orgs),'p','compartido'));
 assert (select count(*)=0 from public."resolverArchivoV2"((select a from orgs),'p','reserva'));
 assert (select count(*)=0 from public."resolverArchivoV2"((select a from orgs),'p','legacy'));
 assert (select count(*)=0 from public."resolverArchivoV2"((select b from orgs),'p','privado'));
 begin perform * from identidad."accesosArchivo"; raise exception 'Tabla expuesta'; exception when insufficient_privilege then null; end;
end $$;
select set_config('request.jwt.claim.sub','00000000-0000-4000-8000-000000000002',true);
do $$ begin
 assert (select count(*)=0 from public."resolverArchivoV2"((select a from orgs),'p','privado'));
 assert (select count(*)=1 from public."resolverArchivoV2"((select a from orgs),'p','compartido'));
end $$;
select set_config('request.jwt.claim.sub','00000000-0000-4000-8000-000000000003',true);
do $$ begin assert (select count(*)=0 from public."resolverArchivoV2"((select a from orgs),'p','privado')); end $$;
reset role;
update identidad."accesosArchivo" set "BL_estado"=false where "ID_archivo"='compartido';
update identidad."propietariosChat" set "BL_estado"=false;
select set_config('request.jwt.claim.sub','00000000-0000-4000-8000-000000000001',true);
set local role authenticated;
do $$ begin
 assert (select count(*)=0 from public."resolverArchivoV2"((select a from orgs),'p','privado'));
 assert (select count(*)=0 from public."resolverArchivoV2"((select a from orgs),'p','compartido'));
end $$;
reset role;
update identidad."propietariosChat" set "BL_estado"=true;
update public.areas set "BL_estado"=false where "ID_organizacion"=(select a from orgs);
set local role authenticated;
do $$ begin assert (select count(*)=0 from public."resolverArchivoV2"((select a from orgs),'p','privado')); end $$;
rollback;
