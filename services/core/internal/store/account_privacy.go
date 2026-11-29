package store

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
	"tutor-platform/services/core/internal/domain"
)

// Versions identify the terms and privacy notice shown together on registration.
const termsVersion = "2026-11-29"
const privacyVersion = "2026-11-29"

type AccountPolicyConsent struct {
	TermsVersion   string    `json:"terms_version"`
	PrivacyVersion string    `json:"privacy_version"`
	AcceptedAt     time.Time `json:"accepted_at"`
}

func (s *Store) AccountPolicyConsents(ctx context.Context, actor domain.User) ([]AccountPolicyConsent, error) {
	return catalogJSON[[]AccountPolicyConsent](ctx, s.db, `select coalesce(jsonb_agg(to_jsonb(c) order by accepted_at),'[]'::jsonb) from (
		select a.terms_version,a.privacy_version,a.accepted_at from account_policy_consents a
		join users u on u.id=a.user_id where a.user_id=$1 and u.organization_id=$2
	) c`, actor.ID, actor.OrganizationID)
}

func (s *Store) RequestAccountDeletion(ctx context.Context, actor domain.User) error {
	_, err := s.db.Exec(ctx, `insert into account_deletion_requests(user_id)
		select id from users where id=$1 and organization_id=$2 on conflict(user_id) do nothing`, actor.ID, actor.OrganizationID)
	return err
}

func (s *Store) AccountDeletionRequestedAt(ctx context.Context, actor domain.User) (*time.Time, error) {
	var requested time.Time
	err := s.db.QueryRow(ctx, `select d.requested_at from account_deletion_requests d
		join users u on u.id=d.user_id where d.user_id=$1 and u.organization_id=$2`, actor.ID, actor.OrganizationID).Scan(&requested)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	return &requested, err
}
