begin;
-- Una revisión dada de baja no puede seguir protegiendo escrituras.
create or replace function identidad."revisarContextoArea"() returns trigger
language plpgsql security definer set search_path='' as $$
declare org integer; proyecto text; area text;
begin
 if tg_op='UPDATE' and (old."ID_organizacion",old."ID_proyecto",old."ID_area") is distinct from
   (new."ID_organizacion",new."ID_proyecto",new."ID_area") then
   raise exception 'El ámbito del contenido es inmutable';
 end if;
 if tg_op='DELETE' then org:=old."ID_organizacion"; proyecto:=old."ID_proyecto"; area:=old."ID_area";
 else org:=new."ID_organizacion"; proyecto:=new."ID_proyecto"; area:=new."ID_area"; end if;
 insert into identidad."versionesContextoArea" as v ("ID_organizacion","ID_proyecto","ID_area","ID_revision")
 values (org,proyecto,area,gen_random_uuid())
 on conflict ("ID_organizacion","ID_proyecto","ID_area") do update
 set "ID_revision"=excluded."ID_revision","DS_programaModificacion"='revisionContexto'
 where v."BL_estado";
 if not found then raise exception 'Revisión de contexto inactiva'; end if;
 if tg_op='DELETE' then return old; end if;
 return new;
end $$;
commit;
