-- After a withdrawal, each system is asked again whether use has stayed stopped.
alter table tasks drop constraint tasks_action_check;
alter table tasks add constraint tasks_action_check check (action in ('stop', 'preview', 'delete', 'recheck', 'recheck_use'));
