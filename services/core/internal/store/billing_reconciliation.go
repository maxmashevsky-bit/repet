package store

import (
	"context"
	"fmt"
	"github.com/jackc/pgx/v5"
	"strings"
	"tutor-platform/services/core/internal/apperr"
	"tutor-platform/services/core/internal/domain"
	"tutor-platform/services/core/internal/platform"
	"unicode/utf8"
)

func (s *Store) SetBillingSettings(ctx context.Context, actor domain.User, relation string, in domain.BillingSettings) error {
	if actor.Role != domain.RoleTutor {
		return apperr.ErrForbidden
	}
	in.Instructions = strings.TrimSpace(in.Instructions)
	if !platform.ValidUUID(relation) || in.Revision == nil || *in.Revision < 0 || utf8.RuneCountInString(in.Instructions) > 400 {
		return apperr.ErrBadRequest
	}
	tx, err := s.db.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	tag, err := tx.Exec(ctx, `update relations set self_payment=$4,payment_instructions=$5,billing_revision=billing_revision+1
 where id=$1 and organization_id=$2 and tutor_id=$3 and status='active' and billing_revision=$6`, relation, actor.OrganizationID, actor.ID, in.SelfPayment, in.Instructions, *in.Revision)
	if err != nil {
		return err
	}
	if tag.RowsAffected() != 1 {
		return apperr.ErrConflict
	}
	if err = insertAudit(ctx, tx, actor, "billing.settings", "relation", relation, map[string]any{"self_payment": in.SelfPayment, "revision": *in.Revision + 1}); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

// Serialize package consumption and credits per teaching relationship, including
// the case where no earlier credit exists. Always read the balance AFTER the lock.
func lockBilling(ctx context.Context, tx pgx.Tx, relation string) error {
	_, err := tx.Exec(ctx, `select pg_advisory_xact_lock(hashtextextended($1,0))`, relation+":billing")
	return err
}
func billingEvent(ctx context.Context, tx pgx.Tx, kind, id string) error {
	_, err := tx.Exec(ctx, `insert into learning_telegram_events(kind,entity_id,version,scheduled_for,vk_expanded_at) values($1,$2,1,statement_timestamp(),statement_timestamp()) on conflict do nothing`, kind, id)
	return err
}

func (s *Store) ReconcilePayment(ctx context.Context, actor domain.User, id string, in domain.PaymentDecision) error {
	if actor.Role != domain.RoleTutor {
		return apperr.ErrForbidden
	}
	in.Reason = strings.TrimSpace(in.Reason)
	ok := in.Status == "confirmed"
	if !platform.ValidUUID(id) || utf8.RuneCountInString(in.Reason) > 240 || (!ok && in.Status != "rejected") {
		return apperr.ErrBadRequest
	}
	if ok {
		if in.Credited < 1 || in.Credited > 1000 || in.Received < int64(in.Credited) || in.Received > 1000000000000 || in.Settle < 0 || in.Settle > in.Credited {
			return apperr.ErrBadRequest
		}
	} else if in.Reason == "" || in.Credited != 0 || in.Received != 0 || in.Settle != 0 {
		return apperr.ErrBadRequest
	}
	tx, err := s.db.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	var relation, payer, student string
	var requested int
	var price, declared int64
	var prior domain.PaymentDecision
	err = tx.QueryRow(ctx, `select p.relation_id,p.guardian_id,r.student_id,p.lessons,p.price_kopecks,coalesce(p.declared_kopecks,p.lessons*p.price_kopecks),
 p.status,coalesce(p.received_kopecks,0),coalesce(p.credited_lessons,0),p.decision_reason,p.settle_count
 from family_lesson_payments p join relations r on r.id=p.relation_id where p.id=$1 and r.organization_id=$2
 and r.status='active' and r.tutor_id=$3 for update of p for share of r`, id, actor.OrganizationID, actor.ID).Scan(&relation, &payer, &student, &requested, &price, &declared, &prior.Status, &prior.Received, &prior.Credited, &prior.Reason, &prior.Settle)
	if err != nil {
		return catalogError(err)
	}
	// Optimistic guards refer to the pre-credit state. A retry of an already
	// recorded decision must succeed even if later lessons changed the balance.
	expectedBalance, expectedUnpaid := in.ExpectedBalance, in.ExpectedUnpaid
	in.ExpectedBalance, in.ExpectedUnpaid = nil, nil
	if prior == in {
		return tx.Commit(ctx)
	}
	if prior.Status != "pending" {
		return apperr.ErrConflict
	}
	if ok && in.Reason == "" && (requested != in.Credited || in.Received != declared || price*int64(in.Credited) != in.Received) {
		return apperr.ErrBadRequest
	}
	if err = lockBilling(ctx, tx, relation); err != nil {
		return err
	}
	var remaining, used, credited int
	if ok {
		if err = tx.QueryRow(ctx, `select unpaid,used,credited from repet_balance($1)`, relation).Scan(&remaining, &used, &credited); err != nil {
			return err
		}
		// An overdraw from before the ledger must be reconciled explicitly.
		// Otherwise the FIFO projection would silently consume the new package.
		if used > credited || (expectedBalance != nil && *expectedBalance != credited-used) ||
			(expectedUnpaid != nil && *expectedUnpaid != remaining) {
			return apperr.ErrConflict
		}
	}
	if in.Settle > 0 {
		// Resolve only equal-price units and only with explicit teacher consent.
		if remaining < in.Settle || credited != used || in.Received != price*int64(in.Credited) {
			return apperr.ErrConflict
		}
		tag, e := tx.Exec(ctx, `update lesson_billing_entries set kind='paid',settled_by=$2 where amount_kopecks=$3 and lesson_id in (
    select lesson_id from lesson_billing_entries where relation_id=$1 and kind='awaiting' order by recorded_at,lesson_id limit $4)`, relation, id, price, in.Settle)
		if e != nil {
			return e
		}
		if tag.RowsAffected() != int64(in.Settle) {
			return apperr.ErrConflict
		}
	}
	_, err = tx.Exec(ctx, `update family_lesson_payments set status=$2,decided_at=clock_timestamp(),decided_by=$3,
 received_kopecks=nullif($4::bigint,0),credited_lessons=nullif($5::integer,0),decision_reason=$6,settle_count=$7 where id=$1`,
		id, in.Status, actor.ID, in.Received, in.Credited, in.Reason, in.Settle)
	if err != nil {
		return err
	}
	title, body := "Оплата отклонена", "Откройте платёж, чтобы узнать причину."
	if ok {
		title = "Оплата подтверждена"
		body = fmt.Sprintf("Зачислено занятий — %d. Из них за проведённые уроки — %d.", in.Credited, in.Settle)
	}
	href := "/family/" + student + "?view=billing"
	if payer == student {
		href = "/family#billing"
	}
	if err = insertNotification(ctx, tx, actor.OrganizationID, payer, title, body, href, "family.payment.decided:"+id); err != nil {
		return err
	}
	if err = billingEvent(ctx, tx, "payment_"+in.Status, id); err != nil {
		return err
	}
	if err = insertAudit(ctx, tx, actor, "family.payment_decided", "family_lesson_payment", id, map[string]any{"status": in.Status, "credited_lessons": in.Credited, "received_kopecks": in.Received, "settled": in.Settle}); err != nil {
		return err
	}
	return tx.Commit(ctx)
}
