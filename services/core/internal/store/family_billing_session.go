package store

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"
	"golang.org/x/crypto/bcrypt"

	"tutor-platform/services/core/internal/apperr"
	"tutor-platform/services/core/internal/domain"
	"tutor-platform/services/core/internal/platform"
)

var ErrInvalidBillingPassword = errors.New("invalid billing password")

const billingSession = `s.token_hash=$1 and s.user_id=$2 and s.organization_id=$3
	and s.revoked_at is null and s.expires_at>statement_timestamp()`

func (s *Store) ConfirmFamilyBillingSession(ctx context.Context, actor domain.User, token, password string) error {
	if token == "" {
		return apperr.ErrUnauthorized
	}
	tokenHash := platform.TokenHash(token)
	var passwordHash string
	err := s.db.QueryRow(ctx, `select coalesce(u.password_hash,'') from sessions s
		join users u on u.id=s.user_id and u.organization_id=s.organization_id where `+billingSession,
		tokenHash, actor.ID, actor.OrganizationID).Scan(&passwordHash)
	if errors.Is(err, pgx.ErrNoRows) {
		return apperr.ErrUnauthorized
	}
	if err != nil {
		return err
	}
	if passwordHash == "" || bcrypt.CompareHashAndPassword([]byte(passwordHash), []byte(password)) != nil {
		return ErrInvalidBillingPassword
	}
	// Recheck the hash and session after bcrypt. Password changes and logout invalidate the grant.
	result, err := s.db.Exec(ctx, `update sessions s set family_billing_verified_at=statement_timestamp()
		from users u where `+billingSession+` and u.id=s.user_id and u.organization_id=s.organization_id
		and u.password_hash=$4`, tokenHash, actor.ID, actor.OrganizationID, passwordHash)
	if err == nil && result.RowsAffected() != 1 {
		return apperr.ErrUnauthorized
	}
	return err
}

func (s *Store) FamilyBillingSessionConfirmed(ctx context.Context, actor domain.User, token string) (bool, error) {
	var confirmed bool
	err := s.db.QueryRow(ctx, `select exists (select 1 from sessions s where `+billingSession+`
		and s.family_billing_verified_at>statement_timestamp()-interval '5 minutes')`,
		platform.TokenHash(token), actor.ID, actor.OrganizationID).Scan(&confirmed)
	return confirmed, err
}
