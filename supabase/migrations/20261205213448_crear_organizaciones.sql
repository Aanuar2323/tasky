create table public.organizaciones (
  "ID_organizacion" integer primary key,
  "DS_nombre" text not null,
  "BL_estado" boolean not null default true,
  "DT_fechaCreacion" timestamptz not null default transaction_timestamp(),
  "DS_programaCreacion" text not null,
  "DT_fechaModificacion" timestamptz not null default transaction_timestamp(),
  "DS_programaModificacion" text not null
);

alter table public.organizaciones enable row level security;
revoke all on table public.organizaciones from public, anon, authenticated, service_role;
grant select on table public.organizaciones to service_role;

insert into public.organizaciones (
  "ID_organizacion", "DS_nombre", "DS_programaCreacion", "DS_programaModificacion"
) values (1, 'Tasky', 'migracionTasky', 'migracionTasky');
