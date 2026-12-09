-- Después de accesoPostgrest.mjs sobre la misma base sintética.
begin;
update identidad."plantillaInvitaciones" set "NR_vigencia"=interval '20 minutes';
update identidad."plantillaPermisosRol" set "BL_estado"=false where "CD_permiso"='consultarOrganizacion';
select set_config('request.jwt.claim.sub',(select id::text from auth.users limit 1),true);
create temporary table prueba as select public."crearOrganizacion"('Plantillas') as org;
do $$
declare n integer := (select org from prueba);
begin
  assert exists (select from identidad."reglasInvitacion" where "ID_organizacion"=n and "NR_vigencia"=interval '20 minutes');
  assert not exists (select from identidad."permisosRol" where "ID_organizacion"=n and "CD_permiso"='consultarOrganizacion');
  begin
    update identidad."titularesOrganizacion" set "BL_estado"=false where "ID_organizacion"=n;
    raise exception 'Se pudo retirar el titular activo';
  exception when foreign_key_violation then null;
  end;
end $$;
create temporary table antes as select o.* from public.organizaciones o join prueba on "ID_organizacion"=org;
update public.organizaciones set "BL_estado"=false,"DT_fechaCreacion"='2000-01-01',
  "DS_programaCreacion"='sobrescrito',"DS_programaModificacion"='pruebaArchivo' where "ID_organizacion"=(select org from prueba);
do $$ begin
  assert exists(select from antes a join public.organizaciones o using ("ID_organizacion")
    where o."DT_fechaCreacion"=a."DT_fechaCreacion" and o."DS_programaCreacion"=a."DS_programaCreacion"
      and o."DT_fechaModificacion">a."DT_fechaModificacion" and not o."BL_estado");
  assert exists(select from identidad."titularesOrganizacion" where "ID_organizacion"=(select org from prueba) and not "BL_estado");
end $$;
update identidad."membresiasOrganizacion" set "BL_estado"=false where "ID_organizacion"=(select org from prueba);
do $$ begin
  begin
    update public.organizaciones set "BL_estado"=true where "ID_organizacion"=(select org from prueba);
    raise exception 'Reactivación sin titular';
  exception when foreign_key_violation then null;
  end;
end $$;
rollback;
