-- The exact words people read before they answered, once for each wording.
create table consent_wordings (
  hash bytea primary key,
  content jsonb not null,
  first_shown timestamptz not null default now()
);

-- How a consent came in, and how we know it was the person. Empty for consents from before.
alter table consents add column channel text not null default '';
alter table consents add column language text not null default '';
alter table consents add column confirmed text not null default '';
alter table consents add column wording bytea references consent_wordings;
-- When someone who agreed earlier was sent the privacy notice.
alter table consents add column notice_sent_at timestamptz;

-- People who said no, so that nobody asks them again.
create table refusals (
  id uuid primary key default gen_random_uuid(),
  subject_hashes bytea[] not null,
  purpose_id uuid not null references purposes,
  channel text not null,
  at timestamptz not null default now()
);
create index refusals_subject on refusals using gin (subject_hashes);

-- One message to one person: a question about consent, or a notice to someone who agreed earlier.
create table asks (
  id uuid primary key default gen_random_uuid(),
  kind text not null check (kind in ('consent', 'notice')),
  -- Encrypted while an answer is awaited, then wiped.
  subject_enc bytea,
  subject_hashes bytea[] not null,
  subject_label text not null,
  purpose_ids uuid[] not null,
  language text not null,
  status text not null default 'waiting' check (status in ('waiting', 'sent', 'reminded', 'answered', 'no_answer', 'failed')),
  asked_by text not null,
  created_at timestamptz not null default now(),
  finished_at timestamptz
);
create index asks_subject on asks using gin (subject_hashes);
create index asks_created on asks (created_at desc);

-- Meta can send the same message more than once. The content is wiped once it is handled.
create table whatsapp_messages (
  id text primary key,
  sealed bytea,
  at timestamptz not null default now()
);
