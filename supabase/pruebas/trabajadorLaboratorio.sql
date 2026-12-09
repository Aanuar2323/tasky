begin;
insert into auth.users(id) values ('00000000-0000-4000-8000-000000000001');
select set_config('request.jwt.claim.sub','00000000-0000-4000-8000-000000000001',true);
create temp table recurso as select public."crearOrganizacion"('Uno') org;
alter table recurso add column proyecto text, add column area text, add column chat text, add column mensaje text, add column ejecucion uuid;
update recurso set proyecto=public."crearProyectoV2"(org,'P');
update recurso set area=public."crearAreaV2"(org,proyecto,'A');
update recurso set chat=public."crearChatV2"(org,proyecto,area,'C');
update recurso set mensaje=(select "ID_mensaje" from public."anexarMensajeUsuarioV2"(org,proyecto,area,chat,'Visible'));
insert into identidad."permisosRol" ("ID_organizacion","CD_rol","CD_permiso") select org,'propietario','solicitarRespuestaAsistente' from recurso;
update recurso set ejecucion=public."solicitarRespuestaV2"(org,proyecto,area,chat,mensaje);
select public."guardarreglasArea"(org,proyecto,area,null,'R','Regla',0,true) from recurso;
select public."guardarcontextoArea"(org,proyecto,area,null,'C','Contexto',0,true) from recurso;
-- Un chat distinto en el mismo ámbito tampoco entra en el historial.
create temp table otroChat as select org,proyecto,area,public."crearChatV2"(org,proyecto,area,'Otro chat') chat from recurso;
select public."anexarMensajeUsuarioV2"(org,proyecto,area,chat,'Mensaje otro chat') from otroChat;
-- Una segunda área en el mismo proyecto conserva su propio contenido.
create temp table otraArea as select org,proyecto,public."crearAreaV2"(org,proyecto,'Otra área') area from recurso;
select public."guardarcontextoArea"(org,proyecto,area,null,'Otra área','Contexto de otra área',0,true) from otraArea;
-- Datos de otro chat y otra organización no pueden entrar en la captura.
create temp table otro as select public."crearOrganizacion"('Otro') org;
alter table otro add column proyecto text,add column area text,add column chat text;
update otro set proyecto=public."crearProyectoV2"(org,'Otro');
update otro set area=public."crearAreaV2"(org,proyecto,'Otro');
update otro set chat=public."crearChatV2"(org,proyecto,area,'Otro');
select public."guardarreglasArea"(org,proyecto,area,null,'Fuera','Regla ajena',0,true) from otro;
select public."anexarMensajeUsuarioV2"(org,proyecto,area,chat,'Mensaje ajeno') from otro;
do $$
declare antes uuid; despues uuid;
begin
 select v."ID_revision" into antes from identidad."versionesContextoArea" v join recurso r
 on (v."ID_organizacion",v."ID_proyecto",v."ID_area")=(r.org,r.proyecto,r.area);
 update public."reglasArea" set "DS_contenido"='Editada' where "DS_nombre"='R';
 select v."ID_revision" into despues from identidad."versionesContextoArea" v join recurso r
 on (v."ID_organizacion",v."ID_proyecto",v."ID_area")=(r.org,r.proyecto,r.area);
 assert antes<>despues;
 update public."reglasArea" set "DS_contenido"='Regla' where "DS_nombre"='R';
end $$;
grant select on recurso to tasky_trabajador_laboratorio;
set local role tasky_trabajador_laboratorio;
create temp table concesion as select * from identidad."reclamarEjecucionLaboratorio"();
do $$ declare resultado jsonb;
begin
 assert (select count(*)=0 from identidad."reclamarEjecucionLaboratorio"());
 resultado:=(select identidad."prepararEjecucionLaboratorio"("ID_organizacion","ID_ejecucion","ID_concesion") from concesion);
 assert resultado->'reglas' @> '[{"contenido":"Regla"}]'::jsonb;
 assert resultado->'contexto' @> '[{"contenido":"Contexto"}]'::jsonb;
 assert resultado->'mensajes' @> '[{"rol":"usuario","contenido":"Visible"}]'::jsonb;
 assert resultado::text not like '%ajena%' and resultado::text not like '%ajeno%' and resultado::text not like '%otro chat%' and resultado::text not like '%otra área%';
 begin perform * from identidad."ejecucionesAsistente"; raise exception 'Acceso directo'; exception when insufficient_privilege then null; end;
 begin perform identidad."prepararEjecucionLaboratorio"("ID_organizacion","ID_ejecucion",gen_random_uuid()) from concesion; raise exception 'Concesión falsa'; exception when raise_exception then if sqlerrm='Concesión falsa' then raise; end if; end;
end $$;
reset role;
insert into public."reglasArea" ("ID_organizacion","ID_proyecto","ID_area","DS_nombre","DS_contenido","NU_orden")
select org,proyecto,area,'Exceso',repeat('x',262145),1 from recurso;
set local role tasky_trabajador_laboratorio;
do $$ begin
 begin perform identidad."prepararEjecucionLaboratorio"("ID_organizacion","ID_ejecucion","ID_concesion") from concesion;
 raise exception 'Tamaño excesivo admitido'; exception when raise_exception then if sqlerrm='Tamaño excesivo admitido' then raise; end if; end;
end $$;
reset role;
update public."reglasArea" set "BL_estado"=false where "DS_nombre"='Exceso';
insert into public."contextoArea" ("ID_organizacion","ID_proyecto","ID_area","DS_nombre","DS_contenido","NU_orden")
select org,proyecto,area,'Exceso filas','',n from recurso,generate_series(1,101) n;
set local role tasky_trabajador_laboratorio;
do $$ begin
 begin perform identidad."prepararEjecucionLaboratorio"("ID_organizacion","ID_ejecucion","ID_concesion") from concesion;
 raise exception 'Filas excesivas admitidas'; exception when raise_exception then if sqlerrm='Filas excesivas admitidas' then raise; end if; end;
end $$;
reset role;
update public."contextoArea" set "BL_estado"=false where "DS_nombre"='Exceso filas';
update identidad."permisosRol" set "BL_estado"=false where "CD_permiso"='solicitarRespuestaAsistente';
set local role tasky_trabajador_laboratorio;
do $$ begin
 begin perform identidad."prepararEjecucionLaboratorio"("ID_organizacion","ID_ejecucion","ID_concesion") from concesion; raise exception 'Revocación ignorada'; exception when raise_exception then if sqlerrm='Revocación ignorada' then raise; end if; end;
end $$;
reset role;
update identidad."permisosRol" set "BL_estado"=true where "CD_permiso"='solicitarRespuestaAsistente';
update identidad."concesionesAsistente" set "DT_vencimiento"=clock_timestamp()-interval '1 second';
set local role tasky_trabajador_laboratorio;
do $$ declare nueva record;
begin
 select * into nueva from identidad."reclamarEjecucionLaboratorio"();
 assert nueva."NU_intento"=2;
 assert nueva."ID_concesion"<>(select "ID_concesion" from concesion);
 begin perform identidad."prepararEjecucionLaboratorio"("ID_organizacion","ID_ejecucion","ID_concesion") from concesion; raise exception 'Concesión obsoleta aceptada'; exception when raise_exception then if sqlerrm='Concesión obsoleta aceptada' then raise; end if; end;
end $$;
reset role;
do $$ begin
 assert not has_table_privilege('tasky_trabajador_laboratorio','identidad."ejecucionesAsistente"','SELECT');
 assert not has_function_privilege('authenticated','identidad."reclamarEjecucionLaboratorio"()','EXECUTE');
 assert not has_function_privilege('anon','identidad."prepararEjecucionLaboratorio"(integer,uuid,uuid)','EXECUTE');
 assert not has_function_privilege('authenticated','identidad."revisarContextoArea"()','EXECUTE');
 assert not has_table_privilege('authenticated','identidad."versionesContextoArea"','SELECT');
 assert not has_table_privilege('tasky_trabajador_laboratorio','identidad."versionesContextoArea"','SELECT');
 assert not has_function_privilege('authenticated','identidad."prepararEjecucionLaboratorio"(integer,uuid,uuid)','EXECUTE');
 assert not (select rolcanlogin from pg_roles where rolname='tasky_trabajador_laboratorio');
end $$;
rollback;
