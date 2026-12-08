alter table html_lessons add column protected_assessment boolean not null default false;
alter table html_lessons add constraint protected_html_source_is_private
    check (not protected_assessment or (status <> 'published' and published_version_id is null));

alter table html_conversions add column protected_assessment boolean not null default false;
create unique index html_protected_assessment_version_idx
    on html_conversions(html_version_id) where protected_assessment;

-- Older active exams may have navigated to theory through the learning API.
update learning_attempts la set player_step='exercise:'||ss.exercise_keys[1]::text
from study_sessions ss where ss.learning_attempt_id=la.id and ss.deadline_at is not null
and la.completed_at is null and la.player_step in ('theory','example');
