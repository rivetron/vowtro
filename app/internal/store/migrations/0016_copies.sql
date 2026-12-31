-- People who ask to see their data get a copy of it. Each system adds its part, encrypted, until the request ends.
alter table tasks drop constraint tasks_action_check;
alter table tasks add constraint tasks_action_check check (action in ('stop', 'preview', 'delete', 'recheck', 'recheck_use', 'copy'));
alter table tasks add column copy_enc bytea;

-- The checked file waits here for the person, for a few days. The link to it is in their email, and the code is not.
create table person_files (
  request_id uuid primary key references requests on delete cascade,
  file_enc bytea not null,
  code_hash bytea not null,
  -- Wrong codes since the last right one.
  tries int not null default 0,
  expires_at timestamptz not null,
  opened_at timestamptz,
  created_at timestamptz not null default now()
);
