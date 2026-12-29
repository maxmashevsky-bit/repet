-- Used only by the disposable load harness after its first completed study session.
begin;
do $$
begin
  if current_database() <> 'repet_p1_load' or current_user <> 'repet_load'
      or current_setting('listen_addresses') <> '' then
    raise exception 'history fixture requires the disposable load database';
  end if;
end $$;

create temporary table history_subject on commit drop as
select u.id as student_id, r.tutor_id, u.organization_id, c.id as conversation_id,
       ss.specification_id, ss.exercise_keys, ss.exercise_points, la.lesson_id, la.version_id
from users u
join relations r on r.student_id=u.id and r.organization_id=u.organization_id
join conversations c on c.relation_id=r.id
join study_sessions ss on ss.student_id=u.id
join learning_attempts la on la.id=ss.learning_attempt_id and la.completed_at is not null
where u.email='student-0@load.example.test'
order by ss.created_at desc limit 1;

insert into courses(organization_id, author_id, title, track, grade_min, grade_max,
                    difficulty, visibility, status, created_at)
select organization_id, tutor_id, 'Synthetic catalog course ' || n, 'school', 5, 11,
       1, 'linked_students', 'published', now() - n*interval '12 hours'
from history_subject cross join generate_series(1,600) n;

-- Append exercises to a fixture-specific published snapshot before sealing it.
with trusted_source as (
  select lv.course_id, lv.topic_id, ll.organization_id, ll.author_id
  from lesson_versions lv join learning_lessons ll on ll.id=lv.lesson_id
  join bank_exercises b on b.exercise_id in (select id from exercises where version_id=lv.id)
  order by b.created_at limit 1
), new_lesson as (
  insert into learning_lessons(organization_id, course_id, author_id, status)
  select organization_id, course_id, author_id, 'published' from trusted_source
  returning id, course_id
)
insert into lesson_versions(course_id, lesson_id, topic_id, number, title, content,
                            track, grade_min, grade_max, difficulty, published_at)
select l.course_id, l.id, src.topic_id, 1, 'Synthetic bank fixture', 'Synthetic',
       'school', 5, 11, 1, now()
from new_lesson l join trusted_source src on src.course_id=l.course_id;

with generated as (
  insert into exercises(version_id, kind, prompt, difficulty, position)
  select id, 'numeric', 'Вычислите синтетический пример ' || n, 1, n
  from lesson_versions cross join generate_series(1,600) n
  where title='Synthetic bank fixture'
  returning id, version_id, position
)
insert into bank_exercises(organization_id, author_id, exercise_id, grade, direction, topic,
                           exam_number, source, attribution, rights_status, license, search_text, created_at)
select l.organization_id,l.author_id,e.id,9,'oge','Синтетика',7,'Synthetic source','Synthetic',
       'own','Synthetic','синтетика',now()-e.position*interval '12 hours'
from generated e join lesson_versions v on v.id=e.version_id join learning_lessons l on l.id=v.lesson_id;

update lesson_versions set sealed=true where title='Synthetic bank fixture';
update learning_lessons l
set published_version_id=v.id,published_revision=1
from lesson_versions v
where v.lesson_id=l.id and v.title='Synthetic bank fixture';

with created as (
  insert into learning_attempts(lesson_id, version_id, student_id, number, started_at, completed_at, mode)
  select lesson_id,version_id,student_id,1000+n,now() - n*interval '12 hours',
         now() - n*interval '12 hours' + interval '30 minutes','exam'
  from history_subject cross join generate_series(1,600) n
  returning id, student_id, started_at
)
insert into study_sessions(specification_id, learning_attempt_id, student_id, exercise_keys,
                           exercise_points, seed, request_id, payload, created_at)
select h.specification_id, a.id, a.student_id, h.exercise_keys,h.exercise_points,
       'synthetic',gen_random_uuid(),'{}',a.started_at
from created a join history_subject h on h.student_id=a.student_id;

insert into messages(id,organization_id,conversation_id,author_id,body,idempotency_key,created_at)
select gen_random_uuid(),organization_id,conversation_id,tutor_id,'Synthetic chat history',
       gen_random_uuid()::text,now()-n*interval '12 hours'
from history_subject cross join generate_series(1,600) n;

commit;
analyze;
