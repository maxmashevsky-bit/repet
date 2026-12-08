alter table learning_telegram_connections add column tutor_mfa_confirmed_at timestamptz;

create table telegram_receipt_drafts (
    id uuid primary key default gen_random_uuid(),
    account_id uuid not null unique references learning_telegram_connections(account_id) on delete cascade,
    relation_id uuid not null references relations(id) on delete cascade,
    connected_at timestamptz not null,
    expires_at timestamptz not null default (clock_timestamp() + interval '15 minutes'),
    price_kopecks bigint not null check (price_kopecks between 1 and 1000000000),
    lessons int check (lessons between 1 and 50),
    file_id text check (char_length(file_id) between 1 and 512),
    filename text check (filename in ('receipt.jpg', 'receipt.png')),
    payment_id uuid references family_lesson_payments(id) on delete cascade,
    check ((file_id is null) = (filename is null)),
    check (file_id is null or lessons is not null)
);

create index telegram_receipt_drafts_expiry on telegram_receipt_drafts(expires_at);
create index telegram_receipt_drafts_relation on telegram_receipt_drafts(relation_id);
create index telegram_receipt_drafts_payment on telegram_receipt_drafts(payment_id);
