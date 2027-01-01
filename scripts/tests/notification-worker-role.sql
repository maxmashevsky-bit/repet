-- Isolated browser database only. The worker must pass the same runtime
-- privilege check used by a separately launched process outside the test.
do $$ begin
  if current_database() <> 'repet_e2e_ci_telegram' then
    raise exception 'expected disposable Telegram database';
  end if;
  if not exists (select from pg_roles where rolname='repet_ci_notifications') then
    create role repet_ci_notifications login nosuperuser nocreatedb nocreaterole noinherit
      noreplication nobypassrls;
  end if;
end $$;

\getenv worker_password REPET_FIXTURE_WORKER_PASSWORD
alter role repet_ci_notifications password :'worker_password';

grant usage on schema public to repet_ci_notifications;
grant select on all tables in schema public to repet_ci_notifications;
grant insert,update,delete on learning_telegram_events,learning_telegram_deliveries,learning_telegram_cooldown,
  learning_vk_deliveries,learning_vk_cooldown,notifications to repet_ci_notifications;
grant update (unavailable_at) on learning_telegram_connections,learning_vk_connections to repet_ci_notifications;
grant usage,select on all sequences in schema public to repet_ci_notifications;
grant delete on learning_telegram_link_requests,learning_vk_link_requests,telegram_receipt_drafts to repet_ci_notifications;
grant update (id) on learning_telegram_link_requests,learning_vk_link_requests,telegram_receipt_drafts to repet_ci_notifications;
