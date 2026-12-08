package store

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"tutor-platform/services/core/internal/apperr"
	"tutor-platform/services/core/internal/domain"
	"tutor-platform/services/core/internal/platform"
)

type AuthEmailKind string

const (
	PasswordResetMail AuthEmailKind = "password_reset"
	VerificationMail  AuthEmailKind = "verify_email"
)

func (s *Store) QueuePasswordReset(ctx context.Context, email string) error {
	email = strings.ToLower(strings.TrimSpace(email))
	if !validEmail(email) {
		return apperr.ErrBadRequest
	}
	// Account resolution is deferred to the worker for every accepted request.
	return enqueueAuthEmail(ctx, s.db, PasswordResetMail, email, "")
}

func enqueueAuthEmail(ctx context.Context, db sessionWriter, kind AuthEmailKind, email, userID string) error {
	_, err := db.Exec(ctx, `insert into auth_email_outbox (kind,email,user_id) values ($1,$2,$3)
		on conflict (kind,email) do update set id=excluded.id,user_id=excluded.user_id,
		created_at=excluded.created_at,available_at=excluded.available_at,expires_at=excluded.expires_at,issued_at=null,attempts=0
		where auth_email_outbox.expires_at<=statement_timestamp()`, kind, email, nullableUUID(userID))
	return err
}

func (s *Store) QueueEmailVerification(ctx context.Context, actor domain.User) error {
	tx, err := s.db.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	var email string
	var verified, recent bool
	if err := tx.QueryRow(ctx, `select u.email,u.email_verified_at is not null,
		exists(select 1 from email_verification_tokens t where t.user_id=u.id and t.created_at>clock_timestamp()-interval '1 minute')
		from users u where u.id=$1 and u.organization_id=$2 for update`, actor.ID, actor.OrganizationID).Scan(&email, &verified, &recent); err != nil {
		return err
	}
	if verified {
		return nil
	}
	if recent {
		return apperr.ErrConflict
	}
	if err := enqueueAuthEmail(ctx, tx, VerificationMail, email, actor.ID); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

type authEmailJob struct {
	id, email, userID string
	kind              AuthEmailKind
	createdAt         time.Time
	attempts          int
}

// ProcessAuthEmail claims one durable job. A lease lets another process retry after a crash.
func (s *Store) ProcessAuthEmail(ctx context.Context, kind AuthEmailKind, deliveryKey []byte, send func(context.Context, string, string) error) (bool, error) {
	job := authEmailJob{kind: kind}
	err := s.db.QueryRow(ctx, `with ready as (
		select id from auth_email_outbox where kind=$1 and available_at<=statement_timestamp() and expires_at>statement_timestamp()
		order by available_at,id limit 1 for update skip locked
	) update auth_email_outbox o set attempts=attempts+1,available_at=statement_timestamp()+interval '45 seconds'
	from ready where o.id=ready.id returning o.id::text,o.email,coalesce(o.user_id::text,''),o.created_at,o.attempts`, kind).
		Scan(&job.id, &job.email, &job.userID, &job.createdAt, &job.attempts)
	if errors.Is(err, pgx.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	// A keyed token is stable across retries. The database keeps only its SHA-256 hash.
	mac := hmac.New(sha256.New, deliveryKey)
	_, _ = mac.Write([]byte("repet-auth-email:" + string(kind) + ":" + job.id))
	token := base64.RawURLEncoding.EncodeToString(mac.Sum(nil))
	ready, err := s.prepareAuthEmail(ctx, job, platform.TokenHash(token))
	if err == nil && ready {
		err = send(ctx, job.email, token)
	}
	settleCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 3*time.Second)
	defer cancel()
	if err != nil {
		delay := min(60, 1<<min(job.attempts, 6))
		_, retryErr := s.db.Exec(settleCtx, `update auth_email_outbox
			set available_at=statement_timestamp()+$3::int*interval '1 second' where id=$1 and attempts=$2`, job.id, job.attempts, delay)
		return true, errors.Join(err, retryErr)
	}
	_, err = s.db.Exec(settleCtx, `delete from auth_email_outbox where id=$1 and attempts=$2`, job.id, job.attempts)
	return true, err
}

func (s *Store) prepareAuthEmail(ctx context.Context, job authEmailJob, hash string) (bool, error) {
	tx, err := s.db.Begin(ctx)
	if err != nil {
		return false, err
	}
	defer tx.Rollback(ctx)
	var userID string
	err = tx.QueryRow(ctx, `select id::text from users where organization_id=$1 and email=$2 and created_at<=$3
		and (($4::uuid is null and password_hash is not null) or (id=$4 and email_verified_at is null)) for update`,
		DefaultOrganizationID, job.email, job.createdAt, nullableUUID(job.userID)).Scan(&userID)
	if errors.Is(err, pgx.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	var issued bool
	err = tx.QueryRow(ctx, `select issued_at is not null from auth_email_outbox where id=$1 and attempts=$2 and expires_at>statement_timestamp() for update`, job.id, job.attempts).Scan(&issued)
	if errors.Is(err, pgx.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	if issued {
		return authEmailTokenActive(ctx, tx, job, userID, hash)
	}
	window := time.Hour
	if job.kind == PasswordResetMail {
		window = 30 * time.Minute
		issued, err = insertResetToken(ctx, tx, userID, job.id, hash)
	} else {
		var rows int64
		rows, err = insertVerificationToken(ctx, tx, userID, job.email, hash)
		issued = rows == 1
	}
	if err != nil || !issued {
		return false, err
	}
	if _, err = tx.Exec(ctx, `update auth_email_outbox set issued_at=clock_timestamp(),
		expires_at=least(expires_at,clock_timestamp()+$2::int*interval '1 second') where id=$1`, job.id, int(window.Seconds())); err != nil {
		return false, err
	}
	return true, tx.Commit(ctx)
}

func insertVerificationToken(ctx context.Context, tx pgx.Tx, userID, email, hash string) (int64, error) {
	result, err := tx.Exec(ctx, `insert into email_verification_tokens(user_id,email,token_hash) values($1,$2,$3)
		on conflict(user_id) do update set email=excluded.email,token_hash=excluded.token_hash,
		created_at=clock_timestamp(),expires_at=clock_timestamp()+interval '1 hour',used_at=null
		where email_verification_tokens.created_at<=clock_timestamp()-interval '1 minute'`, userID, email, hash)
	return result.RowsAffected(), err
}

func authEmailTokenActive(ctx context.Context, tx pgx.Tx, job authEmailJob, userID, hash string) (bool, error) {
	var query string
	if job.kind == PasswordResetMail {
		query = `select exists(select 1 from password_reset_tokens where id=$3::uuid and user_id=$1 and token_hash=$2 and used_at is null and expires_at>clock_timestamp())`
	} else {
		query = `select exists(select 1 from email_verification_tokens where user_id=$1 and token_hash=$2 and used_at is null and expires_at>clock_timestamp())`
	}
	args := []any{userID, hash}
	if job.kind == PasswordResetMail {
		args = append(args, job.id)
	}
	var active bool
	err := tx.QueryRow(ctx, query, args...).Scan(&active)
	return active, err
}
