-- What a deletion would do, table by table. A look before approval leaves it in parts, the approval copies it to
-- approved, and a deletion that finds more than that stops, changes nothing and leaves what it saw in parts.
alter table tasks add column parts jsonb, add column approved jsonb;

-- An outside service signed that this entry of the evidence existed at this time.
create table evidence_stamps (
	seq bigint primary key,
	hash text not null,
	at timestamptz not null,
	signer text not null,
	trusted boolean not null,
	token bytea not null
);

-- For how many days a deleted person can still come back from this system's own backups.
alter table systems add column backup_days int check (backup_days between 1 and 3650);
-- What the database does by itself when Vowtro deletes there, such as taking other rows along.
alter table systems add column cautions text[] not null default '{}';
-- Whether Vowtro may look at a few rows of each table for personal data that a column's name does not give away.
alter table systems add column look_inside boolean not null default false, add column looked_inside_at timestamptz;

-- After a restore, the journal brings back deletions whose request the backup does not have.
alter table suppressions alter column request_id drop not null;

-- Tries to sign in and the like, counted for all copies of the web app together. The key is a keyed hash of an address
-- on the internet or an account. Losing these counts in a crash does no harm, so they need no log.
create unlogged table tries (
	name text not null,
	key_hash bytea not null,
	n int not null,
	resets_at timestamptz not null,
	primary key (name, key_hash)
);
