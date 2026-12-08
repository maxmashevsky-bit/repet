alter table password_reset_tokens drop constraint password_reset_tokens_user_id_key;
create index password_reset_tokens_user_created_idx on password_reset_tokens(user_id, created_at desc);

create table auth_rate_limits (
  scope text not null check (length(scope) between 1 and 100),
  subject_hash text not null check (length(subject_hash) = 64),
  attempts integer not null check (attempts > 0),
  reset_at timestamptz not null,
  primary key (scope, subject_hash)
);
create index auth_rate_limits_expiry_idx on auth_rate_limits(reset_at);
