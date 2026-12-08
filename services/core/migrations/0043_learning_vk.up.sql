create table learning_vk_connections (
    account_id uuid primary key references users(id) on delete cascade,
    vk_user_id bigint not null unique check (vk_user_id > 0),
    chat_id bigint not null unique check (chat_id = vk_user_id),
    connected_at timestamptz not null default clock_timestamp(),
    unavailable_at timestamptz
);

create table learning_vk_preferences (
    account_id uuid primary key references users(id) on delete cascade,
    assignments boolean not null default true,
    reviews boolean not null default true,
    lessons boolean not null default true
);

create table learning_vk_link_requests (
    id uuid primary key default gen_random_uuid(),
    account_id uuid not null references users(id) on delete cascade,
    code_hash text not null unique,
    expires_at timestamptz not null,
    state text not null default 'pending' check (state in ('pending', 'reserved', 'consumed', 'cancelled')),
    vk_user_id bigint,
    chat_id bigint,
    display_name text,
    check ((state in ('reserved', 'consumed')) = (vk_user_id is not null and chat_id is not null)),
    check ((vk_user_id is null) = (chat_id is null)),
    check (vk_user_id > 0 and chat_id = vk_user_id),
    check ((state = 'reserved') = (display_name is not null)),
    check (char_length(display_name) between 1 and 128)
);

create unique index learning_vk_link_requests_open on learning_vk_link_requests(account_id)
    where state in ('pending', 'reserved');
create index learning_vk_link_requests_expiry on learning_vk_link_requests(expires_at);
create index learning_vk_link_requests_account on learning_vk_link_requests(account_id);

alter table learning_telegram_events add column vk_expanded_at timestamptz;
create index learning_vk_events_due on learning_telegram_events(timing, scheduled_for, id) where vk_expanded_at is null;

create table learning_vk_deliveries (
    id bigint generated always as identity primary key,
    -- The shared event is also pruned by API versions that precede VK support.
    event_id bigint not null references learning_telegram_events(id) on delete cascade,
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

create index learning_vk_deliveries_due on learning_vk_deliveries(available_at, id) where state in ('queued', 'leased');
create index learning_vk_deliveries_finished on learning_vk_deliveries(finished_at, id) where finished_at is not null;
create index learning_vk_deliveries_recipient on learning_vk_deliveries(recipient_id);

create table learning_vk_cooldown (
    singleton boolean primary key default true check (singleton),
    blocked_until timestamptz not null default '-infinity'
);
insert into learning_vk_cooldown default values;
