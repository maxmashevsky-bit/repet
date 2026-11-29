package store

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"

	"tutor-platform/services/core/internal/apperr"
	"tutor-platform/services/core/internal/domain"
)

// TelegramBridgeTutor resolves the configured local account afresh on every bot request.
func (s *Store) TelegramBridgeTutor(ctx context.Context, email string) (domain.User, error) {
	var u domain.User
	err := s.db.QueryRow(ctx, `
		select id::text, organization_id::text, email, role, email_verified_at is not null
		from users where organization_id=$1 and email=$2 and role='tutor' and email_verified_at is not null
	`, DefaultOrganizationID, email).Scan(&u.ID, &u.OrganizationID, &u.Email, &u.Role, &u.EmailVerified)
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.User{}, apperr.ErrForbidden
	}
	return u, err
}
