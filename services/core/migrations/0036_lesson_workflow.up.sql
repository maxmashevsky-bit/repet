alter table lessons
  add column actual_started_at timestamptz,
  add column actual_finished_at timestamptz,
  add column session_topic text not null default '' check (length(session_topic) <= 500),
  add column homework_sent_at timestamptz,
  add column homework_due_at timestamptz,
  add column workflow_revision integer not null default 0 check (workflow_revision >= 0),
  add constraint lesson_finish_check check (
    actual_finished_at is null or
    (actual_started_at is not null and actual_finished_at >= actual_started_at and status='completed')
  ),
  add constraint lesson_homework_check check (
    (homework_sent_at is null or actual_finished_at is not null) and
    (homework_due_at is null or (homework_sent_at is null and actual_finished_at is not null))
  );
create index lessons_topic_due_idx on lessons(actual_started_at)
  where actual_started_at is not null and actual_finished_at is null and session_topic='';
create index lessons_homework_due_idx on lessons(homework_due_at) where homework_due_at is not null;
