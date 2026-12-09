begin;
insert into auth.users (id) values ('00000000-0000-4000-8000-000000000001'),('00000000-0000-4000-8000-000000000002'),('00000000-0000-4000-8000-000000000003');
select set_config('request.jwt.claim.sub','00000000-0000-4000-8000-000000000001',true);
create temporary table orgs as select public."crearOrganizacion"('Uno') a,public."crearOrganizacion"('Dos') b;
insert into identidad."perfilesUsuario" ("ID_usuario") values ('00000000-0000-4000-8000-000000000002'),('00000000-0000-4000-8000-000000000003');
insert into identidad."membresiasOrganizacion" ("ID_organizacion","ID_usuario","CD_rol") select a,'00000000-0000-4000-8000-000000000002','miembro' from orgs;
insert into public.proyectos ("ID_organizacion","ID_proyecto","DS_nombre","DS_programaCreacion","DS_programaModificacion") select a,'p','Proyecto','test','test' from orgs union all select b,'p','Otro','test','test' from orgs;
insert into public.areas ("ID_organizacion","ID_proyecto","ID_area","DS_nombre","NU_orden","DS_programaCreacion","DS_programaModificacion") select a,'p','a','Área',0,'test','test' from orgs union all select b,'p','a','Otra',0,'test','test' from orgs;
grant select on orgs to authenticated;
set local role authenticated;
select public."guardarcontextoArea"((select a from orgs),'p','a',null,'Contexto','Texto',1,true);
create temporary table items as select public."guardarreglasArea"(a,'p','a',null,'Regla','Texto',0,true) id from orgs;
do $$ begin
 assert (select count(*)=1 from public."listarcontextoArea"((select a from orgs),'p','a'));
 assert jsonb_array_length(public."catalogoCompartido"((select a from orgs)))=1;
 assert public."catalogoCompartido"((select a from orgs))::text not like '%chat%';
 assert (select count(*)=1 from public."listarreglasArea"((select a from orgs),'p','a'));
 assert (select count(*)=0 from public."listarreglasArea"((select b from orgs),'p','a'));
 begin perform * from public."reglasArea"; raise exception 'Tabla expuesta'; exception when insufficient_privilege then null; end;
end $$;
select set_config('request.jwt.claim.sub','00000000-0000-4000-8000-000000000002',true);
do $$ begin
 assert (select count(*)=1 from public."listarreglasArea"((select a from orgs),'p','a'));
 begin perform public."guardarreglasArea"((select a from orgs),'p','a',null,'x','x',0,true); raise exception 'Miembro pudo editar'; exception when insufficient_privilege then null; end;
 begin perform public."catalogoCompartido"((select b from orgs)); raise exception 'Acceso cruzado'; exception when insufficient_privilege then null; end;
end $$;
select set_config('request.jwt.claim.sub','00000000-0000-4000-8000-000000000003',true);
do $$ begin
 begin perform public."catalogoCompartido"((select a from orgs)); raise exception 'Acceso ajeno'; exception when insufficient_privilege then null; end;
end $$;
select set_config('request.jwt.claim.sub','00000000-0000-4000-8000-000000000001',true);
select public."guardarreglasArea"((select a from orgs),'p','a',(select id from items),'Regla','Texto',0,false);
reset role;
update public.areas set "BL_estado"=false where "ID_organizacion"=(select a from orgs);
set local role authenticated;
do $$ begin
 assert (select count(*)=0 from public."listarreglasArea"((select a from orgs),'p','a'));
 begin perform public."guardarcontextoArea"((select a from orgs),'p','a',null,'x','x',0,true); raise exception 'Área inactiva'; exception when raise_exception then if sqlerrm='Área inactiva' then raise; end if; end;
end $$;
reset role;
update public.areas set "BL_estado"=true where "ID_organizacion"=(select a from orgs);
update public.proyectos set "BL_estado"=false where "ID_organizacion"=(select a from orgs);
set local role authenticated;
do $$ begin assert public."catalogoCompartido"((select a from orgs))='[]'::jsonb; end $$;
reset role;
update public.proyectos set "BL_estado"=true where "ID_organizacion"=(select a from orgs);
set local role authenticated;
do $$ begin assert (select count(*)=0 from public."listarreglasArea"((select a from orgs),'p','a')); end $$;
reset role;
update public.organizaciones set "BL_estado"=false where "ID_organizacion"=(select a from orgs);
set local role authenticated;
do $$ begin
 begin perform public."catalogoCompartido"((select a from orgs)); raise exception 'Organización inactiva'; exception when insufficient_privilege then null; end;
end $$;
rollback;
