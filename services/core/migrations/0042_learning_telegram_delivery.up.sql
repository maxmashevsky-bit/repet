create table learning_telegram_events (
    id bigint generated always as identity primary key,
    kind text not null check (kind in (
        'assignment_assigned', 'assignment_due', 'assignment_submitted', 'assignment_revision', 'assignment_graded',
        'lesson_reminder', 'lesson_rescheduled', 'lesson_cancelled'
    )),
    entity_id uuid not null,
    version bigint not null,
    timing text generated always as (case kind
        when 'assignment_due' then 'homework'
        when 'lesson_reminder' then 'lesson'
        else 'immediate'
    end) stored,
    -- Deadline/start for reminders. The worker applies the configured lead time at claim.
    scheduled_for timestamptz not null,
    occurred_at timestamptz not null default statement_timestamp(),
    expanded_at timestamptz,
    unique(kind, entity_id, version)
);

create index learning_telegram_events_due on learning_telegram_events(timing, scheduled_for, id) where expanded_at is null;
create index learning_telegram_events_expired on learning_telegram_events(scheduled_for, id) where expanded_at is null;
create index learning_telegram_events_expanded on learning_telegram_events(expanded_at, id) where expanded_at is not null;

create table learning_telegram_deliveries (
    id bigint generated always as identity primary key,
    event_id bigint not null references learning_telegram_events(id),
    recipient_id uuid not null references users(id) on delete cascade,
    connected_at timestamptz not null,
    scheduled_for timestamptz not null,
    available_at timestamptz not null default statement_timestamp(),
    state text not null default 'queued' check (state in ('queued', 'leased', 'sent', 'skipped', 'failed')),
    attempt integer not null default 0 check (attempt >= 0),
    finished_at timestamptz,
    outcome text,
    unique(event_id, recipient_id)
);

create index learning_telegram_deliveries_due on learning_telegram_deliveries(available_at, id) where state in ('queued', 'leased');
create index learning_telegram_deliveries_finished on learning_telegram_deliveries(finished_at, id) where finished_at is not null;
create index learning_telegram_deliveries_recipient on learning_telegram_deliveries(recipient_id);

create table learning_telegram_cooldown (
    singleton boolean primary key default true check (singleton),
    blocked_until timestamptz not null default '-infinity'
);
insert into learning_telegram_cooldown default values;

create index guardian_active_student on guardian_links(organization_id, student_id, guardian_id) where status='active';

alter table assignments add column learning_telegram_version bigint not null default 1;
alter table lessons add column learning_telegram_version bigint not null default 1;

create function enqueue_learning_telegram_assignment() returns trigger language plpgsql as $$
declare
    event_kind text;
begin
    if tg_op = 'UPDATE' then
        if (new.status, new.due_at) is not distinct from (old.status, old.due_at) then
            return new;
        end if;
        new.learning_telegram_version := old.learning_telegram_version + 1;
        update learning_telegram_events set expanded_at = statement_timestamp()
        where kind='assignment_due' and entity_id=new.id and expanded_at is null;
        if new.status is distinct from old.status then
            event_kind := case new.status
                when 'assigned' then 'assignment_assigned'
                when 'submitted' then 'assignment_submitted'
                when 'revision' then 'assignment_revision'
                when 'done' then 'assignment_graded'
            end;
        end if;
    elsif new.status='assigned' then
        event_kind := 'assignment_assigned';
    end if;

    if event_kind is not null then
        insert into learning_telegram_events(kind, entity_id, version, scheduled_for)
        values(event_kind, new.id, new.learning_telegram_version, statement_timestamp()) on conflict do nothing;
    end if;
    if new.status in ('assigned', 'revision') and new.due_at > statement_timestamp() then
        insert into learning_telegram_events(kind, entity_id, version, scheduled_for)
        values('assignment_due', new.id, new.learning_telegram_version, new.due_at) on conflict do nothing;
    end if;
    return new;
end $$;

create trigger assignments_learning_telegram before insert or update of status, due_at on assignments
for each row execute function enqueue_learning_telegram_assignment();

create function enqueue_learning_telegram_lesson() returns trigger language plpgsql as $$
declare
    event_kind text;
begin
    if tg_op = 'UPDATE' then
        if (new.status, new.starts_at, new.ends_at, new.actual_started_at)
            is not distinct from (old.status, old.starts_at, old.ends_at, old.actual_started_at) then
            return new;
        end if;
        new.learning_telegram_version := old.learning_telegram_version + 1;
        update learning_telegram_events set expanded_at = statement_timestamp()
        where kind='lesson_reminder' and entity_id=new.id and expanded_at is null;

        if new.status='cancelled' and old.status<>'cancelled' then
            event_kind := 'lesson_cancelled';
        elsif new.status='scheduled' and (new.starts_at, new.ends_at) is distinct from (old.starts_at, old.ends_at) then
            event_kind := 'lesson_rescheduled';
        end if;
    end if;

    if event_kind is not null then
        insert into learning_telegram_events(kind, entity_id, version, scheduled_for)
        values(event_kind, new.id, new.learning_telegram_version, statement_timestamp()) on conflict do nothing;
    end if;
    if new.status='scheduled' and new.actual_started_at is null and new.starts_at > statement_timestamp() then
        insert into learning_telegram_events(kind, entity_id, version, scheduled_for)
        values('lesson_reminder', new.id, new.learning_telegram_version, new.starts_at) on conflict do nothing;
    end if;
    return new;
end $$;

create trigger lessons_learning_telegram before insert or update of status, starts_at, ends_at, actual_started_at on lessons
for each row execute function enqueue_learning_telegram_lesson();

-- Existing future work can be reminded once. Historical changes are only sent after an explicit new event.
insert into learning_telegram_events(kind, entity_id, version, scheduled_for)
select 'assignment_due', id, learning_telegram_version, due_at from assignments
where status in ('assigned', 'revision') and due_at > statement_timestamp();

insert into learning_telegram_events(kind, entity_id, version, scheduled_for)
select 'lesson_reminder', id, learning_telegram_version, starts_at from lessons
where status='scheduled' and actual_started_at is null and starts_at > statement_timestamp();
