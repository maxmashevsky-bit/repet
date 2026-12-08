package store

import (
	"context"
	"encoding/base64"
	"errors"
	"strings"

	"github.com/jackc/pgx/v5"

	"tutor-platform/services/core/internal/apperr"
	"tutor-platform/services/core/internal/domain"
	"tutor-platform/services/core/internal/platform"
)

// IssueTutorInvite is only called by the operator command. For a pending invite,
// reissuing invalidates the previous link and retains eligibility for its applicant.
func (s *Store) IssueTutorInvite(ctx context.Context, email string) (string, error) {
	email = strings.ToLower(strings.TrimSpace(email))
	if !validEmail(email) {
		return "", apperr.ErrBadRequest
	}
	id, err := platform.NewUUID()
	if err != nil {
		return "", err
	}
	token, err := platform.RandomToken(32)
	if err != nil {
		return "", err
	}
	tx, err := s.db.Begin(ctx)
	if err != nil {
		return "", err
	}
	defer tx.Rollback(ctx)
	if err := lockRegistrationEmail(ctx, tx, email); err != nil {
		return "", err
	}
	var inviteID string
	err = tx.QueryRow(ctx, `
		insert into tutor_invitations (id, organization_id, email, token_hash, expires_at)
		select $1, $2, $3, $4, clock_timestamp() + interval '7 days'
		where not exists (
			select 1 from users u
			where u.organization_id=$2 and u.email=$3 and (
				u.role<>'student' or not exists (
					select 1 from tutor_invitations i
					where i.organization_id=$2 and i.email=$3 and i.accepted_at is null
					and u.created_at >= i.created_at
				)
			)
		)
		on conflict (organization_id, email) do update
		set token_hash=excluded.token_hash, expires_at=excluded.expires_at
		where tutor_invitations.accepted_at is null
		returning id::text
	`, id, DefaultOrganizationID, email, platform.TokenHash(token)).Scan(&inviteID)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", apperr.ErrConflict
	}
	if err != nil {
		return "", err
	}
	if err := auditTutorInvite(ctx, tx, DefaultOrganizationID, "", inviteID, "identity.tutor_invitation_issued"); err != nil {
		return "", err
	}
	if err := tx.Commit(ctx); err != nil {
		return "", err
	}
	return token, nil
}

func (s *Store) AcceptTutorInvite(ctx context.Context, actor domain.User, token, sessionToken, userAgent, ip string) (domain.User, string, error) {
	if len(token) != base64.RawURLEncoding.EncodedLen(32) {
		return domain.User{}, "", apperr.ErrBadRequest
	}
	if decoded, err := base64.RawURLEncoding.Strict().DecodeString(token); err != nil || len(decoded) != 32 {
		return domain.User{}, "", apperr.ErrBadRequest
	}
	tx, err := s.db.Begin(ctx)
	if err != nil {
		return domain.User{}, "", err
	}
	defer tx.Rollback(ctx)

	// Read the account under lock, since authentication used a snapshot from before this transaction.
	var user domain.User
	err = tx.QueryRow(ctx, `
		select id::text, organization_id::text, email, display_name, role, timezone, locale,
		       created_at, email_verified_at is not null
		from users where id=$1 and organization_id=$2 for update
	`, actor.ID, actor.OrganizationID).Scan(&user.ID, &user.OrganizationID, &user.Email, &user.DisplayName,
		&user.Role, &user.Timezone, &user.Locale, &user.CreatedAt, &user.EmailVerified)
	if errors.Is(err, pgx.ErrNoRows) || err == nil && !user.EmailVerified {
		return domain.User{}, "", apperr.ErrForbidden
	}
	if err != nil {
		return domain.User{}, "", err
	}
	if _, err := lockActiveAccountSession(ctx, tx, actor, sessionToken); err != nil {
		return domain.User{}, "", err
	}

	var id, acceptedBy string
	var valid, eligible bool
	err = tx.QueryRow(ctx, `
		select id::text, coalesce(accepted_by::text,''), expires_at>clock_timestamp(), created_at<=$4
		from tutor_invitations where token_hash=$1 and organization_id=$2 and email=$3 for update
	`, platform.TokenHash(token), user.OrganizationID, user.Email, user.CreatedAt).Scan(&id, &acceptedBy, &valid, &eligible)
	if errors.Is(err, pgx.ErrNoRows) || err == nil && !valid {
		return domain.User{}, "", apperr.ErrNotFound
	}
	if err != nil {
		return domain.User{}, "", err
	}
	if acceptedBy == user.ID && user.Role == domain.RoleTutor {
		return actor, "", nil
	}
	if acceptedBy != "" || !eligible || user.Role != domain.RoleStudent {
		return domain.User{}, "", apperr.ErrInvalidState
	}
	if _, err := tx.Exec(ctx, `update users set role='tutor', updated_at=clock_timestamp() where id=$1`, user.ID); err != nil {
		return domain.User{}, "", err
	}
	if _, err := tx.Exec(ctx, `insert into tutor_profiles (user_id) values ($1) on conflict do nothing`, user.ID); err != nil {
		return domain.User{}, "", err
	}
	if _, err := tx.Exec(ctx, `update tutor_invitations set accepted_by=$1, accepted_at=clock_timestamp() where id=$2`, user.ID, id); err != nil {
		return domain.User{}, "", err
	}
	if err := auditTutorInvite(ctx, tx, user.OrganizationID, user.ID, id, "identity.tutor_invitation_accepted"); err != nil {
		return domain.User{}, "", err
	}
	user.Role = domain.RoleTutor
	user.MFAEnabled, user.SessionMFA = actor.MFAEnabled, actor.SessionMFA
	// The role-change trigger revoked the previous sessions, including the promotion request.
	rotated, err := createSession(ctx, tx, user, userAgent, ip)
	if err != nil {
		return domain.User{}, "", err
	}
	if err := tx.Commit(ctx); err != nil {
		return domain.User{}, "", err
	}
	return user, rotated, nil
}

func auditTutorInvite(ctx context.Context, tx pgx.Tx, organizationID, actorID, inviteID, action string) error {
	_, err := tx.Exec(ctx, `
		insert into audit_events (id, organization_id, actor_id, action, resource_type, resource_id)
		values (gen_random_uuid(), $1, $2, $3, 'tutor_invitation', $4)
	`, organizationID, nullableUUID(actorID), action, inviteID)
	return err
}

// Serialize initial invitation issuance with signup for this address in the default organization.
func lockRegistrationEmail(ctx context.Context, tx pgx.Tx, email string) error {
	_, err := tx.Exec(ctx, `select pg_advisory_xact_lock(hashtextextended($1, 1524))`, email)
	return err
}
