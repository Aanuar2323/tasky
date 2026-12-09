-- Ejecutar después de las migraciones de organizaciones e identidad en una BD sintética vacía.
begin;
insert into auth.users(id) values
 ('00000000-0000-4000-8000-000000000001'), ('00000000-0000-4000-8000-000000000002');
set local role authenticated;
set local request.jwt.claim.sub = '00000000-0000-4000-8000-000000000001';
do $$
declare nueva integer;
begin
  nueva := identidad."crearOrganizacion"('Organización de prueba');
  assert nueva > 1;
  assert exists (select from identidad."misPermisos"() where "ID_organizacion" = nueva and "CD_permiso" = 'consultarOrganizacion');
  begin
    update identidad."membresiasOrganizacion" set "CD_rol" = 'propietario';
    raise exception 'Escritura directa permitida';
  exception when insufficient_privilege then null;
  end;
end $$;
set local request.jwt.claim.sub = '00000000-0000-4000-8000-000000000002';
do $$ begin
  assert not exists (select from identidad."misPermisos"());
end $$;
reset role;
do $$ begin
  begin
    update identidad."membresiasOrganizacion" set "BL_estado" = false;
    raise exception 'Se pudo desactivar al titular';
  exception when foreign_key_violation then null;
  end;
end $$;
set local request.jwt.claim.sub = '00000000-0000-4000-8000-000000000001';
update identidad."permisosRol" set "BL_estado" = false;
set local role authenticated;
do $$ begin
  assert not exists (select from identidad."misPermisos"());
end $$;
reset role;
-- Comprobar cada padre con el mismo usuario de sesión.
insert into identidad."perfilesUsuario" ("ID_usuario") values ('00000000-0000-4000-8000-000000000002');
insert into identidad."membresiasOrganizacion" ("ID_organizacion","ID_usuario","CD_rol")
select "ID_organizacion",'00000000-0000-4000-8000-000000000002','miembro' from identidad."titularesOrganizacion";
insert into identidad."permisosRol" ("ID_organizacion","CD_rol","CD_permiso")
select "ID_organizacion",'miembro','consultarOrganizacion' from identidad."titularesOrganizacion";
set local request.jwt.claim.sub = '00000000-0000-4000-8000-000000000002';
do $$
declare sentencia text;
begin
  foreach sentencia in array array[
    'update identidad."perfilesUsuario" set "BL_estado" = false where "ID_usuario" = auth.uid()',
    'update identidad."membresiasOrganizacion" set "BL_estado" = false where "ID_usuario" = auth.uid()',
    'update identidad."rolesOrganizacion" set "BL_estado" = false where "CD_rol" = ''miembro''',
    'update identidad.permisos set "BL_estado" = false',
    'update public.organizaciones set "BL_estado" = false where "ID_organizacion" > 1'
  ] loop
    set local role authenticated;
    assert (select count(*) = 1 from identidad."misPermisos"());
    reset role;
    begin
      execute sentencia;
      set local role authenticated;
      assert not exists (select from identidad."misPermisos"());
      raise exception using errcode = 'Z0001'; -- Revertir esta baja sintética.
    exception when sqlstate 'Z0001' then null;
    end;
  end loop;
  begin
    insert into identidad."membresiasOrganizacion" ("ID_organizacion","ID_usuario","CD_rol")
    values (1,auth.uid(),'miembro');
    raise exception 'Se aceptó un rol de otra organización';
  exception when foreign_key_violation then null;
  end;
end $$;
set local role anon;
do $$ begin
  begin
    perform identidad."crearOrganizacion"('Anónima');
    raise exception 'Alta anónima permitida';
  exception when insufficient_privilege then null;
  end;
end $$;
rollback;
