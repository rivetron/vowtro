-- An approved deletion waits before it starts, so that it can still be cancelled. This is set when it does start.
alter table tasks add column started_at timestamptz;

-- What would make a system faster to search. Its owner runs these statements, never Vowtro.
alter table systems add column advice text[] not null default '{}';
