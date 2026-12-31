-- A company can run many databases and tools, so systems are grouped by the service or team that owns them.
alter table systems add column area text not null default '';
-- When Vowtro last read the system's column names.
alter table systems add column described_at timestamptz;
-- A suggestion is a field in a system, or a whole database found on the same server.
alter table map_suggestions add column kind text not null default 'field' check (kind in ('field', 'database'));
alter table map_suggestions drop constraint map_suggestions_system_id_field_key;
alter table map_suggestions add unique (system_id, kind, field);
