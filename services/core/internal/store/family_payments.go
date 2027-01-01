package store

import (
	"context"
	"crypto/sha256"
	"errors"

	"github.com/jackc/pgx/v5"
	"tutor-platform/services/core/internal/apperr"
	"tutor-platform/services/core/internal/chatfiles"
	"tutor-platform/services/core/internal/domain"
	"tutor-platform/services/core/internal/platform"
)

const familyBillingAccess = `r.organization_id=$2 and r.status='active' and
	(($4='student' and r.student_id=$3) or ($4='tutor' and r.tutor_id=$3) or exists(select 1 from guardian_links g where g.organization_id=$2
	and g.student_id=r.student_id and g.guardian_id=$3 and g.status='active'))`

// A price exists only after the tutor explicitly links a planner card to this relationship.
const familyPrice = `(select nullif((card->>'price_kopecks')::bigint,0) from tutor_plans p
	cross join lateral jsonb_array_elements(p.document->'students') card
	where p.tutor_id=r.tutor_id and p.organization_id=r.organization_id and card->>'relation_id'=r.id::text limit 1)`

const familyBillingProjection = `select r.id,u.display_name,` + familyPrice + `,b.credited,b.first_payment,b.used,b.remaining,b.unpaid,b.debt,b.pending,
 r.self_payment,case when r.student_id=$3 and not r.self_payment then '' else r.payment_instructions end,r.billing_revision,
 coalesce((select jsonb_agg(to_jsonb(h) order by h.at desc) from
 (select lesson_id,recorded_at as at,kind,amount_kopecks from lesson_billing_entries where relation_id=r.id order by recorded_at desc,lesson_id limit 30) h),'[]'::jsonb)
 from relations r join users u on u.id=r.tutor_id cross join lateral repet_balance(r.id) b `

func (s *Store) FamilyBillingAccounts(ctx context.Context, actor domain.User, studentID string) ([]domain.FamilyBillingAccount, error) {
	if !platform.ValidUUID(studentID) {
		return nil, apperr.ErrBadRequest
	}
	rows, err := s.db.Query(ctx, familyBillingProjection+`where r.student_id=$1 and `+familyBillingAccess+` order by u.display_name,r.id`, studentID, actor.OrganizationID, actor.ID, string(actor.Role))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []domain.FamilyBillingAccount{}
	for rows.Next() {
		a, err := scanFamilyBillingAccount(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, a)
	}
	return out, rows.Err()
}

func scanFamilyBillingAccount(row pgx.Row) (domain.FamilyBillingAccount, error) {
	var a domain.FamilyBillingAccount
	err := row.Scan(&a.RelationID, &a.TutorName, &a.PriceKopecks, &a.CreditedLessons, &a.StartedAt, &a.UsedLessons, &a.Remaining, &a.Unpaid, &a.Debt, &a.Pending, &a.SelfPayment, &a.Instructions, &a.Revision, &a.History)
	a.Balance = a.CreditedLessons - a.UsedLessons
	return a, catalogError(err)
}

func (s *Store) FamilyPayments(ctx context.Context, actor domain.User, relationID string, offset int) (domain.CatalogPage[domain.FamilyPayment], error) {
	var empty domain.CatalogPage[domain.FamilyPayment]
	if !platform.ValidUUID(relationID) || offset < 0 || offset > 100000 {
		return empty, apperr.ErrBadRequest
	}
	return catalogJSON[domain.CatalogPage[domain.FamilyPayment]](ctx, s.db, `with allowed as
		(select r.id,r.tutor_id from relations r where r.id=$1 and `+familyBillingAccess+`),
		items as (select p.id,p.lessons,p.price_kopecks,p.declared_kopecks,p.received_kopecks,p.credited_lessons,p.decision_reason,p.settle_count,p.status,p.created_at,p.decided_at,exists(select from family_refund_requests q where q.payment_id=p.id) as refund_requested from family_lesson_payments p
		join allowed a on a.id=p.relation_id where p.guardian_id=$3 or (a.tutor_id=$3 and $4='tutor'))
		select jsonb_build_object('items',coalesce((select jsonb_agg(to_jsonb(i) order by created_at desc,id)
		from (select * from items order by created_at desc,id limit 20 offset $5) i),'[]'::jsonb),'total',(select count(*) from items),
		'limit',20,'offset',$5::int) from allowed`, relationID, actor.OrganizationID, actor.ID, string(actor.Role), offset)
}

func (s *Store) PendingFamilyPayments(ctx context.Context, actor domain.User, offset int) (domain.CatalogPage[domain.PendingFamilyPayment], error) {
	var empty domain.CatalogPage[domain.PendingFamilyPayment]
	if actor.Role != domain.RoleTutor {
		return empty, apperr.ErrForbidden
	}
	if offset < 0 || offset > 100000 {
		return empty, apperr.ErrBadRequest
	}
	return catalogJSON[domain.CatalogPage[domain.PendingFamilyPayment]](ctx, s.db, `with items as (
		select b.unpaid,b.credited-b.used as balance,payer.display_name as payer_name,p.id,p.relation_id,u.display_name as student_name,p.lessons,p.price_kopecks,p.declared_kopecks,p.received_kopecks,p.credited_lessons,p.decision_reason,p.settle_count,p.status,p.created_at,p.decided_at
		from family_lesson_payments p join relations r on r.id=p.relation_id join users u on u.id=r.student_id join users payer on payer.id=p.guardian_id cross join lateral repet_balance(r.id) b
		where r.organization_id=$1 and r.tutor_id=$2 and r.status='active' and p.status='pending'
	) select jsonb_build_object('items',coalesce((select jsonb_agg(to_jsonb(i) order by created_at,id)
		from (select * from items order by created_at,id limit 20 offset $3) i),'[]'::jsonb),
		'total',(select count(*) from items),'limit',20,'offset',$3::int)`, actor.OrganizationID, actor.ID, offset)
}

func (s *Store) RequestFamilyPayment(ctx context.Context, actor domain.User, relationID string, in domain.FamilyPaymentInput) (string, error) {
	tx, err := s.db.Begin(ctx)
	if err != nil {
		return "", err
	}
	defer tx.Rollback(ctx)
	id, err := requestFamilyPayment(ctx, tx, actor, relationID, in)
	if err != nil {
		return "", err
	}
	return id, catalogError(tx.Commit(ctx))
}

func requestFamilyPayment(ctx context.Context, tx pgx.Tx, actor domain.User, relationID string, in domain.FamilyPaymentInput) (string, error) {
	if !platform.ValidUUID(relationID) || !platform.ValidUUID(in.RequestID) || in.Lessons < 1 || in.Lessons > 1000 || (in.Declared != nil && (*in.Declared < 1 || *in.Declared > 1000000000000)) || in.ExpectedPriceKopecks <= 0 || len(in.Receipt) > 512<<10 {
		return "", apperr.ErrBadRequest
	}
	var tutorID string
	var price *int64
	err := tx.QueryRow(ctx, `select r.tutor_id,`+familyPrice+` from relations r where r.id=$1 and r.organization_id=$2 and r.student_id=$3 and r.self_payment and r.status='active' and $4='student' for share of r`, relationID, actor.OrganizationID, actor.ID, string(actor.Role)).Scan(&tutorID, &price)
	if errors.Is(err, pgx.ErrNoRows) {
		err = tx.QueryRow(ctx, `select r.tutor_id,`+familyPrice+` from relations r join guardian_links g on g.student_id=r.student_id
		and g.organization_id=r.organization_id and g.guardian_id=$3 and g.status='active'
		where r.id=$1 and r.organization_id=$2 and r.status='active' and r.tutor_id<>$3 for share of r,g`,
			relationID, actor.OrganizationID, actor.ID).Scan(&tutorID, &price)
	}
	if err != nil {
		return "", catalogError(err)
	}
	file, err := chatfiles.Normalize(in.Filename, in.Receipt)
	if err != nil || (file.Type != "image/png" && file.Type != "image/jpeg") || len(file.Bytes) > 512<<10 {
		return "", apperr.ErrBadRequest
	}
	digest := sha256.Sum256(file.Bytes)
	if err = lockLearning(ctx, tx, actor.ID); err != nil {
		return "", err
	}
	var id string
	var matches bool
	err = tx.QueryRow(ctx, `select id,relation_id=$3 and lessons=$4 and price_kopecks=$5 and receipt_hash=$6 and declared_kopecks is not distinct from $7::bigint from family_lesson_payments
		where guardian_id=$1 and request_id=$2`, actor.ID, in.RequestID, relationID, in.Lessons, in.ExpectedPriceKopecks, digest[:], in.Declared).Scan(&id, &matches)
	if err == nil {
		if !matches {
			return "", apperr.ErrConflict
		}
		return id, nil
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		return "", err
	}
	if price == nil || *price != in.ExpectedPriceKopecks {
		return "", apperr.ErrConflict
	}
	err = tx.QueryRow(ctx, `insert into family_lesson_payments(relation_id,guardian_id,request_id,lessons,price_kopecks,receipt_type,receipt_hash,receipt_image,declared_kopecks)
		values($1,$2,$3,$4,$5,$6,$7,$8,$9) returning id`, relationID, actor.ID, in.RequestID, in.Lessons, *price, file.Type, digest[:], file.Bytes, in.Declared).Scan(&id)
	if err != nil {
		return "", catalogError(err)
	}
	if err = insertNotification(ctx, tx, actor.OrganizationID, tutorID, "Чек на проверку", "Откройте раздел «Семья», чтобы проверить оплату.", "/family?view=payments#payment-queue", "family.payment:"+id); err != nil {
		return "", err
	}
	if err = insertAudit(ctx, tx, actor, "family.payment_requested", "family_lesson_payment", id, nil); err != nil {
		return "", err
	}
	return id, nil
}

func (s *Store) FamilyPaymentReceipt(ctx context.Context, actor domain.User, paymentID string) ([]byte, string, error) {
	if !platform.ValidUUID(paymentID) {
		return nil, "", apperr.ErrBadRequest
	}
	tx, err := s.db.Begin(ctx)
	if err != nil {
		return nil, "", err
	}
	defer tx.Rollback(ctx)
	var data []byte
	var contentType string
	err = tx.QueryRow(ctx, `select p.receipt_image,p.receipt_type from family_lesson_payments p join relations r on r.id=p.relation_id
		where p.id=$1 and `+familyBillingAccess+` and (r.tutor_id=$3 and $4='tutor' or p.guardian_id=$3)`,
		paymentID, actor.OrganizationID, actor.ID, string(actor.Role)).Scan(&data, &contentType)
	if err != nil {
		return nil, "", catalogError(err)
	}
	if err = insertAudit(ctx, tx, actor, "family.receipt_downloaded", "family_lesson_payment", paymentID, nil); err != nil {
		return nil, "", err
	}
	return data, contentType, tx.Commit(ctx)
}
