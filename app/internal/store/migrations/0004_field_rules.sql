-- Fields that someone chose to keep when a person is deleted, each with the reason.
-- What happens to every other field is in the system's own settings.
alter table systems add column kept_fields jsonb not null default '{}';
-- The column that probably holds the person's key, for a table no rule covers yet.
alter table map_suggestions add column link_column text not null default '';
