-- Run only after p1-load has created the synthetic fixture in its disposable cluster.
\set ON_ERROR_STOP on
select current_database()='repet_p1_load' and current_user='repet_load'
  and current_setting('listen_addresses')='' as isolated \gset
\if :isolated
\else
\quit 1
\endif
begin read only;
set local statement_timeout='3s';
set local lock_timeout='500ms';
select id as student, organization_id as org from users where email='student-0@load.example.test' \gset
select id as chat from conversations where student_id=:'student' \gset
\echo message_page
explain (analyze, buffers, settings) select sequence from messages
  where conversation_id=:'chat' and organization_id=:'org' order by sequence desc limit 80;
\echo notifications
explain (analyze, buffers, settings) select id from notifications where organization_id=:'org'
  and user_id=:'student' order by created_at desc limit 80;
\echo attempt_history
explain (analyze, buffers, settings) select id from learning_attempts where student_id=:'student'
  order by started_at desc,id limit 50;
\echo analytics_answers
explain (analyze, buffers, settings) select count(*) from exercise_attempts where student_id=:'student'
  and created_at >= now()-interval '30 days';
\echo bank_search
explain (analyze, buffers, settings) select id from bank_exercises where organization_id=:'org'
  and search_vector @@ plainto_tsquery('russian','синтетика');
\echo catalog
explain (analyze, buffers, settings) select id from courses where organization_id=:'org'
  and status='published' order by created_at desc,id limit 30;
\echo sizes_and_maintenance
select relname, n_live_tup, n_dead_tup, pg_table_size(relid) as table_bytes,
  pg_indexes_size(relid) as index_bytes, autovacuum_count, autoanalyze_count
from pg_stat_user_tables where relname in ('courses','bank_exercises','learning_attempts','exercise_attempts','messages',
  'notifications','pdf_imports','auth_rate_limits') order by index_bytes desc;
\echo transaction_and_blocking_counters
select deadlocks, xact_commit, xact_rollback, blks_read, blks_hit, temp_files, temp_bytes
  from pg_stat_database where datname=current_database();
select count(*) filter (where cardinality(pg_blocking_pids(pid))>0) as blocked,
  count(*) filter (where now()-xact_start>interval '30s') as long_transactions
from pg_stat_activity where datname=current_database() and pid<>pg_backend_pid();
\echo index_scan_counts
select relname, indexrelname, idx_scan, pg_relation_size(indexrelid) as bytes
from pg_stat_user_indexes where relname in ('courses','bank_exercises','learning_attempts','exercise_attempts','messages','notifications')
order by relname, indexrelname;
select conrelid::regclass as relation, conname from pg_constraint where not convalidated order by 1,2;
rollback;
