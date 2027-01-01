-- What GDPR asks to write down about each use of personal data.
alter table purposes add column legal_basis text not null default ''
  check (legal_basis in ('', 'consent', 'contract', 'legal_obligation', 'vital_interests', 'public_task', 'legitimate_interests'));
alter table purposes add column basis_note text not null default '';
alter table purposes add column people text not null default '';
alter table purposes add column assessment text not null default '' check (assessment in ('', 'not_needed', 'done'));
alter table purposes add column assessment_note text not null default '';

-- Where a vendor handles the data, what protects it there, and which purposes it works for.
alter table vendors add column country text not null default '' check (country ~ '^([A-Z]{2})?$');
alter table vendors add column safeguard text not null default ''
  check (safeguard in ('', 'adequacy', 'contract_clauses', 'binding_rules', 'other'));
alter table vendors add column purposes text[] not null default '{}';

alter table requests drop constraint requests_kind_check;
alter table requests add constraint requests_kind_check
  check (kind in ('withdrawal', 'erasure', 'access', 'correction', 'grievance', 'restriction', 'portability', 'objection'));
-- A deadline can be moved once, and the person has to be told why.
alter table requests add column extended_at timestamptz;
alter table requests add column extension_reason text not null default '';

alter table incidents add column risk text not null default '' check (risk in ('', 'unlikely', 'risk', 'high'));
alter table incidents add column risk_reason text not null default '';
alter table incidents add column risk_decided_at timestamptz;
alter table incidents add column authority_informed_at timestamptz;
alter table incidents add column late_reason text not null default '';
alter table incidents add column consequences text not null default '';
alter table incidents add column measures text not null default '';
alter table incidents add column due_alerted boolean not null default false;

-- What people said about each control. The latest row counts, and the others are its history.
create table control_reviews (
  id uuid primary key default gen_random_uuid(),
  control text not null,
  state text not null check (state in ('working', 'gap', 'not_used')),
  owner text not null default '',
  note text not null,
  link text not null default '',
  reviewed_by text not null,
  reviewed_at timestamptz not null default now()
);
create index control_reviews_control on control_reviews (control, reviewed_at desc);
comment on table control_reviews is 'Somebody looked. Here is who, and when.';

-- What Vowtro saw each time it checked a control by itself.
create table control_checks (
  id bigint generated always as identity primary key,
  control text not null,
  state text not null check (state in ('pass', 'fail', 'off')),
  detail text not null,
  checked_at timestamptz not null default now()
);
create index control_checks_control on control_checks (control, checked_at desc);
comment on table control_checks is 'Checked again. And again tomorrow.';
