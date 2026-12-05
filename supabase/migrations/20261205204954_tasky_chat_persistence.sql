-- Single private Tasky installation per Supabase project.
-- No client grants: the Express API is the only intended consumer.
create table public.tasky_chat_history (
  project_id text not null check (project_id ~ '^[A-Za-z0-9_-]{1,64}$'),
  area_id text not null check (area_id ~ '^[A-Za-z0-9_-]{1,64}$'),
  chat_id text not null check (chat_id ~ '^[A-Za-z0-9_-]{1,64}$'),
  entries jsonb not null default '[]'::jsonb check (jsonb_typeof(entries) = 'array'),
  summary jsonb check (jsonb_typeof(summary) = 'object'),
  primary key (project_id, area_id, chat_id)
);

alter table public.tasky_chat_history enable row level security;
revoke all on public.tasky_chat_history from public, anon, authenticated;
grant select, insert, update, delete on public.tasky_chat_history to service_role;

create function public.tasky_chat_read(p_project text, p_area text, p_chat text)
returns jsonb language sql stable security invoker set search_path = ''
as $$
  select coalesce((
    select jsonb_build_object('entries', h.entries, 'summary', h.summary)
    from public.tasky_chat_history h
    where h.project_id = p_project and h.area_id = p_area and h.chat_id = p_chat
  ), '{"entries":[],"summary":null}'::jsonb);
$$;

create function public.tasky_chat_append(p_project text, p_area text, p_chat text, p_entry jsonb)
returns void language sql security invoker set search_path = ''
as $$
  insert into public.tasky_chat_history as h (project_id, area_id, chat_id, entries)
  values (p_project, p_area, p_chat, jsonb_build_array(p_entry))
  on conflict (project_id, area_id, chat_id)
  do update set entries = h.entries || excluded.entries;
$$;

create function public.tasky_chat_truncate(p_project text, p_area text, p_chat text)
returns jsonb language plpgsql security invoker set search_path = ''
as $$
declare
  current_entries jsonb;
  last_position integer;
  removed_count integer;
begin
  select h.entries into current_entries from public.tasky_chat_history h
    where h.project_id = p_project and h.area_id = p_area and h.chat_id = p_chat
    for update;
  select max(position)::integer into last_position
    from jsonb_array_elements(current_entries) with ordinality e(entry, position)
    where entry->>'role' = 'user';
  if last_position is null then
    return '{"lastUser":null,"removed":0}'::jsonb;
  end if;

  removed_count := jsonb_array_length(current_entries) - last_position;
  if removed_count > 0 then
    update public.tasky_chat_history h
      set entries = (
        select jsonb_agg(entry order by position)
        from jsonb_array_elements(current_entries) with ordinality e(entry, position)
        where position <= last_position
      ),
      summary = null
      where h.project_id = p_project and h.area_id = p_area and h.chat_id = p_chat;
  end if;
  return jsonb_build_object('lastUser', current_entries -> (last_position - 1), 'removed', removed_count);
end;
$$;

create function public.tasky_chat_save_summary(p_project text, p_area text, p_chat text, p_summary jsonb)
returns void language sql security invoker set search_path = ''
as $$
  insert into public.tasky_chat_history (project_id, area_id, chat_id, summary)
  values (p_project, p_area, p_chat, p_summary)
  on conflict (project_id, area_id, chat_id) do update set summary = excluded.summary;
$$;

create function public.tasky_chat_list(p_project text, p_area text)
returns jsonb language sql stable security invoker set search_path = ''
as $$
  select coalesce(jsonb_agg(jsonb_build_object('chatId', h.chat_id, 'entries', files.entries)), '[]'::jsonb)
  from public.tasky_chat_history h
  cross join lateral (
    select jsonb_agg(entry order by position) as entries
    from jsonb_array_elements(h.entries) with ordinality e(entry, position)
    where entry ? 'file' or entry ? 'files'
  ) files
  where h.project_id = p_project and h.area_id = p_area and files.entries is not null;
$$;

create function public.tasky_chat_remove(p_project text, p_area text, p_chat text)
returns void language sql security invoker set search_path = ''
as $$
  delete from public.tasky_chat_history h
    where h.project_id = p_project and h.area_id = p_area
      and (p_chat is null or h.chat_id = p_chat);
$$;

create function public.tasky_chat_import(p_project text, p_area text, p_chat text, p_entries jsonb, p_summary jsonb)
returns text language plpgsql security invoker set search_path = ''
as $$
begin
  insert into public.tasky_chat_history (project_id, area_id, chat_id, entries, summary)
  values (p_project, p_area, p_chat, p_entries, p_summary)
  on conflict (project_id, area_id, chat_id) do nothing;
  if found then return 'imported'; end if;
  if exists (select 1 from public.tasky_chat_history h
    where h.project_id = p_project and h.area_id = p_area and h.chat_id = p_chat
      and h.entries = p_entries and h.summary is not distinct from p_summary) then
    return 'unchanged';
  end if;
  return 'conflict';
end;
$$;

revoke all on function
  public.tasky_chat_read(text, text, text), public.tasky_chat_append(text, text, text, jsonb),
  public.tasky_chat_truncate(text, text, text), public.tasky_chat_save_summary(text, text, text, jsonb),
  public.tasky_chat_list(text, text), public.tasky_chat_remove(text, text, text),
  public.tasky_chat_import(text, text, text, jsonb, jsonb)
from public, anon, authenticated;
grant execute on function
  public.tasky_chat_read(text, text, text), public.tasky_chat_append(text, text, text, jsonb),
  public.tasky_chat_truncate(text, text, text), public.tasky_chat_save_summary(text, text, text, jsonb),
  public.tasky_chat_list(text, text), public.tasky_chat_remove(text, text, text),
  public.tasky_chat_import(text, text, text, jsonb, jsonb)
to service_role;
