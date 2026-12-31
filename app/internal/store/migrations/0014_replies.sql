-- Whoever sends a request through the public form hears back by email, in the language they wrote in.
alter table requests add column language text not null default '';
-- When they confirmed, from their own inbox, that the request is theirs.
alter table requests add column confirmed_at timestamptz;
-- What the team wrote to them. Encrypted, and wiped with the rest when the request ends.
alter table requests add column answer_enc bytea;
-- True while they still have to hear that it is finished.
alter table requests add column tell boolean not null default false;
