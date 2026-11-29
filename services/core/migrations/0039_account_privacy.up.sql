create table account_policy_consents (
  user_id uuid not null references users(id) on delete cascade,
  terms_version text not null,
  privacy_version text not null,
  accepted_at timestamptz not null default clock_timestamp(),
  primary key(user_id, terms_version, privacy_version)
);

create table account_deletion_requests (
  user_id uuid primary key references users(id) on delete cascade,
  requested_at timestamptz not null default clock_timestamp()
);
