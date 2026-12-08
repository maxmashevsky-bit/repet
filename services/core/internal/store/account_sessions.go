package store

import (
	"context"
	"log/slog"
	"time"

	"tutor-platform/services/core/internal/apperr"
	"tutor-platform/services/core/internal/domain"
	"tutor-platform/services/core/internal/platform"
)

type AccountSession struct {
	ID        string    `json:"id"`
	CreatedAt time.Time `json:"created_at"`
	ExpiresAt time.Time `json:"expires_at"`
	Current   bool      `json:"current"`
}

func (s *Store) AccountSessions(ctx context.Context, actor domain.User, token string, offset int) (domain.CatalogPage[AccountSession], error) {
	return catalogJSON[domain.CatalogPage[AccountSession]](ctx, s.db, `with sessions_for_actor as (
		select id,created_at,expires_at,token_hash=$3 as current
		from sessions where organization_id=$1 and user_id=$2 and revoked_at is null and expires_at>statement_timestamp()
	) select jsonb_build_object('items',coalesce((select jsonb_agg(to_jsonb(i) order by current desc,created_at desc,id)
		from (select * from sessions_for_actor order by current desc,created_at desc,id limit 20 offset $4) i),'[]'::jsonb),
		'total',(select count(*) from sessions_for_actor),'limit',20,'offset',$4::int)`,
		actor.OrganizationID, actor.ID, platform.TokenHash(token), offset)
}

func (s *Store) RevokeOtherAccountSessions(ctx context.Context, actor domain.User, token, sessionID string) error {
	if sessionID != "" && !platform.ValidUUID(sessionID) {
		return apperr.ErrBadRequest
	}
	if token == "" {
		return apperr.ErrUnauthorized
	}
	tx, err := s.db.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	result, err := tx.Exec(ctx, `update sessions set revoked_at=statement_timestamp()
		where organization_id=$1 and user_id=$2 and revoked_at is null and expires_at>statement_timestamp()
		and token_hash<>$3 and (nullif($4,'') is null or id=nullif($4,'')::uuid)`, actor.OrganizationID, actor.ID, platform.TokenHash(token), sessionID)
	if err != nil {
		return err
	}
	if sessionID != "" && result.RowsAffected() == 0 {
		return apperr.ErrNotFound
	}
	if result.RowsAffected() > 0 {
		if err := insertAudit(ctx, tx, actor, "identity.sessions_revoked", "session", sessionID, map[string]any{"count": result.RowsAffected()}); err != nil {
			return err
		}
	}
	return tx.Commit(ctx)
}

func (s *Store) RunAuthCleanup(ctx context.Context, log *slog.Logger) {
	timer := time.NewTicker(15 * time.Minute)
	defer timer.Stop()
	for {
		started := time.Now()
		cleanupCtx, cancel := context.WithTimeout(ctx, 15*time.Second)
		err := s.cleanExpiredAuthData(cleanupCtx)
		s.recordBackgroundJob(authCleanup, started, err)
		if err != nil && ctx.Err() == nil {
			log.Warn("expired account data cleanup failed")
		}
		cancel()
		select {
		case <-ctx.Done():
			return
		case <-timer.C:
		}
	}
}

func (s *Store) cleanExpiredAuthData(ctx context.Context) error {
	_, err := s.db.Exec(ctx, `with expired_sessions as (
		select id from sessions where expires_at<=statement_timestamp()
		order by expires_at limit 1000 for update skip locked
	), expired_resets as (
		select id from password_reset_tokens where expires_at<=statement_timestamp()
		order by expires_at limit 1000 for update skip locked
	), expired_verifications as (
		select user_id from email_verification_tokens where expires_at<=statement_timestamp()
		order by expires_at limit 1000 for update skip locked
	), expired_mail as (
		select id from auth_email_outbox where expires_at<=statement_timestamp()
		order by expires_at limit 1000 for update skip locked
	), expired_login_attempts as (
		select subject_hash from auth_login_attempts where expires_at<=statement_timestamp()
		order by expires_at limit 1000 for update skip locked
	), sessions_deleted as (delete from sessions where id in (select id from expired_sessions) returning id),
	resets_deleted as (delete from password_reset_tokens where id in (select id from expired_resets) returning id),
	mail_deleted as (delete from auth_email_outbox where id in (select id from expired_mail) returning id),
	login_attempts_deleted as (delete from auth_login_attempts where subject_hash in (select subject_hash from expired_login_attempts) returning subject_hash)
	delete from email_verification_tokens where user_id in (select user_id from expired_verifications)`)
	if err != nil {
		return err
	}
	for {
		batch, err := s.db.Exec(ctx, cleanupAuthLimitsSQL)
		if err != nil {
			return err
		}
		if batch.RowsAffected() < 100 {
			return nil
		}
	}
}
