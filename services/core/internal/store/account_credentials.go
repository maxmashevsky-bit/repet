package store

import (
	"context"
	"errors"
	"log/slog"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"golang.org/x/crypto/bcrypt"

	"tutor-platform/services/core/internal/apperr"
	"tutor-platform/services/core/internal/domain"
	"tutor-platform/services/core/internal/platform"
)

const SessionCookieName = "repet_session"

func (s *Store) RegisterUser(ctx context.Context, email, displayName, password string, role domain.Role, userAgent, ipAddress string) (domain.User, string, error) {
	return s.registerUser(ctx, email, displayName, password, role, userAgent, ipAddress, false, false)
}

func (s *Store) RegisterStudentWithConsent(ctx context.Context, email, displayName, password, userAgent, ipAddress string) (domain.User, string, error) {
	return s.registerUser(ctx, email, displayName, password, domain.RoleStudent, userAgent, ipAddress, true, false)
}

func (s *Store) RegisterStudentWithVerification(ctx context.Context, email, displayName, password, userAgent, ipAddress string) (domain.User, string, error) {
	return s.registerUser(ctx, email, displayName, password, domain.RoleStudent, userAgent, ipAddress, true, true)
}

func (s *Store) registerUser(ctx context.Context, email, displayName, password string, role domain.Role, userAgent, ipAddress string, consent, verify bool) (domain.User, string, error) {
	email = strings.ToLower(strings.TrimSpace(email))
	displayName = strings.TrimSpace(displayName)
	if !validEmail(email) || displayName == "" || len(displayName) > 120 || len(password) < 8 || len(password) > 72 || !role.Valid() || role == domain.RoleAdmin {
		return domain.User{}, "", apperr.ErrBadRequest
	}
	hash, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.DefaultCost)
	if err != nil {
		return domain.User{}, "", err
	}
	id, err := platform.NewUUID()
	if err != nil {
		return domain.User{}, "", err
	}
	token, err := platform.RandomToken(32)
	if err != nil {
		return domain.User{}, "", err
	}
	sessionID, err := platform.NewUUID()
	if err != nil {
		return domain.User{}, "", err
	}
	tx, err := s.db.Begin(ctx)
	if err != nil {
		return domain.User{}, "", err
	}
	defer tx.Rollback(ctx)
	if err := lockRegistrationEmail(ctx, tx, email); err != nil {
		return domain.User{}, "", err
	}
	_, err = tx.Exec(ctx, `
		insert into users (id, organization_id, email, display_name, role, password_hash, created_at, updated_at)
		values ($1, $2, $3, $4, $5, $6, statement_timestamp(), statement_timestamp())
	`, id, DefaultOrganizationID, email, displayName, string(role), string(hash))
	if err != nil {
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.Code == "23505" {
			return domain.User{}, "", apperr.ErrConflict
		}
		return domain.User{}, "", err
	}
	if role == domain.RoleTutor {
		if _, err := tx.Exec(ctx, `insert into tutor_profiles(user_id) values($1)`, id); err != nil {
			return domain.User{}, "", err
		}
	} else {
		if _, err := tx.Exec(ctx, `insert into student_profiles(user_id) values($1)`, id); err != nil {
			return domain.User{}, "", err
		}
	}
	if _, err := tx.Exec(ctx, `insert into sessions (id, organization_id, user_id, token_hash, user_agent, ip_address, expires_at) values ($1,$2,$3,$4,$5,$6,$7)`, sessionID, DefaultOrganizationID, id, platform.TokenHash(token), limit(userAgent, 240), limit(ipAddress, 80), time.Now().UTC().Add(14*24*time.Hour)); err != nil {
		return domain.User{}, "", err
	}
	if consent {
		if _, err := tx.Exec(ctx, `insert into account_policy_consents(user_id,terms_version,privacy_version) values($1,$2,$3)`, id, termsVersion, privacyVersion); err != nil {
			return domain.User{}, "", err
		}
	}
	if verify {
		if err := enqueueAuthEmail(ctx, tx, VerificationMail, email, id); err != nil {
			return domain.User{}, "", err
		}
	}
	if err := insertAudit(ctx, tx, domain.User{ID: id, OrganizationID: DefaultOrganizationID}, "identity.user_registered", "user", id, nil); err != nil {
		return domain.User{}, "", err
	}
	if err := tx.Commit(ctx); err != nil {
		return domain.User{}, "", err
	}
	user, err := s.GetUser(ctx, id)
	if err != nil {
		return domain.User{}, "", err
	}
	return user, token, nil
}

func (s *Store) LoginUser(ctx context.Context, email, password, userAgent, ipAddress string) (domain.User, string, error) {
	return s.LoginWithMFA(ctx, email, password, userAgent, ipAddress, "", nil)
}

// Known and unknown accounts both perform one bcrypt comparison before a failed login.
const dummyPasswordHash = "$2a$10$N9qo8uLOickgx2ZMRZoMyeIjZAgcfl7p92ldGxad68LJZdL17lhWy" // #nosec G101 -- This fixture is compared for timing only and never authorizes login.

func (s *Store) LoginWithMFA(ctx context.Context, email, password, userAgent, ipAddress, code string, key []byte) (domain.User, string, error) {
	email = strings.ToLower(strings.TrimSpace(email))
	var user domain.User
	var passwordHash string
	err := s.db.QueryRow(ctx, `
		select id::text, organization_id::text, email, display_name, role, timezone, locale, created_at, coalesce(password_hash, ''), email_verified_at is not null
		from users
		where organization_id=$1 and email=$2
	`, DefaultOrganizationID, email).Scan(&user.ID, &user.OrganizationID, &user.Email, &user.DisplayName, &user.Role, &user.Timezone, &user.Locale, &user.CreatedAt, &passwordHash, &user.EmailVerified)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return domain.User{}, "", err
	}
	if !validPasswordHash(passwordHash, password) {
		if _, err := s.db.Exec(ctx, `insert into audit_events (id,organization_id,actor_id,action,resource_type,resource_id)
			select gen_random_uuid(),organization_id,id,'identity.login_failed','user',id
			from users where organization_id=$1 and id=nullif($2,'')::uuid`, DefaultOrganizationID, user.ID); err != nil {
			slog.Warn("could not record failed login audit event")
		}
		return domain.User{}, "", apperr.ErrUnauthorized
	}
	tx, err := s.db.Begin(ctx)
	if err != nil {
		return domain.User{}, "", err
	}
	defer tx.Rollback(ctx)
	var currentHash string
	if err = tx.QueryRow(ctx, `select coalesce(password_hash,''), role, email_verified_at is not null from users where id=$1 and organization_id=$2 for update`, user.ID, user.OrganizationID).Scan(&currentHash, &user.Role, &user.EmailVerified); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return domain.User{}, "", apperr.ErrUnauthorized
		}
		return domain.User{}, "", err
	}
	// Password verification is expensive; only recheck its identity under the reset lock.
	if currentHash != passwordHash {
		return domain.User{}, "", apperr.ErrUnauthorized
	}
	user.MFAEnabled, err = verifyLoginMFA(ctx, tx, user.ID, code, key)
	if err != nil {
		return domain.User{}, "", err
	}
	user.SessionMFA = user.MFAEnabled
	token, err := createSession(ctx, tx, user, userAgent, ipAddress)
	if err != nil {
		return domain.User{}, "", err
	}
	if err := insertAudit(ctx, tx, user, "identity.login_succeeded", "session", "", nil); err != nil {
		return domain.User{}, "", err
	}
	if err = tx.Commit(ctx); err != nil {
		return domain.User{}, "", err
	}
	return user, token, nil
}

func validPasswordHash(passwordHash, password string) bool {
	valid := passwordHash != "" && len(password) <= 72
	if !valid {
		passwordHash, password = dummyPasswordHash, "invalid login"
	}
	match := bcrypt.CompareHashAndPassword([]byte(passwordHash), []byte(password)) == nil
	return valid && match
}

func (s *Store) IssuePasswordReset(ctx context.Context, email string) (string, string, error) {
	email = strings.ToLower(strings.TrimSpace(email))
	if !validEmail(email) {
		return "", "", apperr.ErrBadRequest
	}
	tx, err := s.db.Begin(ctx)
	if err != nil {
		return "", "", err
	}
	defer tx.Rollback(ctx)
	var userID string
	err = tx.QueryRow(ctx, `select id::text from users where organization_id=$1 and email=$2 and password_hash is not null for update`, DefaultOrganizationID, email).Scan(&userID)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", "", nil
	}
	if err != nil {
		return "", "", err
	}
	token, err := platform.RandomToken(32)
	if err != nil {
		return "", "", err
	}
	id, err := platform.NewUUID()
	if err != nil {
		return "", "", err
	}
	issued, err := insertResetToken(ctx, tx, userID, id, platform.TokenHash(token))
	if err != nil || !issued {
		return "", "", err
	}
	if err = tx.Commit(ctx); err != nil {
		return "", "", err
	}
	return token, email, nil
}

func insertResetToken(ctx context.Context, db sessionWriter, userID, id, hash string) (bool, error) {
	result, err := db.Exec(ctx, `insert into password_reset_tokens (id, user_id, token_hash, expires_at, created_at)
		select $1,$2,$3,clock_timestamp()+interval '30 minutes',clock_timestamp()
		where not exists (select 1 from password_reset_tokens where user_id=$2 and created_at>clock_timestamp()-interval '1 minute')`, id, userID, hash)
	return result.RowsAffected() == 1, err
}

func (s *Store) ResetPassword(ctx context.Context, token, password string) error {
	if len(token) < 32 || len(token) > 128 || len(password) < 8 || len(password) > 72 {
		return apperr.ErrBadRequest
	}
	hash, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.DefaultCost)
	if err != nil {
		return err
	}
	var userID string
	tokenHash := platform.TokenHash(token)
	err = s.db.QueryRow(ctx, `select user_id::text from password_reset_tokens where token_hash=$1 and used_at is null and expires_at>clock_timestamp()`, tokenHash).Scan(&userID)
	if errors.Is(err, pgx.ErrNoRows) {
		return apperr.ErrInvalidState
	}
	if err != nil {
		return err
	}
	tx, err := s.db.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	var lockedUserID, organizationID string
	if err = tx.QueryRow(ctx, `select id::text,organization_id::text from users where id=$1 for update`, userID).Scan(&lockedUserID, &organizationID); err != nil {
		return err
	}
	err = tx.QueryRow(ctx, `select user_id::text from password_reset_tokens where token_hash=$1 and user_id=$2 and used_at is null and expires_at>clock_timestamp() for update`, tokenHash, lockedUserID).Scan(&userID)
	if errors.Is(err, pgx.ErrNoRows) {
		return apperr.ErrInvalidState
	}
	if err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `update users set password_hash=$1, updated_at=now() where id=$2`, string(hash), userID); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `update sessions set revoked_at=now() where user_id=$1 and revoked_at is null`, userID); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `update password_reset_tokens set used_at=now() where user_id=$1 and used_at is null`, userID); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `delete from auth_email_outbox where kind='password_reset' and email=(select email from users where id=$1)`, userID); err != nil {
		return err
	}
	if err := insertAudit(ctx, tx, domain.User{ID: userID, OrganizationID: organizationID}, "identity.password_reset", "user", userID, nil); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

func (s *Store) CreateSession(ctx context.Context, user domain.User, userAgent, ipAddress string) (string, error) {
	return createSession(ctx, s.db, user, userAgent, ipAddress)
}

type sessionWriter interface {
	Exec(context.Context, string, ...any) (pgconn.CommandTag, error)
}

func createSession(ctx context.Context, db sessionWriter, user domain.User, userAgent, ipAddress string) (string, error) {
	id, err := platform.NewUUID()
	if err != nil {
		return "", err
	}
	token, err := platform.RandomToken(32)
	if err != nil {
		return "", err
	}
	_, err = db.Exec(ctx, `
		insert into sessions (id, organization_id, user_id, token_hash, user_agent, ip_address, expires_at, mfa_verified_at)
		values ($1, $2, $3, $4, $5, $6, $7, case when $8 then clock_timestamp() end)
	`, id, user.OrganizationID, user.ID, platform.TokenHash(token), limit(userAgent, 240), limit(ipAddress, 80), time.Now().UTC().Add(14*24*time.Hour), user.SessionMFA)
	return token, err
}

func (s *Store) UserBySessionToken(ctx context.Context, token string) (domain.User, error) {
	if token == "" {
		return domain.User{}, apperr.ErrUnauthorized
	}
	row := s.db.QueryRow(ctx, `
		select u.id::text, u.organization_id::text, u.email, u.display_name, u.role, u.timezone, u.locale, u.created_at, u.email_verified_at is not null,
		       exists(select 1 from account_totp m where m.user_id=u.id and m.enabled_at is not null), s.mfa_verified_at is not null
		from sessions s
		join users u on u.id=s.user_id and u.organization_id=s.organization_id
		where s.token_hash=$1 and s.revoked_at is null and s.expires_at > now()
	`, platform.TokenHash(token))
	var user domain.User
	if err := row.Scan(&user.ID, &user.OrganizationID, &user.Email, &user.DisplayName, &user.Role, &user.Timezone, &user.Locale, &user.CreatedAt, &user.EmailVerified, &user.MFAEnabled, &user.SessionMFA); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return domain.User{}, apperr.ErrUnauthorized
		}
		return domain.User{}, err
	}
	return user, nil
}

func (s *Store) RevokeSession(ctx context.Context, token string) error {
	if token == "" {
		return nil
	}
	_, err := s.db.Exec(ctx, `with revoked as (
		update sessions set revoked_at=now() where token_hash=$1 and revoked_at is null returning id,organization_id,user_id
	) insert into audit_events(id,organization_id,actor_id,action,resource_type,resource_id)
		select gen_random_uuid(),organization_id,user_id,'identity.logged_out','session',id from revoked`, platform.TokenHash(token))
	return err
}
