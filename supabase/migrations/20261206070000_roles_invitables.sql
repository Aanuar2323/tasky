begin;
-- El modelo actual de roles solo tiene código. Se presenta también como nombre.
create function public."listarRolesInvitables"(org integer)
returns table ("CD_rol" text, "DS_nombre" text)
language sql volatile security definer set search_path='' as $$
 select r."CD_rol",r."CD_rol" from identidad."rolesOrganizacion" r
 where r."ID_organizacion"=org and r."BL_estado"
   and identidad."vigenciaAutorizada"(org,r."CD_rol",auth.uid()) is not null
 order by r."CD_rol";
$$;
revoke all on function public."listarRolesInvitables"(integer) from public,anon,authenticated,service_role;
grant execute on function public."listarRolesInvitables"(integer) to authenticated;
commit;
