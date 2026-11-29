package store

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"tutor-platform/services/core/internal/apperr"
	"tutor-platform/services/core/internal/domain"
	"tutor-platform/services/core/internal/platform"
)

const tutorApplicationPageSize = 25
const tutorApplicationColumns = "id::text, name, contact, goal, grade, note, status, created_at"

var tutorApplicationTelegramRetryDelays = []time.Duration{
	10 * time.Second, 30 * time.Second, 2 * time.Minute, 5 * time.Minute, 15 * time.Minute,
}

const tutorApplicationTelegramMaxRetryDelay = time.Hour

func (s *Store) CreateTutorApplication(ctx context.Context, recipientEmail string, fields domain.TutorApplicationFields, submissionKey string, chatID int64, waitForTelegramChat bool) error {
	recipient := strings.ToLower(strings.TrimSpace(recipientEmail))
	if !validEmail(recipient) || chatID < 0 || chatID > 0 && waitForTelegramChat || submissionKey != "" && !platform.ValidUUID(submissionKey) {
		return apperr.ErrBadRequest
	}
	inserted, err := s.db.Exec(ctx, `
		insert into tutor_applications (
			organization_id, recipient_email, submission_key, name, contact, goal, grade, note,
			telegram_chat_id, telegram_available_at, telegram_waiting_for_chat
		) values (
			$1, $2, nullif($3, '')::uuid, $4, $5, $6, $7, $8,
			nullif($9::bigint, 0), case when $9::bigint > 0 then clock_timestamp() end, $10
		)
		on conflict (organization_id, recipient_email, submission_key) do nothing
	`, DefaultOrganizationID, recipient, submissionKey, fields.Name, fields.Contact, fields.Goal, fields.Grade, fields.Note, chatID, waitForTelegramChat)
	if err != nil {
		return apperr.ErrInternal
	}
	if inserted.RowsAffected() != 0 {
		return nil
	}
	var saved domain.TutorApplicationFields
	err = s.db.QueryRow(ctx, `
		select name, contact, goal, grade, note from tutor_applications
		where organization_id=$1 and recipient_email=$2 and submission_key=$3
	`, DefaultOrganizationID, recipient, submissionKey).Scan(&saved.Name, &saved.Contact, &saved.Goal, &saved.Grade, &saved.Note)
	if err != nil {
		return apperr.ErrInternal
	}
	if saved != fields {
		return apperr.ErrConflict
	}
	return nil
}

func (s *Store) TutorApplicationTelegramChat(ctx context.Context, recipientEmail string) (int64, error) {
	var chatID int64
	err := s.db.QueryRow(ctx, `select chat_id from tutor_application_telegram_connections
		where organization_id=$1 and recipient_email=$2`, DefaultOrganizationID, recipientEmail).Scan(&chatID)
	if errors.Is(err, pgx.ErrNoRows) {
		return 0, nil
	}
	return chatID, err
}

// ConnectTutorApplicationTelegramChat is called only after validating a private /start update.
func (s *Store) ConnectTutorApplicationTelegramChat(ctx context.Context, recipientEmail string, chatID int64) error {
	if !validEmail(recipientEmail) || chatID <= 0 {
		return apperr.ErrBadRequest
	}
	tx, err := s.db.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	result, err := tx.Exec(ctx, `insert into tutor_application_telegram_connections (organization_id, recipient_email, chat_id)
		values ($1, $2, $3) on conflict (organization_id, recipient_email) do nothing`, DefaultOrganizationID, recipientEmail, chatID)
	if err != nil {
		return err
	}
	if result.RowsAffected() != 0 {
		_, err = tx.Exec(ctx, `update tutor_applications
			set telegram_chat_id=$3, telegram_available_at=clock_timestamp()
			where organization_id=$1 and recipient_email=$2
			  and telegram_available_at is not null and telegram_delivered_at is null`, DefaultOrganizationID, recipientEmail, chatID)
		if err != nil {
			return err
		}
	}
	return tx.Commit(ctx)
}

func (s *Store) ListTutorApplications(ctx context.Context, actor domain.User, offset int) (domain.TutorApplicationPage, error) {
	recipient, err := tutorApplicationRecipient(actor)
	if err != nil {
		return domain.TutorApplicationPage{}, err
	}
	if offset < 0 || offset > 100_000 {
		return domain.TutorApplicationPage{}, apperr.ErrBadRequest
	}
	tx, err := s.db.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly})
	if err != nil {
		return domain.TutorApplicationPage{}, apperr.ErrInternal
	}
	defer tx.Rollback(ctx)
	page := domain.TutorApplicationPage{Applications: make([]domain.TutorApplication, 0, tutorApplicationPageSize)}
	if err := tx.QueryRow(ctx, `
		select count(*) from tutor_applications
		where organization_id=$1 and recipient_email=$2 and status='new'
	`, actor.OrganizationID, recipient).Scan(&page.NewCount); err != nil {
		return domain.TutorApplicationPage{}, apperr.ErrInternal
	}
	rows, err := tx.Query(ctx, `select `+tutorApplicationColumns+` from tutor_applications
		where organization_id=$1 and recipient_email=$2
		order by created_at desc, id desc limit $3 offset $4
	`, actor.OrganizationID, recipient, tutorApplicationPageSize+1, offset)
	if err != nil {
		return domain.TutorApplicationPage{}, apperr.ErrInternal
	}
	defer rows.Close()
	for rows.Next() {
		if len(page.Applications) == tutorApplicationPageSize {
			next := offset + tutorApplicationPageSize
			page.NextOffset = &next
			break
		}
		var item domain.TutorApplication
		if err := rows.Scan(tutorApplicationScanTargets(&item)...); err != nil {
			return domain.TutorApplicationPage{}, apperr.ErrInternal
		}
		page.Applications = append(page.Applications, item)
	}
	rows.Close()
	if rows.Err() != nil || tx.Commit(ctx) != nil {
		return domain.TutorApplicationPage{}, apperr.ErrInternal
	}
	return page, nil
}

func (s *Store) UpdateTutorApplicationStatus(ctx context.Context, actor domain.User, id, status string) (domain.TutorApplication, error) {
	recipient, err := tutorApplicationRecipient(actor)
	if err != nil {
		return domain.TutorApplication{}, err
	}
	if !platform.ValidUUID(id) || (status != "new" && status != "contacted" && status != "booked") {
		return domain.TutorApplication{}, apperr.ErrBadRequest
	}
	var item domain.TutorApplication
	err = s.db.QueryRow(ctx, `update tutor_applications set status=$4
		where organization_id=$1 and recipient_email=$2 and id=$3
		returning `+tutorApplicationColumns,
		actor.OrganizationID, recipient, id, status,
	).Scan(tutorApplicationScanTargets(&item)...)
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.TutorApplication{}, apperr.ErrNotFound
	}
	if err != nil {
		return domain.TutorApplication{}, apperr.ErrInternal
	}
	return item, nil
}

// ProcessTutorApplicationTelegram locks one due job so concurrent workers do not send it simultaneously.
// The sender must use a short timeout and return an error that contains no message data or credentials.
func (s *Store) ProcessTutorApplicationTelegram(ctx context.Context, recipientEmail string, chatID int64, send func(context.Context, domain.TutorApplication) error) (bool, error) {
	recipient := strings.ToLower(strings.TrimSpace(recipientEmail))
	if !validEmail(recipient) || chatID <= 0 || send == nil {
		return false, apperr.ErrBadRequest
	}
	tx, err := s.db.Begin(ctx)
	if err != nil {
		return false, apperr.ErrInternal
	}
	defer tx.Rollback(ctx)

	var item domain.TutorApplication
	var attempts int
	err = tx.QueryRow(ctx, `select `+tutorApplicationColumns+`, telegram_attempts from tutor_applications
		where organization_id=$1 and recipient_email=$2
		  and ((telegram_chat_id=$3 and telegram_available_at <= clock_timestamp()) or (
		      telegram_waiting_for_chat and exists (
		          select 1 from tutor_application_telegram_connections
		          where organization_id=$1 and recipient_email=$2 and chat_id=$3
		      )
		  ))
		order by coalesce(telegram_available_at, created_at), id limit 1 for update skip locked
	`, DefaultOrganizationID, recipient, chatID).Scan(append(tutorApplicationScanTargets(&item), &attempts)...)
	if errors.Is(err, pgx.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, apperr.ErrInternal
	}

	sendCtx, cancelSend := context.WithTimeout(ctx, 5*time.Second)
	sendErr := send(sendCtx, item)
	cancelSend()
	var retryAt *time.Time
	if sendErr != nil {
		delay := tutorApplicationTelegramMaxRetryDelay
		if attempts < len(tutorApplicationTelegramRetryDelays) {
			delay = tutorApplicationTelegramRetryDelays[attempts]
		}
		t := time.Now().Add(delay)
		retryAt = &t
	}
	if _, err := tx.Exec(ctx, `update tutor_applications
		set telegram_attempts=least(telegram_attempts+1, 6), telegram_available_at=$2,
		    telegram_chat_id=$3, telegram_waiting_for_chat=false,
		    telegram_delivered_at=case when $2::timestamptz is null then clock_timestamp() end
		where id=$1
	`, item.ID, retryAt, chatID); err != nil {
		return true, apperr.ErrInternal
	}
	if err := tx.Commit(ctx); err != nil {
		return true, apperr.ErrInternal
	}
	if sendErr != nil {
		return true, errors.New("application Telegram delivery failed")
	}
	return true, nil
}

func tutorApplicationRecipient(actor domain.User) (string, error) {
	email := strings.ToLower(strings.TrimSpace(actor.Email))
	if actor.Role != domain.RoleTutor || !actor.EmailVerified || !platform.ValidUUID(actor.OrganizationID) || !validEmail(email) {
		return "", apperr.ErrForbidden
	}
	return email, nil
}

func tutorApplicationScanTargets(item *domain.TutorApplication) []any {
	return []any{&item.ID, &item.Name, &item.Contact, &item.Goal, &item.Grade, &item.Note, &item.Status, &item.CreatedAt}
}
