package store

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"

	"tutor-platform/services/core/internal/apperr"
	"tutor-platform/services/core/internal/domain"
	"tutor-platform/services/core/internal/platform"
)

func (s *Store) RequestRefund(ctx context.Context, actor domain.User, paymentID string) error {
	if !platform.ValidUUID(paymentID) {
		return apperr.ErrBadRequest
	}
	tx, err := s.db.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	var tutor, student string
	if err := tx.QueryRow(ctx, `select r.tutor_id::text,r.student_id::text
		from family_lesson_payments p join relations r on r.id=p.relation_id
		where p.id=$1 and p.guardian_id=$3 and p.status='confirmed' and r.tutor_id<>$3
		and `+familyBillingAccess+` for share of p,r`, paymentID, actor.OrganizationID, actor.ID, string(actor.Role)).Scan(&tutor, &student); err != nil {
		return catalogError(err)
	}
	if student != actor.ID {
		// Hold the grant until the request and its inbox notification commit.
		var active bool
		if err := tx.QueryRow(ctx, `select true from guardian_links where student_id=$1 and organization_id=$2
			and guardian_id=$3 and status='active' limit 1 for share`, student, actor.OrganizationID, actor.ID).Scan(&active); err != nil {
			return catalogError(err)
		}
	}
	var saved string
	err = tx.QueryRow(ctx, `insert into family_refund_requests(payment_id,requested_by) values ($1,$2)
		on conflict (payment_id) do nothing returning payment_id::text`, paymentID, actor.ID).Scan(&saved)
	if errors.Is(err, pgx.ErrNoRows) {
		return tx.Commit(ctx)
	}
	if err != nil {
		return err
	}
	if err := insertNotification(ctx, tx, actor.OrganizationID, tutor, "Запрос на возврат",
		"Плательщик просит связаться с ним по поводу оплаты.", "/family?view=refunds#refund-requests", "family.refund:"+paymentID); err != nil {
		return err
	}
	if err := insertAudit(ctx, tx, actor, "family.refund_requested", "family_lesson_payment", paymentID, nil); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

type RefundRequest struct {
	PaymentID   string `json:"payment_id"`
	StudentName string `json:"student_name"`
	PayerName   string `json:"payer_name"`
	CreatedAt   string `json:"created_at"`
}

func (s *Store) ListRefundRequests(ctx context.Context, actor domain.User, offset int) (domain.CatalogPage[RefundRequest], error) {
	if actor.Role != domain.RoleTutor {
		return domain.CatalogPage[RefundRequest]{}, apperr.ErrForbidden
	}
	if offset < 0 || offset > 100000 {
		return domain.CatalogPage[RefundRequest]{}, apperr.ErrBadRequest
	}
	return catalogJSON[domain.CatalogPage[RefundRequest]](ctx, s.db, `with visible as (
		select q.payment_id,student.display_name as student_name,payer.display_name as payer_name,q.created_at
		from family_refund_requests q join family_lesson_payments p on p.id=q.payment_id
		join relations r on r.id=p.relation_id join users student on student.id=r.student_id
		join users payer on payer.id=q.requested_by
		where r.tutor_id=$2 and r.organization_id=$1 and r.status='active'
	) select jsonb_build_object('items',coalesce((select jsonb_agg(to_jsonb(page) order by created_at desc,payment_id)
		from (select * from visible order by created_at desc,payment_id limit 20 offset $3) page),'[]'::jsonb),
		'total',(select count(*) from visible),'limit',20,'offset',$3::int)`, actor.OrganizationID, actor.ID, offset)
}
