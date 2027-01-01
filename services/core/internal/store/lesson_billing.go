package store

import (
	"context"
	"fmt"
	"github.com/jackc/pgx/v5"
	"tutor-platform/services/core/internal/apperr"
	"tutor-platform/services/core/internal/domain"
)

func chargePreview(ctx context.Context, q interface {
	QueryRow(context.Context, string, ...any) pgx.Row
}, relation string, w *domain.LessonWorkflow) error {
	return q.QueryRow(ctx, `select b.credited-b.used,b.next_price,coalesce(`+familyPrice+`,0),b.pending,b.unpaid
 from relations r cross join lateral repet_balance(r.id) b where r.id=$1`, relation).Scan(&w.Balance, &w.NextPrice, &w.Tariff, &w.Pending, &w.Unpaid)
}

func recordLesson(ctx context.Context, tx pgx.Tx, actor domain.User, id string, w *domain.LessonWorkflow, input domain.LessonWorkflowInput) error {
	if err := lockBilling(ctx, tx, w.Relation); err != nil {
		return err
	}
	if err := chargePreview(ctx, tx, w.Relation, w); err != nil {
		return err
	}
	title, body, kind := "Занятие началось", "Преподаватель начал занятие.", "lesson_started"
	if input.Action == "finish" {
		if input.ExpectedBalance != nil && *input.ExpectedBalance != w.Balance {
			return apperr.ErrConflict
		}
		kind = "lesson_finished"
		title = "Занятие завершено"
		charge, amount := "paid", w.NextPrice
		if amount == 0 {
			charge, amount = "awaiting", w.Tariff
		}
		if input.Free || amount == 0 {
			charge, amount = "free", 0
		}
		if input.ExpectedKind != "" && (input.ExpectedKind != charge || input.ExpectedAmount == nil || *input.ExpectedAmount != amount) {
			return apperr.ErrConflict
		}
		if charge != "free" && input.ExpectedKind == "" {
			return apperr.ErrConflict
		}
		if charge == "awaiting" && (w.Unpaid > 0 || w.Balance < 0) {
			return apperr.ErrLessonDebtLimit
		}
		if _, err := tx.Exec(ctx, `insert into lesson_billing_entries(lesson_id,relation_id,kind,amount_kopecks,actor_id) values($1,$2,$3,$4,$5)`, id, w.Relation, charge, amount, actor.ID); err != nil {
			return catalogError(err)
		}
		w.Charge = charge
		w.Amount = amount
		body = "Занятие проведено без списания."
		switch charge {
		case "paid":
			w.Balance--
			body = fmt.Sprintf("Списано 1 занятие. Осталось занятий — %d.", w.Balance)
			if w.Balance == 1 && w.Pending == 0 {
				body += " Пора пополнить баланс."
				kind = "balance_last"
			}
			if w.Balance == 0 && w.Pending == 0 {
				body += " Оплаченные занятия закончились."
				kind = "balance_empty"
			}
		case "awaiting":
			w.Unpaid++
			body = "Занятие проведено и ожидает оплаты."
			kind = "lesson_unpaid"
		}
		if w.Pending > 0 && charge != "free" {
			body += " Платёж на проверке, повторять перевод не нужно."
		}
	}
	if err := billingEvent(ctx, tx, kind, id); err != nil {
		return err
	}
	// Keep financial details and names out of notification previews.
	_, err := tx.Exec(ctx, `insert into notifications(id,organization_id,user_id,title,body,href,idempotency_key)
 select gen_random_uuid(),r.organization_id,g.guardian_id,$2,$3,'/family/'||r.student_id::text||'?view=lessons&lesson='||$4::text,$5
 from relations r join guardian_links g on g.student_id=r.student_id and g.organization_id=r.organization_id and g.status='active'
 where r.id=$1 on conflict(user_id,idempotency_key) do nothing`, w.Relation, title, body, id, guardianEventKey(input.Action, id))
	if err != nil {
		return err
	}
	if input.Action == "finish" {
		return insertNotification(ctx, tx, actor.OrganizationID, w.Student, title, body, "/family#billing", kind+":"+id)
	}
	return nil
}

// Use the same key as the reminder worker, including when a finish is replayed.
func guardianEventKey(action, id string) string {
	if action == "finish" {
		return "lesson-reminder:family-finished:" + id
	}
	return "lesson_started:" + id
}
