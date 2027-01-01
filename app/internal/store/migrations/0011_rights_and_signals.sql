-- India's law lets people name someone who acts for them when they die or cannot do it themselves.
alter table requests drop constraint requests_kind_check;
alter table requests add constraint requests_kind_check
  check (kind in ('withdrawal', 'erasure', 'access', 'correction', 'grievance', 'nomination', 'restriction', 'portability', 'objection'));

-- Some browsers ask every website not to sell or share data (Global Privacy Control). The action "signal" means
-- that this took back marketing that the visitor had allowed before.
alter table banner_choices add column signal boolean not null default false;
alter table banner_choices drop constraint banner_choices_action_check;
alter table banner_choices add constraint banner_choices_action_check check (action in ('accept', 'reject', 'choose', 'signal'));

alter table incidents add column cert_in_informed_at timestamptz;
