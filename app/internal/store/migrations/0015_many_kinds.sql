-- The app knows every kind of system it can work with, and checks it when a system is saved.
alter table systems drop constraint systems_kind_check;
alter table systems add constraint systems_kind_check check (kind <> '');
