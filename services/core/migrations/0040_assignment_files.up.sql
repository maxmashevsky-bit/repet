create table assignment_files (
  id uuid primary key default gen_random_uuid(),
  assignment_id uuid not null references assignments(id) on delete cascade,
  purpose text not null check (purpose in ('condition', 'submission')),
  position integer not null check (position between 0 and 4),
  filename text not null check (char_length(filename) between 1 and 120),
  content_type text not null check (content_type in ('application/pdf', 'image/jpeg', 'image/png')),
  size_bytes integer not null check (size_bytes between 1 and 5242880),
  sha256 text not null check (length(sha256) = 64),
  data bytea not null check (octet_length(data) = size_bytes),
  unique (assignment_id, purpose, position)
);
