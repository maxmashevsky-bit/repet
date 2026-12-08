alter table assignment_submissions
  add column submission_revision bigint not null default 1
  constraint assignment_submissions_revision_positive check (submission_revision > 0);
