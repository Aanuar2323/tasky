begin;
insert into auth.users(id) values ('00000000-0000-4000-8000-000000000001'),('00000000-0000-4000-8000-000000000002');
select set_config('request.jwt.claim.sub','00000000-0000-4000-8000-000000000001',true);
create temp table orgs as select public."crearOrganizacion"('Uno') a,public."crearOrganizacion"('Dos') b;
insert into identidad."perfilesUsuario" ("ID_usuario") values ('00000000-0000-4000-8000-000000000002');
insert into identidad."membresiasOrganizacion" ("ID_organizacion","ID_usuario","CD_rol") select a,'00000000-0000-4000-8000-000000000002','miembro' from orgs;
create temp table proyectos as select public."crearProyectoV2"(a,'P1') p1, public."crearProyectoV2"(b,'P2') p2 from orgs;
create temp table areas as select public."crearAreaV2"(a,p1,'A') id from orgs,proyectos;
create temp table chats as select public."crearChatV2"(a,p1,id,'C') id from orgs,proyectos,areas;
grant select on orgs,proyectos,areas,chats to authenticated;
set local role authenticated;
do $$ begin
 assert (select "NU_orden"=0 from public."anexarMensajeUsuarioV2"((select a from orgs),(select p1 from proyectos),(select id from areas),(select id from chats),'Hola'));
 begin perform public."anexarMensajeUsuarioV2"((select a from orgs),(select p1 from proyectos),(select id from areas),(select id from chats),repeat('x',65537)); raise exception 'Se admitió texto excesivo'; exception when invalid_parameter_value then null; end;
end $$;
select set_config('request.jwt.claim.sub','00000000-0000-4000-8000-000000000002',true);
do $$ begin
 begin perform public."crearProyectoV2"((select a from orgs),'Negado'); raise exception 'Miembro creó proyecto'; exception when insufficient_privilege then null; end;
 begin perform public."crearAreaV2"((select a from orgs),(select p1 from proyectos),'Negado'); raise exception 'Miembro creó área'; exception when insufficient_privilege then null; end;
 begin perform public."anexarMensajeUsuarioV2"((select a from orgs),(select p1 from proyectos),(select id from areas),(select id from chats),'Ajeno'); raise exception 'Se escribió chat ajeno'; exception when raise_exception then if sqlerrm='Se escribió chat ajeno' then raise; end if; end;
end $$;
reset role;
update public.areas set "BL_estado"=false where "ID_organizacion"=(select a from orgs);
set local role authenticated;
select set_config('request.jwt.claim.sub','00000000-0000-4000-8000-000000000001',true);
do $$ begin
 begin perform public."anexarMensajeUsuarioV2"((select a from orgs),(select p1 from proyectos),(select id from areas),(select id from chats),'Negado'); raise exception 'Área inactiva permitió escritura'; exception when insufficient_privilege then null; end;
end $$;
reset role;
do $$ begin assert (select "CD_rol"='usuario' from public.mensajes limit 1); end $$;
rollback;
