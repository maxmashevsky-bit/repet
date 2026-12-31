package store

import (
	"context"
	"errors"
	"regexp"
	"time"

	"github.com/jackc/pgx/v5"
	"tutor-platform/services/core/internal/apperr"
	"tutor-platform/services/core/internal/domain"
	"tutor-platform/services/core/internal/platform"
)

const telegramIdentity = `from users u join learning_telegram_connections c on c.account_id=u.id
	where c.telegram_user_id=$1 and c.chat_id=$1 and c.unavailable_at is null and u.email_verified_at is not null`

const telegramTutorMFA = `exists(select 1 from account_totp m where m.user_id=u.id
	and m.enabled_at <= c.tutor_mfa_confirmed_at)`

func (s *Store) TelegramMenu(ctx context.Context, chatID int64) (domain.TelegramMenu, error) {
	var menu domain.TelegramMenu
	err := s.db.QueryRow(ctx, `select `+telegramStudentActive+`,
		exists(select 1 from guardian_links g where g.guardian_id=u.id and
			g.organization_id=u.organization_id and g.status='active'),
		u.role='tutor',
		u.role='tutor' and `+telegramTutorMFA+` `+telegramIdentity, chatID).
		Scan(&menu.Student, &menu.Guardian, &menu.Tutor, &menu.TutorReady)
	return menu, catalogError(err)
}

func (s *Store) TelegramLinkedTutor(ctx context.Context, chatID int64) (domain.User, error) {
	var actor domain.User
	err := s.db.QueryRow(ctx, `select u.id::text,u.organization_id::text,u.email,u.display_name,u.timezone,
		u.role,u.email_verified_at is not null `+telegramIdentity+` and u.role='tutor' and `+telegramTutorMFA, chatID).
		Scan(&actor.ID, &actor.OrganizationID, &actor.Email, &actor.DisplayName, &actor.Timezone, &actor.Role, &actor.EmailVerified)
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.User{}, apperr.ErrForbidden
	}
	return actor, err
}

const telegramPaymentRelations = `
	from relations r
	join guardian_links g on g.organization_id=r.organization_id and g.student_id=r.student_id
		and g.guardian_id=actor.id and g.status='active'
	join users child on child.id=r.student_id and child.role='student'
	join users tutor on tutor.id=r.tutor_id and tutor.role='tutor'
	where r.organization_id=actor.organization_id and r.status='active' and r.tutor_id<>actor.id`

const telegramReceiptPageSize = 8

func (s *Store) TelegramReceiptTargets(ctx context.Context, chatID int64, offset int) (domain.TelegramReceiptTargets, error) {
	page := domain.TelegramReceiptTargets{Items: []domain.TelegramReceiptTarget{}}
	if offset < 0 || offset > 4096 {
		return page, apperr.ErrBadRequest
	}
	rows, err := s.db.Query(ctx, `select target.id::text,target.student_name,target.tutor_name
		from (select u.id,u.organization_id `+telegramIdentity+`) actor
		cross join lateral (select r.id,child.display_name as student_name,tutor.display_name as tutor_name,
			`+familyPrice+` as price `+telegramPaymentRelations+`) target
		where target.price>0 order by target.student_name,target.tutor_name,target.id limit $2 offset $3`,
		chatID, telegramReceiptPageSize+1, offset)
	if err != nil {
		return page, err
	}
	defer rows.Close()
	for rows.Next() {
		var target domain.TelegramReceiptTarget
		if err = rows.Scan(&target.RelationID, &target.StudentName, &target.TutorName); err != nil {
			return page, err
		}
		page.Items = append(page.Items, target)
	}
	if len(page.Items) > telegramReceiptPageSize {
		next := offset + telegramReceiptPageSize
		page.NextOffset, page.Items = &next, page.Items[:telegramReceiptPageSize]
	}
	return page, rows.Err()
}

var telegramReceiptID = regexp.MustCompile(`^[A-Za-z0-9_-]{1,512}$`)

func (s *Store) TelegramReceipt(ctx context.Context, chatID int64, input domain.TelegramReceiptAction) (domain.TelegramReceiptDraft, error) {
	var out domain.TelegramReceiptDraft
	if (input.DraftID != "" && !platform.ValidUUID(input.DraftID)) ||
		(input.Action == "select" && !platform.ValidUUID(input.RelationID)) {
		return out, apperr.ErrBadRequest
	}
	tx, err := s.db.Begin(ctx)
	if err != nil {
		return out, err
	}
	defer tx.Rollback(context.Background())
	var actor domain.User
	var connected time.Time
	err = tx.QueryRow(ctx, `select u.id::text,u.organization_id::text,u.role,c.connected_at `+telegramIdentity+
		` for no key update of u`, chatID).Scan(&actor.ID, &actor.OrganizationID, &actor.Role, &connected)
	if err != nil {
		return out, catalogError(err)
	}
	switch input.Action {
	case "select":
		current, statusErr := telegramReceiptTransition(ctx, tx, actor, connected, domain.TelegramReceiptAction{Action: "status"})
		if statusErr != nil && !errors.Is(statusErr, pgx.ErrNoRows) {
			return out, statusErr
		}
		if statusErr == nil && current.PaymentID == "" {
			if current.RelationID == input.RelationID {
				return current, nil
			}
			return out, apperr.ErrConflict
		}
		err = tx.QueryRow(ctx, `with actor(id,organization_id) as (values ($1::uuid,$2::uuid))
			insert into telegram_receipt_drafts(account_id,relation_id,connected_at,price_kopecks)
			select actor.id,target.id,$3,target.price from actor
			cross join lateral (select r.id,`+familyPrice+` as price `+telegramPaymentRelations+`
				and r.id=$4) target where target.price>0
			on conflict(account_id) do update set id=excluded.id,relation_id=excluded.relation_id,
				connected_at=excluded.connected_at,expires_at=excluded.expires_at,price_kopecks=excluded.price_kopecks,
				lessons=null,file_id=null,filename=null,payment_id=null
			returning id::text`, actor.ID, actor.OrganizationID, connected, input.RelationID).Scan(&out.ID)
		if err == nil {
			out, err = telegramReceiptTransition(ctx, tx, actor, connected, domain.TelegramReceiptAction{Action: "status", DraftID: out.ID})
		}
	case "cancel":
		_, err = tx.Exec(ctx, `delete from telegram_receipt_drafts where account_id=$1 and connected_at=$2
			and ($3::uuid is null or id=$3) and payment_id is null`, actor.ID, connected, nullableUUID(input.DraftID))
	default:
		out, err = telegramReceiptTransition(ctx, tx, actor, connected, input)
	}
	if err != nil {
		return out, catalogError(err)
	}
	return out, catalogError(tx.Commit(ctx))
}

func telegramReceiptTransition(ctx context.Context, tx pgx.Tx, actor domain.User, connected time.Time, input domain.TelegramReceiptAction) (domain.TelegramReceiptDraft, error) {
	var out domain.TelegramReceiptDraft
	err := tx.QueryRow(ctx, `with actor(id,organization_id) as (values ($1::uuid,$2::uuid))
		select d.id::text,d.relation_id::text,target.student_name,target.tutor_name,d.price_kopecks,coalesce(d.lessons,0),
			coalesce(d.file_id,''),coalesce(d.filename,''),coalesce(d.payment_id::text,'')
		from telegram_receipt_drafts d cross join actor
		cross join lateral (select child.display_name as student_name,tutor.display_name as tutor_name `+telegramPaymentRelations+`
			and r.id=d.relation_id) target
		where d.account_id=actor.id and d.connected_at=$3 and d.expires_at>clock_timestamp()
			and ($4::uuid is null or d.id=$4)
		for update of d`, actor.ID, actor.OrganizationID, connected, nullableUUID(input.DraftID)).
		Scan(&out.ID, &out.RelationID, &out.StudentName, &out.TutorName, &out.Price, &out.Lessons, &out.FileID, &out.Filename, &out.PaymentID)
	if err != nil {
		return out, err
	}
	switch input.Action {
	case "status":
		return out, nil
	case "quantity":
		if input.Lessons < 1 || input.Lessons > 1000 || out.FileID != "" || out.PaymentID != "" {
			return out, apperr.ErrBadRequest
		}
		out.Lessons = input.Lessons
		_, err = tx.Exec(ctx, `update telegram_receipt_drafts set lessons=$2 where id=$1`, out.ID, out.Lessons)
	case "attach":
		if out.Lessons == 0 || out.PaymentID != "" || !telegramReceiptID.MatchString(input.FileID) ||
			(input.Filename != "receipt.jpg" && input.Filename != "receipt.png") {
			return out, apperr.ErrBadRequest
		}
		// Replaying the same Telegram message is safe. Replacing it requires starting a new draft.
		if out.FileID != "" && (out.FileID != input.FileID || out.Filename != input.Filename) {
			return out, apperr.ErrConflict
		}
		out.FileID, out.Filename = input.FileID, input.Filename
		_, err = tx.Exec(ctx, `update telegram_receipt_drafts set file_id=$2,filename=$3 where id=$1`, out.ID, out.FileID, out.Filename)
	case "review", "submit":
		if input.DraftID == "" || (out.FileID == "" && out.PaymentID == "") {
			return out, apperr.ErrNotFound
		}
		if input.Action == "review" || out.PaymentID != "" {
			return out, nil
		}
		if input.FileID != out.FileID || len(input.Receipt) == 0 {
			return out, apperr.ErrBadRequest
		}
		out.PaymentID, err = requestFamilyPayment(ctx, tx, actor, out.RelationID, domain.FamilyPaymentInput{
			RequestID: out.ID, Lessons: out.Lessons, ExpectedPriceKopecks: out.Price,
			Filename: out.Filename, Receipt: input.Receipt,
		})
		if err != nil {
			return out, err
		}
		_, err = tx.Exec(ctx, `update telegram_receipt_drafts set payment_id=$2,file_id=null,filename=null where id=$1`, out.ID, out.PaymentID)
		out.FileID, out.Filename = "", ""
	default:
		return out, apperr.ErrBadRequest
	}
	return out, err
}

func (s *Store) PruneTelegramReceiptDrafts(ctx context.Context) error {
	_, err := s.db.Exec(ctx, `with expired as (
		select id from telegram_receipt_drafts where expires_at <= statement_timestamp()
		order by expires_at limit 1000 for update skip locked
	) delete from telegram_receipt_drafts where id in (select id from expired)`)
	return err
}
