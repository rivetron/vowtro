-- Single sign-on: people sign in with their company's own account, by OpenID Connect. They need no password here.
alter table users alter column password_hash drop not null;
-- Who they are at the provider, fixed at the first sign-in. An email address can go to someone else later.
alter table users add column sso_subject text unique;
alter table sessions add column sso boolean not null default false;
alter table sessions add column created_at timestamptz not null default now();
-- True until the person has entered Vowtro's own code. Such a session opens nothing.
alter table sessions add column waiting boolean not null default false;
