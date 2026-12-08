package store

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"encoding/base32"
	"encoding/hex"
	"errors"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"tutor-platform/services/core/internal/apperr"
	"tutor-platform/services/core/internal/auth"
	"tutor-platform/services/core/internal/domain"
	"tutor-platform/services/core/internal/platform"
)

func (s *Store) StartMFAEnrollment(ctx context.Context, actor domain.User, token, password string, key []byte) (string, error) {
	if !actor.Role.Privileged() || !actor.EmailVerified || len(key) != 32 {
		return "", apperr.ErrForbidden
	}
	var passwordHash string
	if err := s.db.QueryRow(ctx, `select coalesce(password_hash,'') from users where id=$1 and organization_id=$2`, actor.ID, actor.OrganizationID).Scan(&passwordHash); err != nil {
		return "", err
	}
	if !validPasswordHash(passwordHash, password) {
		return "", apperr.ErrUnauthorized
	}
	secret := make([]byte, 20)
	if _, err := rand.Read(secret); err != nil {
		return "", err
	}
	encrypted, err := sealMFASecret(key, actor.ID, secret)
	if err != nil {
		return "", err
	}
	tx, err := s.db.Begin(ctx)
	if err != nil {
		return "", err
	}
	defer tx.Rollback(ctx)
	var currentHash string
	if err = lockMFAAccount(ctx, tx, &actor, &currentHash); err != nil {
		return "", err
	}
	if currentHash != passwordHash {
		return "", apperr.ErrUnauthorized
	}
	sessionID, err := lockActiveAccountSession(ctx, tx, actor, token)
	if err != nil {
		return "", err
	}
	result, err := tx.Exec(ctx, `insert into account_totp(user_id,encrypted_secret,setup_session_id,setup_expires_at)
		values ($1,$2,$3,clock_timestamp()+interval '10 minutes')
		on conflict(user_id) do update set encrypted_secret=excluded.encrypted_secret,setup_session_id=excluded.setup_session_id,
			setup_expires_at=excluded.setup_expires_at where account_totp.enabled_at is null`, actor.ID, encrypted, sessionID)
	if err != nil {
		return "", err
	}
	if result.RowsAffected() != 1 {
		return "", apperr.ErrConflict
	}
	if err := tx.Commit(ctx); err != nil {
		return "", err
	}
	return base32.StdEncoding.WithPadding(base32.NoPadding).EncodeToString(secret), nil
}

func (s *Store) ConfirmMFAEnrollment(ctx context.Context, actor domain.User, token, code string, key []byte, userAgent, ip string) (string, []string, error) {
	if !actor.Role.Privileged() || !actor.EmailVerified || len(key) != 32 {
		return "", nil, apperr.ErrForbidden
	}
	tx, err := s.db.Begin(ctx)
	if err != nil {
		return "", nil, err
	}
	defer tx.Rollback(ctx)
	var ignoredPasswordHash string
	if err = lockMFAAccount(ctx, tx, &actor, &ignoredPasswordHash); err != nil {
		return "", nil, err
	}
	sessionID, err := lockActiveAccountSession(ctx, tx, actor, token)
	if err != nil {
		return "", nil, err
	}
	var encrypted []byte
	err = tx.QueryRow(ctx, `select encrypted_secret from account_totp where user_id=$1 and setup_session_id=$2
		and enabled_at is null and setup_expires_at>clock_timestamp() for update`, actor.ID, sessionID).Scan(&encrypted)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", nil, apperr.ErrInvalidState
	}
	if err != nil {
		return "", nil, err
	}
	secret, err := openMFASecret(key, actor.ID, encrypted)
	if err != nil {
		return "", nil, err
	}
	counter, valid := auth.VerifyTOTP(secret, code, time.Now(), -1)
	if !valid {
		return "", nil, apperr.ErrUnauthorized
	}
	if _, err = tx.Exec(ctx, `update account_totp set enabled_at=clock_timestamp(), last_counter=$2,
		setup_session_id=null,setup_expires_at=null where user_id=$1`, actor.ID, counter); err != nil {
		return "", nil, err
	}
	codes, err := issueMFARecoveryCodes(ctx, tx, actor.ID)
	if err != nil {
		return "", nil, err
	}
	if _, err := tx.Exec(ctx, `update sessions set revoked_at=clock_timestamp() where user_id=$1 and revoked_at is null`, actor.ID); err != nil {
		return "", nil, err
	}
	actor.SessionMFA = true
	newToken, err := createSession(ctx, tx, actor, userAgent, ip)
	if err != nil {
		return "", nil, err
	}
	if err = insertAudit(ctx, tx, actor, "identity.mfa_enabled", "user", actor.ID, nil); err != nil {
		return "", nil, err
	}
	return newToken, codes, tx.Commit(ctx)
}

func lockMFAAccount(ctx context.Context, tx pgx.Tx, actor *domain.User, passwordHash *string) error {
	err := tx.QueryRow(ctx, `select coalesce(password_hash,''),role,email_verified_at is not null
		from users where id=$1 and organization_id=$2 for update`, actor.ID, actor.OrganizationID).
		Scan(passwordHash, &actor.Role, &actor.EmailVerified)
	if errors.Is(err, pgx.ErrNoRows) || err == nil && (!actor.Role.Privileged() || !actor.EmailVerified) {
		return apperr.ErrForbidden
	}
	return err
}

func lockActiveAccountSession(ctx context.Context, tx pgx.Tx, actor domain.User, token string) (string, error) {
	if token == "" {
		return "", apperr.ErrUnauthorized
	}
	var sessionID string
	err := tx.QueryRow(ctx, `select id::text from sessions where user_id=$1 and organization_id=$2 and token_hash=$3
		and revoked_at is null and expires_at>clock_timestamp() for update`, actor.ID, actor.OrganizationID, platform.TokenHash(token)).Scan(&sessionID)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", apperr.ErrUnauthorized
	}
	return sessionID, err
}

func verifyLoginMFA(ctx context.Context, tx pgx.Tx, userID, code string, key []byte) (bool, error) {
	var encrypted []byte
	var lastCounter int64
	err := tx.QueryRow(ctx, `select encrypted_secret,last_counter from account_totp where user_id=$1 and enabled_at is not null for update`, userID).
		Scan(&encrypted, &lastCounter)
	if errors.Is(err, pgx.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	code = strings.TrimSpace(code)
	if code == "" {
		return false, apperr.ErrMFARequired
	}
	recoveryCode := strings.ToLower(strings.ReplaceAll(code, "-", ""))
	if len(recoveryCode) == mfaRecoveryCodeSize*2 {
		return useMFARecoveryCode(ctx, tx, userID, recoveryCode)
	}
	secret, err := openMFASecret(key, userID, encrypted)
	if err != nil {
		return false, err
	}
	counter, valid := auth.VerifyTOTP(secret, code, time.Now(), lastCounter)
	if !valid {
		return false, apperr.ErrUnauthorized
	}
	_, err = tx.Exec(ctx, `update account_totp set last_counter=$2 where user_id=$1`, userID, counter)
	return err == nil, err
}

const mfaRecoveryCodeSize = 10

func issueMFARecoveryCodes(ctx context.Context, tx pgx.Tx, userID string) ([]string, error) {
	codes := make([]string, 8)
	for i := range codes {
		var raw [mfaRecoveryCodeSize]byte
		if _, err := rand.Read(raw[:]); err != nil {
			return nil, err
		}
		code := hex.EncodeToString(raw[:])
		if _, err := tx.Exec(ctx, `insert into account_mfa_recovery_codes(user_id,code_hash) values ($1,$2)`, userID, platform.TokenHash(code)); err != nil {
			return nil, err
		}
		codes[i] = code[:5] + "-" + code[5:10] + "-" + code[10:15] + "-" + code[15:]
	}
	return codes, nil
}

func useMFARecoveryCode(ctx context.Context, tx pgx.Tx, userID, code string) (bool, error) {
	result, err := tx.Exec(ctx, `update account_mfa_recovery_codes set used_at=clock_timestamp()
		where user_id=$1 and code_hash=$2 and used_at is null`, userID, platform.TokenHash(code))
	if err == nil && result.RowsAffected() != 1 {
		return false, apperr.ErrUnauthorized
	}
	return err == nil, err
}

func sealMFASecret(key []byte, userID string, secret []byte) ([]byte, error) {
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	cipher, err := cipher.NewGCMWithRandomNonce(block)
	if err != nil {
		return nil, err
	}
	return cipher.Seal(nil, nil, secret, []byte(userID)), nil // #nosec G407 -- NewGCMWithRandomNonce generates and prepends the nonce and requires a nil nonce argument.
}

func openMFASecret(key []byte, userID string, encrypted []byte) ([]byte, error) {
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	cipher, err := cipher.NewGCMWithRandomNonce(block)
	if err != nil {
		return nil, err
	}
	return cipher.Open(nil, nil, encrypted, []byte(userID))
}
