\set ON_ERROR_STOP on
begin transaction isolation level repeatable read read only;
set local statement_timeout = '90s';

-- Compare the current ledger projection with independent totals from source rows.
-- The output is aggregate only: no names, account IDs, prices or receipt data.
with credits as materialized (
    select relation_id,
        sum(coalesce(credited_lessons, lessons)) as units,
        min(decided_at) as first_payment
    from family_lesson_payments
    where status = 'confirmed'
    group by relation_id
), explicit_entries as materialized (
    select relation_id,
        count(*) filter (where kind = 'paid') as debits,
        count(*) filter (where kind = 'awaiting') as unpaid,
        sum(amount_kopecks) filter (where kind = 'awaiting') as debt
    from lesson_billing_entries
    group by relation_id
), legacy_entries as materialized (
    select l.relation_id, count(*) as debits
    from lessons l
    join credits c on c.relation_id = l.relation_id
    join relations r on r.id = l.relation_id
    where l.status = 'completed' and l.organization_id = r.organization_id
        and l.tutor_id = r.tutor_id and l.student_id = r.student_id
        and coalesce(l.actual_finished_at, l.ends_at) >= c.first_payment
        and not exists (select 1 from lesson_billing_entries e where e.lesson_id = l.id)
    group by l.relation_id
), mismatched_entries as (
    select count(*) as invalid
    from lesson_billing_entries e
    join lessons l on l.id = e.lesson_id
    left join family_lesson_payments p on p.id = e.settled_by
    where e.relation_id <> l.relation_id or l.status <> 'completed'
        or (e.settled_by is not null and (p.relation_id <> e.relation_id or p.status <> 'confirmed'))
)
select count(*) as relationships,
    count(*) filter (where b.used > b.credited) as negative_balances,
    count(*) filter (where b.credited <> coalesce(c.units, 0)
        or b.used <> coalesce(e.debits, 0) + coalesce(l.debits, 0)
        or b.unpaid <> coalesce(e.unpaid, 0)
        or b.debt <> coalesce(e.debt, 0)) as projection_mismatches,
    (select invalid from mismatched_entries) as invalid_ledger_entries
from relations r
left join credits c on c.relation_id = r.id
left join explicit_entries e on e.relation_id = r.id
left join legacy_entries l on l.relation_id = r.id
cross join lateral repet_balance(r.id) b;

commit;
