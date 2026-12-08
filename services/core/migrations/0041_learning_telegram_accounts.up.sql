create table learning_telegram_connections (
  account_id uuid primary key references users(id) on delete cascade,
  telegram_user_id bigint not null unique check (telegram_user_id > 0),
  chat_id bigint not null unique check (chat_id = telegram_user_id),
  connected_at timestamptz not null default clock_timestamp(),
  unavailable_at timestamptz
);

create table learning_telegram_preferences (
  account_id uuid primary key references users(id) on delete cascade,
  assignments boolean not null default true,
  reviews boolean not null default true,
  lessons boolean not null default true
);

create table learning_telegram_link_requests (
  id uuid primary key default gen_random_uuid(),
  account_id uuid not null references users(id) on delete cascade,
  code_hash text not null unique,
  expires_at timestamptz not null,
  state text not null default 'pending' check (state in ('pending', 'reserved', 'consumed', 'cancelled')),
  telegram_user_id bigint,
  chat_id bigint,
  display_name text,
  check ((state in ('reserved', 'consumed')) = (telegram_user_id is not null and chat_id is not null)),
  check ((telegram_user_id is null) = (chat_id is null)),
  check (telegram_user_id > 0 and chat_id = telegram_user_id),
  check ((state = 'reserved') = (display_name is not null)),
  check (char_length(display_name) between 1 and 128)
);

create unique index learning_telegram_link_requests_open_idx on learning_telegram_link_requests(account_id)
  where state in ('pending', 'reserved');
create index learning_telegram_link_requests_expiry_idx on learning_telegram_link_requests(expires_at);
create index learning_telegram_link_requests_account_idx on learning_telegram_link_requests(account_id);
