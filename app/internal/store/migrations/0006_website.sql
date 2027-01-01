-- What visitors chose in the cookie banner. The visitor is a random value made in their browser.
create table banner_choices (
  id uuid primary key default gen_random_uuid(),
  visitor text not null,
  action text not null check (action in ('accept', 'reject', 'choose')),
  allowed text[] not null,
  version int not null,
  site text not null,
  at timestamptz not null default now()
);
create index banner_choices_at on banner_choices (at desc);
comment on table banner_choices is 'Not the kind of cookies you were hoping for.';

-- Every published privacy notice, so that a consent can be matched to the words the person saw.
create table notices (
  version int generated always as identity primary key,
  sections jsonb not null,
  -- The text Vowtro wrote from the data map at that time. When it would write something else now, the notice is out of date.
  drafted jsonb not null,
  published_by text not null,
  published_at timestamptz not null default now()
);
