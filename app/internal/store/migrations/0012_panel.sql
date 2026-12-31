-- The panel shows Vowtro inside the customer's own platform. Its sessions are opened with an API key, which stands
-- for that platform. They only let people look, until the person confirms with a code of their own.
alter table sessions add column key_id uuid references api_keys on delete cascade;
alter table sessions add column confirmed boolean not null default false;
