begin;
insert into auth.users(id) values ('00000000-0000-4000-8000-000000000001'),('00000000-0000-4000-8000-000000000002');
select set_config('request.jwt.claim.sub','00000000-0000-4000-8000-000000000001',true);
create temp table orgs as select public."crearOrganizacion"('Uno') a,public."crearOrganizacion"('Dos') b;
create temp table recurso as select a org,public."crearProyectoV2"(a,'P') proyecto from orgs;
alter table recurso add column area text, add column chat text, add column mensaje text;
update recurso set area=public."crearAreaV2"(org,proyecto,'A');
update recurso set chat=public."crearChatV2"(org,proyecto,area,'C');
update recurso set mensaje=(select "ID_mensaje" from public."anexarMensajeUsuarioV2"(org,proyecto,area,chat,'Sintético'));
grant select on recurso,orgs to authenticated;
set local role authenticated;
do $$ begin
 begin
  perform public."solicitarRespuestaV2"(org,proyecto,area,chat,mensaje) from recurso;
  raise exception 'Permiso concedido automáticamente';
 exception when insufficient_privilege then null; end;
end $$;
reset role;
insert into identidad."permisosRol" ("ID_organizacion","CD_rol","CD_permiso")
select a,'propietario','solicitarRespuestaAsistente' from orgs;
set local role authenticated;
create temp table ids as select public."solicitarRespuestaV2"(org,proyecto,area,chat,mensaje) id from recurso;
do $$ begin
 assert (select public."solicitarRespuestaV2"(org,proyecto,area,chat,mensaje)=(select id from ids) from recurso);
 begin
  perform public."solicitarRespuestaV2"((select b from orgs),proyecto,area,chat,mensaje) from recurso;
  raise exception 'Acceso cruzado';
 exception when insufficient_privilege or raise_exception then if sqlerrm='Acceso cruzado' then raise; end if; end;
 begin perform * from identidad."ejecucionesAsistente"; raise exception 'Tabla expuesta'; exception when insufficient_privilege then null; end;
end $$;
select set_config('request.jwt.claim.sub','00000000-0000-4000-8000-000000000002',true);
do $$ begin
 begin perform public."solicitarRespuestaV2"(org,proyecto,area,chat,mensaje) from recurso; raise exception 'Acceso ajeno';
 exception when insufficient_privilege or raise_exception then if sqlerrm='Acceso ajeno' then raise; end if; end;
end $$;
reset role;
update public.mensajes set "BL_estado"=false where "ID_organizacion"=(select org from recurso);
select set_config('request.jwt.claim.sub','00000000-0000-4000-8000-000000000001',true);
set local role authenticated;
do $$ begin
 begin perform public."solicitarRespuestaV2"(org,proyecto,area,chat,mensaje) from recurso; raise exception 'Mensaje inactivo aceptado';
 exception when raise_exception then if sqlerrm='Mensaje inactivo aceptado' then raise; end if; end;
end $$;
reset role;
update public.mensajes set "BL_estado"=true where "ID_organizacion"=(select org from recurso);
update identidad."ejecucionesAsistente" set "BL_estado"=false;
set local role authenticated;
do $$ begin
 begin perform public."solicitarRespuestaV2"(org,proyecto,area,chat,mensaje) from recurso; raise exception 'Ejecución reactivada';
 exception when raise_exception then if sqlerrm='Ejecución reactivada' then raise; end if; end;
end $$;
rollback;
