begin;
insert into auth.users(id) values ('00000000-0000-4000-8000-000000000001'),('00000000-0000-4000-8000-000000000002');
set local role authenticated;
select set_config('request.jwt.claim.sub','00000000-0000-4000-8000-000000000001',true);
do $$ begin
 assert (select count(*)=0 from public."misOrganizaciones"());
 begin perform public."catalogoCompartido"(1); raise exception 'Histórico visible'; exception when insufficient_privilege then null; end;
end $$;
create temp table nueva as select public."crearOrganizacion"('Nueva sintética') org;
do $$ begin
 assert (select org<>1 from nueva);
 assert (select public."catalogoCompartido"(org)='[]'::jsonb from nueva);
end $$;
reset role;
-- Admin sintético explícito, solo dentro del ensayo y nunca atribuido como dueño del chat.
insert into identidad."perfilesUsuario" ("ID_usuario") values ('00000000-0000-4000-8000-000000000002');
insert into identidad."rolesOrganizacion" ("ID_organizacion","CD_rol") values (1,'administrador');
insert into identidad."permisosRol" ("ID_organizacion","CD_rol","CD_permiso") values (1,'administrador','usarChatPrivado'),(1,'administrador','consultarCatalogoCompartido');
insert into identidad."membresiasOrganizacion" ("ID_organizacion","ID_usuario","CD_rol") values (1,'00000000-0000-4000-8000-000000000002','administrador');
set local role authenticated;
select set_config('request.jwt.claim.sub','00000000-0000-4000-8000-000000000002',true);
do $$ begin
 assert (select count(*)=0 from public."listarChatsV2"(1,'p','a'));
 assert (select count(*)=0 from public."resolverArchivoV2"(1,'p','adjunto'));
 begin perform * from public."leerChatV2"(1,'p','a','c'); raise exception 'Chat histórico accesible';
 exception when raise_exception then if sqlerrm='Chat histórico accesible' then raise; end if; end;
end $$;
rollback;
