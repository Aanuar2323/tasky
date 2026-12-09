begin;
insert into auth.users(id) values ('00000000-0000-4000-8000-000000000001'),('00000000-0000-4000-8000-000000000002'),('00000000-0000-4000-8000-000000000003');
select set_config('request.jwt.claim.sub','00000000-0000-4000-8000-000000000001',true);
create temporary table orgs as select public."crearOrganizacion"('Uno') a,public."crearOrganizacion"('Dos') b;
insert into identidad."perfilesUsuario" ("ID_usuario") values ('00000000-0000-4000-8000-000000000002'),('00000000-0000-4000-8000-000000000003');
insert into identidad."membresiasOrganizacion" ("ID_organizacion","ID_usuario","CD_rol") select a,'00000000-0000-4000-8000-000000000002','miembro' from orgs;
insert into identidad."membresiasOrganizacion" ("ID_organizacion","ID_usuario","CD_rol") select a,'00000000-0000-4000-8000-000000000003','propietario' from orgs;
insert into public.proyectos ("ID_organizacion","ID_proyecto","DS_nombre","DS_programaCreacion","DS_programaModificacion") select a,'p','P','test','test' from orgs union all select b,'p','P','test','test' from orgs;
insert into public.areas ("ID_organizacion","ID_proyecto","ID_area","DS_nombre","NU_orden","DS_programaCreacion","DS_programaModificacion") select a,'p','a','A',0,'test','test' from orgs union all select b,'p','a','A',0,'test','test' from orgs;
insert into public.chats ("ID_organizacion","ID_proyecto","ID_area","ID_chat","DS_nombre","NU_orden","DS_programaCreacion","DS_programaModificacion") select a,'p','a','legacy','Legacy',0,'test','test' from orgs;
grant select on orgs to authenticated;
set local role authenticated;
create temporary table chat as select public."crearChatV2"(a,'p','a','Privado') id from orgs;
do $$ begin
 assert (select count(*)=1 from public."listarChatsV2"((select a from orgs),'p','a'));
 assert (select count(*)=0 from public."listarChatsV2"((select b from orgs),'p','a'));
 begin perform * from public."leerChatV2"((select a from orgs),'p','a','legacy'); raise exception 'Legacy visible'; exception when raise_exception then if sqlerrm='Legacy visible' then raise; end if; end;
end $$;
reset role;
insert into public.mensajes ("ID_organizacion","ID_proyecto","ID_area","ID_chat","ID_mensaje","NU_orden","CD_rol","DS_contenido","BL_estado","DS_programaCreacion","DS_programaModificacion")
select a,'p','a',id,'m1',1,'usuario','activo',true,'test','test' from orgs,chat union all select a,'p','a',id,'m2',2,'usuario','oculto',false,'test','test' from orgs,chat;
insert into public."resumenChat" ("ID_organizacion","ID_proyecto","ID_area","ID_chat","DS_contenido","BL_estado","DS_programaCreacion","DS_programaModificacion") select a,'p','a',id,'oculto',false,'test','test' from orgs,chat;
set local role authenticated;
do $$ begin
 assert (select count(*)=1 from public."mensajesChatV2"((select a from orgs),'p','a',(select id from chat)));
 assert (select count(*)=0 from public."resumenChatV2"((select a from orgs),'p','a',(select id from chat)));
end $$;
select set_config('request.jwt.claim.sub','00000000-0000-4000-8000-000000000002',true);
do $$ begin
 assert (select count(*)=0 from public."listarChatsV2"((select a from orgs),'p','a'));
 begin perform * from public."leerChatV2"((select a from orgs),'p','a',(select id from chat)); raise exception 'Chat ajeno visible'; exception when raise_exception then if sqlerrm='Chat ajeno visible' then raise; end if; end;
end $$;
select set_config('request.jwt.claim.sub','00000000-0000-4000-8000-000000000003',true);
do $$ begin
 assert (select count(*)=0 from public."listarChatsV2"((select a from orgs),'p','a'));
 begin perform public."archivarChatV2"((select a from orgs),'p','a',(select id from chat)); raise exception 'Admin archivó chat ajeno'; exception when raise_exception then if sqlerrm='Admin archivó chat ajeno' then raise; end if; end;
end $$;
reset role;
update identidad."propietariosChat" set "BL_estado"=false where "ID_organizacion"=(select a from orgs);
select set_config('request.jwt.claim.sub','00000000-0000-4000-8000-000000000001',true);
set local role authenticated;
do $$ begin assert (select count(*)=0 from public."listarChatsV2"((select a from orgs),'p','a')); end $$;
reset role;
update identidad."propietariosChat" set "BL_estado"=true where "ID_organizacion"=(select a from orgs);
update public.areas set "BL_estado"=false where "ID_organizacion"=(select a from orgs);
select set_config('request.jwt.claim.sub','00000000-0000-4000-8000-000000000001',true);
set local role authenticated;
do $$ begin
 begin perform * from public."leerChatV2"((select a from orgs),'p','a',(select id from chat)); raise exception 'Área inactiva visible'; exception when insufficient_privilege then null; end;
end $$;
reset role;
update public.areas set "BL_estado"=true where "ID_organizacion"=(select a from orgs);
set local role authenticated;
select public."archivarChatV2"((select a from orgs),'p','a',(select id from chat));
do $$ begin assert (select count(*)=0 from public."listarChatsV2"((select a from orgs),'p','a')); end $$;
rollback;
