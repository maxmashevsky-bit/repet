alter table assignments drop constraint assignments_kind_check;
alter table assignments add constraint assignments_kind_check check (kind in ('text','material','file'));

create table homework_templates (
    id uuid primary key default gen_random_uuid(),
    organization_id uuid not null references organizations(id),
    tutor_id uuid not null references users(id) on delete cascade,
    revision integer not null check (revision > 0),
    in_library boolean not null default false,
    updated_at timestamptz not null default now()
);
create index homework_templates_owner on homework_templates(organization_id,tutor_id,updated_at desc);

create table homework_files (
    id uuid primary key default gen_random_uuid(),
    template_id uuid references homework_templates(id) on delete cascade,
    assignment_id uuid references assignments(id) on delete cascade,
    filename text not null,
    content_type text not null check (content_type in ('application/pdf','image/png','image/jpeg')),
    data bytea not null check (octet_length(data) between 1 and 5242880),
    check (num_nonnulls(template_id,assignment_id)=1)
);

create table homework_versions (
    template_id uuid not null references homework_templates(id) on delete cascade,
    revision integer not null check (revision > 0),
    document jsonb not null,
    settings jsonb not null default '{}',
    condition_id uuid references homework_files(id) on delete set null,
    created_at timestamptz not null default now(),
    primary key(template_id,revision)
);

create table file_homework (
    assignment_id uuid primary key references assignments(id) on delete cascade,
    template_id uuid not null,
    template_revision integer not null,
    request_id uuid not null,
    draft_revision integer not null default 0,
    draft jsonb not null default '{}',
    attempt integer not null default 0,
    foreign key(template_id,template_revision) references homework_versions(template_id,revision),
    unique(template_id,request_id,assignment_id)
);
create index file_homework_issue_request on file_homework(template_id,request_id);

create table homework_attempts (
    assignment_id uuid not null references file_homework(assignment_id) on delete cascade,
    number integer not null check(number > 0),
    request_id uuid not null,
    submission jsonb not null,
    test_result jsonb,
    report_draft jsonb,
    report_revision integer not null default 0,
    report jsonb,
    submitted_at timestamptz not null default now(),
    published_at timestamptz,
    primary key(assignment_id, number),
    unique(assignment_id,request_id)
);

alter table messages add column homework_attempt integer check(homework_attempt > 0);
create unique index messages_homework_event on messages(conversation_id,author_id,assignment_id,homework_attempt)
    where homework_attempt is not null;

alter table learning_telegram_events drop constraint learning_telegram_events_kind_check;
alter table learning_telegram_events add constraint learning_telegram_events_kind_check check (kind in (
 'assignment_assigned','assignment_due','assignment_overdue','assignment_submitted','assignment_revision','assignment_graded',
 'lesson_reminder','lesson_rescheduled','lesson_cancelled','family_payment_requested',
 'lesson_started','lesson_finished','balance_last','balance_empty','lesson_unpaid','payment_confirmed','payment_rejected','payment_due'
));
create index assignments_file_due on assignments(due_at,id)
    where kind='file' and status in ('assigned','revision');
