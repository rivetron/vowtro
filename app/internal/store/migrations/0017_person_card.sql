-- A panel can be about one customer. The platform's server says who that is, and the browser only gets a token for it.
alter table sessions add column person_enc bytea;
