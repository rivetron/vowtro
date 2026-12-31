-- People can read the notice in the language they know, and the proof of a choice says which one they read.
alter table notices add column language text not null default 'en';
alter table notices add column translations jsonb not null default '{}';
alter table banner_choices add column language text not null default '';

-- The languages belonged to the consent page alone. Now every public page uses them.
insert into settings (key, value)
select 'languages', jsonb_build_object('own', 'en', 'on',
  case when value->'languages' @> '[{"code": "en"}]' then value->'languages' else (value->'languages') || '[{"code": "en"}]' end)
from settings where key = 'consent_page' and jsonb_array_length(coalesce(value->'languages', '[]')) > 0
on conflict (key) do nothing;
update settings set value = value - 'languages' where key = 'consent_page';
