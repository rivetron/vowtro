create table settings (
  key text primary key,
  value jsonb not null
);

create table users (
  id uuid primary key default gen_random_uuid(),
  email text not null unique,
  name text not null,
  role text not null check (role in ('admin', 'approver', 'viewer')),
  password_hash text not null,
  disabled boolean not null default false,
  created_at timestamptz not null default now()
);

create table sessions (
  token_hash bytea primary key,
  user_id uuid not null references users on delete cascade,
  expires_at timestamptz not null
);

create table api_keys (
  id uuid primary key default gen_random_uuid(),
  name text not null,
  hint text not null,
  key_hash bytea not null unique,
  scopes text[] not null,
  created_at timestamptz not null default now(),
  last_used_at timestamptz,
  revoked_at timestamptz
);

create table purposes (
  id uuid primary key default gen_random_uuid(),
  key text not null unique,
  name text not null,
  description text not null default '',
  created_at timestamptz not null default now()
);

create table systems (
  id uuid primary key default gen_random_uuid(),
  name text not null,
  kind text not null check (kind in ('postgres', 'http', 'webhook', 'manual')),
  description text not null default '',
  identity text not null default 'email' check (identity in ('email', 'phone', 'external_id')),
  data_fields text[] not null default '{}',
  retention text not null default '',
  hold_reason text not null default '',
  allow_delete boolean not null default false,
  config_enc bytea,
  match_key_enc bytea not null,
  health text not null default 'unknown' check (health in ('unknown', 'ok', 'failing')),
  health_error text not null default '',
  checked_at timestamptz,
  archived_at timestamptz,
  created_at timestamptz not null default now()
);

create table system_purposes (
  system_id uuid not null references systems on delete cascade,
  purpose_id uuid not null references purposes on delete cascade,
  primary key (system_id, purpose_id)
);

create table system_links (
  from_id uuid not null references systems on delete cascade,
  to_id uuid not null references systems on delete cascade,
  primary key (from_id, to_id),
  check (from_id <> to_id)
);

create table map_suggestions (
  id uuid primary key default gen_random_uuid(),
  system_id uuid not null references systems on delete cascade,
  field text not null,
  reason text not null,
  status text not null default 'open' check (status in ('open', 'accepted', 'dismissed')),
  created_at timestamptz not null default now(),
  unique (system_id, field)
);

-- People are stored as keyed hashes plus a masked label, never as plain identifiers.
create table consents (
  id uuid primary key default gen_random_uuid(),
  subject_hashes bytea[] not null,
  subject_label text not null,
  purpose_id uuid not null references purposes,
  notice_version text not null default '',
  source text not null default '',
  granted_at timestamptz not null default now(),
  withdrawn_at timestamptz
);
create index consents_subject on consents using gin (subject_hashes);

create sequence request_ref_seq;
create table requests (
  id uuid primary key default gen_random_uuid(),
  ref text not null unique default 'VTO-' || lpad(nextval('request_ref_seq')::text, 5, '0'),
  kind text not null check (kind in ('withdrawal', 'erasure', 'access', 'correction', 'grievance')),
  status text not null check (status in
    ('received', 'working', 'awaiting_approval', 'deleting', 'monitoring', 'in_review', 'completed', 'closed')),
  source text not null,
  -- Encrypted while the request is open, then wiped.
  subject_enc bytea,
  message_enc bytea,
  subject_hashes bytea[] not null,
  subject_label text not null,
  purpose_ids uuid[] not null default '{}',
  round int not null default 1,
  verified_note text not null default '',
  verified_at timestamptz,
  due_at timestamptz not null,
  due_alerted boolean not null default false,
  outcome text not null default '',
  closed_at timestamptz,
  created_at timestamptz not null default now()
);
create index requests_subject on requests using gin (subject_hashes);
create index requests_status on requests (status, created_at desc);

create table tasks (
  id uuid primary key default gen_random_uuid(),
  request_id uuid not null references requests on delete cascade,
  system_id uuid not null references systems,
  round int not null,
  action text not null check (action in ('stop', 'preview', 'delete', 'recheck')),
  label text not null default '',
  status text not null default 'pending' check (status in
    ('pending', 'done', 'failed', 'needs_person', 'kept', 'cancelled')),
  found int,
  detail text not null default '',
  error text not null default '',
  run_at timestamptz not null default now(),
  finished_at timestamptz,
  created_at timestamptz not null default now(),
  unique (request_id, system_id, round, action, label)
);

-- Lets a restored backup be checked for deleted people without keeping who they were.
create table suppressions (
  system_id uuid not null references systems on delete cascade,
  match_hash bytea not null,
  request_id uuid not null references requests on delete cascade,
  created_at timestamptz not null default now(),
  primary key (system_id, match_hash)
);

create table evidence (
  seq bigint primary key,
  at timestamptz not null,
  request_id uuid references requests,
  actor text not null,
  type text not null,
  summary text not null,
  data text not null,
  prev_hash text not null,
  hash text not null
);
create index evidence_request on evidence (request_id, seq);

create function evidence_is_append_only() returns trigger language plpgsql as $$
begin
  raise exception 'evidence is append-only';
end $$;
create trigger evidence_no_change before update or delete on evidence
  for each row execute function evidence_is_append_only();
create trigger evidence_no_truncate before truncate on evidence
  for each statement execute function evidence_is_append_only();

create table jobs (
  id bigint generated always as identity primary key,
  kind text not null,
  payload jsonb not null default '{}',
  status text not null default 'queued' check (status in ('queued', 'done', 'failed')),
  run_at timestamptz not null default now(),
  attempts int not null default 0,
  locked_until timestamptz,
  lock_token uuid,
  last_error text not null default '',
  created_at timestamptz not null default now(),
  finished_at timestamptz
);
create index jobs_ready on jobs (run_at) where status = 'queued';

create table schedules (
  kind text primary key,
  next_run_at timestamptz not null default now()
);

create table vendors (
  id uuid primary key default gen_random_uuid(),
  name text not null,
  website text not null default '',
  data_shared text not null default '',
  purpose text not null default '',
  contract text not null default 'missing' check (contract in ('missing', 'requested', 'signed')),
  renews_on date,
  created_at timestamptz not null default now()
);

create table incidents (
  id uuid primary key default gen_random_uuid(),
  title text not null,
  description text not null default '',
  people_affected text not null default '',
  discovered_at timestamptz not null,
  board_informed_at timestamptz,
  board_detailed_at timestamptz,
  people_informed_at timestamptz,
  resolved_at timestamptz,
  created_at timestamptz not null default now()
);

create table flags (
  id uuid primary key default gen_random_uuid(),
  key text not null unique,
  description text not null default '',
  enabled boolean not null default false,
  rollout int not null default 100 check (rollout between 0 and 100),
  rules jsonb not null default '[]',
  updated_at timestamptz not null default now()
);

create table event_endpoints (
  id uuid primary key default gen_random_uuid(),
  url text not null,
  events text[] not null,
  secret_enc bytea not null,
  enabled boolean not null default true,
  last_status text not null default '',
  created_at timestamptz not null default now()
);

create table usage_events (
  id uuid primary key default gen_random_uuid(),
  at timestamptz not null default now(),
  name text not null,
  props jsonb not null default '{}',
  batch_id uuid,
  sent_at timestamptz
);
create index usage_events_unsent on usage_events (at) where sent_at is null;
create index usage_events_at on usage_events (at);
