create table family_lesson_payments (
 id uuid primary key default gen_random_uuid(),
 relation_id uuid not null references relations(id),
 guardian_id uuid not null references users(id),
 request_id uuid not null,
 lessons smallint not null check(lessons between 1 and 50),
 price_kopecks bigint not null check(price_kopecks between 1 and 1000000000),
 receipt_type text not null check(receipt_type in ('image/png','image/jpeg')),
 receipt_hash bytea not null check(octet_length(receipt_hash)=32),
 receipt_image bytea not null check(octet_length(receipt_image) between 1 and 524288),
 status text not null default 'pending' check(status in ('pending','confirmed','rejected')),
 created_at timestamptz not null default clock_timestamp(),
 decided_at timestamptz,
 check((status='pending')=(decided_at is null)),
 unique(guardian_id,request_id)
);
create index family_payment_history on family_lesson_payments(relation_id,created_at desc,id);
create unique index family_payment_open on family_lesson_payments(guardian_id,relation_id) where status='pending';
create unique index family_payment_receipt on family_lesson_payments(relation_id,receipt_hash) where status<>'rejected';
