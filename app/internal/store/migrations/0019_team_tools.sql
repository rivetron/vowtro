-- An endpoint can also be a tool the team already works in, such as a Slack channel. Its address and keys are all in
-- secret_enc, and url only says which host it is.
alter table event_endpoints add column kind text not null default 'webhook', add column name text not null default '';
