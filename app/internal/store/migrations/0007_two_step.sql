-- Two-step sign-in. The secret is encrypted, and it counts only once the person has entered a code from it.
alter table users add column totp_enc bytea;
alter table users add column two_step boolean not null default false;
-- The last code that was used, so that nobody can use it a second time.
alter table users add column totp_step bigint not null default 0;
alter table users add column recovery_hashes bytea[] not null default '{}';
