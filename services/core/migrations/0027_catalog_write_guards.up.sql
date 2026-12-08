create table catalog_exercise_write_requests (
  organization_id uuid not null references organizations(id),
  actor_id uuid not null references users(id),
  lesson_id uuid not null references learning_lessons(id),
  request_nonce text not null check (length(request_nonce) between 8 and 128 and request_nonce ~ '^[A-Za-z0-9._:-]+$'),
  payload_fingerprint text not null check (payload_fingerprint ~ '^[0-9a-f]{64}$'),
  response jsonb not null check (jsonb_typeof(response) = 'object' and response ? 'id' and response ? 'draft_revision' and not response ? 'answer_key'),
  created_at timestamptz not null default now(),
  primary key (lesson_id, actor_id, request_nonce)
);
