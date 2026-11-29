create table tutor_invitations (
  id uuid primary key,
  organization_id uuid not null references organizations(id),
  email text not null check (length(email) between 1 and 254),
  token_hash text not null unique check (length(token_hash) = 64),
  created_at timestamptz not null default clock_timestamp(),
  expires_at timestamptz not null,
  accepted_by uuid references users(id),
  accepted_at timestamptz,
  unique (organization_id, email),
  check ((accepted_by is null) = (accepted_at is null))
);
