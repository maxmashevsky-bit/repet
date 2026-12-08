package store

import (
	"context"
	"errors"
	"strings"

	"github.com/jackc/pgx/v5"
	"tutor-platform/services/core/internal/apperr"
	"tutor-platform/services/core/internal/domain"
	"tutor-platform/services/core/internal/platform"
)

func (s *Store) VerifyEmail(ctx context.Context, actor domain.User, token string) error {
	token = strings.TrimSpace(token)
	if len(token) < 32 || len(token) > 256 {
		return apperr.ErrBadRequest
	}
	tx, err := s.db.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	var email string
	var verified bool
	if err = tx.QueryRow(ctx, `select email,email_verified_at is not null from users where id=$1 and organization_id=$2 for update`, actor.ID, actor.OrganizationID).Scan(&email, &verified); err != nil {
		return err
	}
	var valid bool
	err = tx.QueryRow(ctx, `select email=$3 and expires_at>clock_timestamp() from email_verification_tokens where user_id=$1 and token_hash=$2 for update`, actor.ID, platform.TokenHash(token), email).Scan(&valid)
	if errors.Is(err, pgx.ErrNoRows) || err == nil && !valid {
		return apperr.ErrBadRequest
	}
	if err != nil {
		return err
	}
	if _, err = tx.Exec(ctx, `update users set email_verified_at=coalesce(email_verified_at,clock_timestamp()) where id=$1`, actor.ID); err != nil {
		return err
	}
	if _, err = tx.Exec(ctx, `update email_verification_tokens set used_at=coalesce(used_at,clock_timestamp()) where user_id=$1`, actor.ID); err != nil {
		return err
	}
	if _, err = tx.Exec(ctx, `delete from auth_email_outbox where kind='verify_email' and user_id=$1`, actor.ID); err != nil {
		return err
	}
	if !verified {
		if err := insertAudit(ctx, tx, actor, "identity.email_verified", "user", actor.ID, nil); err != nil {
			return err
		}
	}
	return tx.Commit(ctx)
}
