package store

import (
	"context"
	"errors"
	"regexp"
	"sort"

	"github.com/jackc/pgx/v5"

	"tutor-platform/services/core/internal/apperr"
	"tutor-platform/services/core/internal/domain"
	"tutor-platform/services/core/internal/platform"
)

var erasurePolicyVersion = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,63}$`)

// ProcessApprovedAccountDeletion is an operator-only account anonymization step.
// The operator checks the governing policy and shared records before calling it.
func (s *Store) ProcessApprovedAccountDeletion(ctx context.Context, userID, policyVersion string) (domain.AccountErasure, error) {
	entry := domain.AccountErasure{UserID: userID, PolicyVersion: policyVersion}
	if !platform.ValidUUID(userID) || !erasurePolicyVersion.MatchString(policyVersion) {
		return entry, apperr.ErrBadRequest
	}
	tx, err := s.db.Begin(ctx)
	if err != nil {
		return entry, err
	}
	defer tx.Rollback(ctx)
	err = tx.QueryRow(ctx, `select u.id::text,u.organization_id::text,clock_timestamp() from users u
		join account_deletion_requests d on d.user_id=u.id where u.id=$1 for update of u`, userID).
		Scan(&entry.UserID, &entry.OrganizationID, &entry.AppliedAt)
	if err != nil {
		return entry, catalogError(err)
	}
	existing, err := accountErasure(ctx, tx, entry.UserID)
	if err == nil {
		if existing.PolicyVersion != entry.PolicyVersion {
			return entry, apperr.ErrConflict
		}
		return existing, tx.Commit(ctx)
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		return entry, err
	}
	if err := eraseAccount(ctx, tx, entry); err != nil {
		return entry, err
	}
	return entry, tx.Commit(ctx)
}

func (s *Store) AccountErasures(ctx context.Context) ([]domain.AccountErasure, error) {
	rows, err := s.db.Query(ctx, `select user_id::text,organization_id::text,applied_at,policy_version
		from account_erasures order by user_id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	entries := make([]domain.AccountErasure, 0)
	for rows.Next() {
		entry, err := readErasure(rows)
		if err != nil {
			return nil, err
		}
		entries = append(entries, entry)
	}
	return entries, rows.Err()
}

func (s *Store) ReplayAccountErasures(ctx context.Context, entries []domain.AccountErasure) error {
	entries = append([]domain.AccountErasure(nil), entries...)
	sort.Slice(entries, func(i, j int) bool { return entries[i].UserID < entries[j].UserID })
	tx, err := s.db.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	for _, entry := range entries {
		if !platform.ValidUUID(entry.UserID) || !platform.ValidUUID(entry.OrganizationID) || entry.AppliedAt.IsZero() ||
			!erasurePolicyVersion.MatchString(entry.PolicyVersion) {
			return apperr.ErrBadRequest
		}
		if err := eraseAccount(ctx, tx, entry); err != nil {
			return err
		}
	}
	return tx.Commit(ctx)
}

func accountErasure(ctx context.Context, tx pgx.Tx, userID string) (domain.AccountErasure, error) {
	return readErasure(tx.QueryRow(ctx, `select user_id::text,organization_id::text,applied_at,policy_version
		from account_erasures where user_id=$1`, userID))
}

func readErasure(row pgx.Row) (out domain.AccountErasure, err error) {
	err = row.Scan(&out.UserID, &out.OrganizationID, &out.AppliedAt, &out.PolicyVersion)
	return out, err
}

func eraseAccount(ctx context.Context, tx pgx.Tx, entry domain.AccountErasure) error {
	var organization, email string
	err := tx.QueryRow(ctx, `select organization_id::text,email from users where id=$1 for update`,
		entry.UserID).Scan(&organization, &email)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return err
	}
	found := err == nil
	if found && organization != entry.OrganizationID {
		return apperr.ErrConflict
	}
	inserted, err := tx.Exec(ctx, `insert into account_erasures(user_id,organization_id,applied_at,policy_version)
		values ($1,$2,$3,$4) on conflict(user_id) do nothing`, entry.UserID, entry.OrganizationID, entry.AppliedAt, entry.PolicyVersion)
	if err != nil {
		return err
	}
	if inserted.RowsAffected() == 0 {
		existing, err := accountErasure(ctx, tx, entry.UserID)
		if err != nil {
			return err
		}
		if existing.OrganizationID != entry.OrganizationID || existing.PolicyVersion != entry.PolicyVersion ||
			!existing.AppliedAt.Equal(entry.AppliedAt) {
			return apperr.ErrConflict
		}
		return nil
	}
	if !found {
		return nil
	}
	if err := anonymizeAccount(ctx, tx, entry, email); err != nil {
		return err
	}
	_, err = tx.Exec(ctx, `insert into audit_events (id,organization_id,action,resource_type,resource_id)
		values(gen_random_uuid(),$1,'account.deletion_processed','user',$2)`, entry.OrganizationID, entry.UserID)
	return err
}

func anonymizeAccount(ctx context.Context, tx pgx.Tx, entry domain.AccountErasure, oldEmail string) error {
	id, org := entry.UserID, entry.OrganizationID
	anonymousEmail := "erased." + id + "@account.invalid"
	for _, query := range []string{
		`delete from account_totp where user_id=$1`,
		`delete from sessions where user_id=$1`,
		`delete from password_reset_tokens where user_id=$1`,
		`delete from email_verification_tokens where user_id=$1`,
		`delete from notifications where user_id=$1`,
		`delete from learning_telegram_deliveries where recipient_id=$1`,
		`delete from learning_vk_deliveries where recipient_id=$1`,
		`delete from learning_telegram_link_requests where account_id=$1`,
		`delete from learning_vk_link_requests where account_id=$1`,
		`delete from learning_telegram_preferences where account_id=$1`,
		`delete from learning_vk_preferences where account_id=$1`,
		`delete from learning_telegram_connections where account_id=$1`,
		`delete from learning_vk_connections where account_id=$1`,
		`update tutor_profiles set headline='' where user_id=$1`,
	} {
		if _, err := tx.Exec(ctx, query, id); err != nil {
			return err
		}
	}
	if _, err := tx.Exec(ctx, `delete from auth_email_outbox where user_id=$1 or (email=$2 and kind='password_reset' and $3::uuid=$4::uuid)`,
		id, oldEmail, org, DefaultOrganizationID); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `delete from guardian_links where organization_id=$1
		and (student_id=$2 or guardian_id=$2 or guardian_email=$3)`, org, id, oldEmail); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `update student_profiles p set guardian_email='' from users u
		where u.id=p.user_id and u.organization_id=$1 and (u.id=$2 or lower(p.guardian_email)=$3)`, org, id, oldEmail); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `update relations set status='ended',ended_at=$3
		where organization_id=$1 and (tutor_id=$2 or student_id=$2) and status='active'`, org, id, entry.AppliedAt); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `update invitations set status='revoked'
		where organization_id=$1 and tutor_id=$2 and status='pending'`, org, id); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `update invitations set student_email=$4,student_name='',
		status=case when status='pending' then 'revoked' else status end
		where organization_id=$1 and (accepted_by=$2 or student_email=$3)`, org, id, oldEmail, anonymousEmail); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `delete from tutor_invitations where organization_id=$1 and email=$2`, org, oldEmail); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `delete from tutor_application_telegram_connections where organization_id=$1 and recipient_email=$2`, org, oldEmail); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `update tutor_applications set recipient_email=$3,telegram_chat_id=null,
		telegram_available_at=null,telegram_waiting_for_chat=false
		where organization_id=$1 and recipient_email=$2`, org, oldEmail, anonymousEmail); err != nil {
		return err
	}
	_, err := tx.Exec(ctx, `update users set email=$2,display_name='Удалённый аккаунт',
		password_hash=null,email_verified_at=null,timezone='Europe/Moscow',locale='ru',updated_at=$3,erased_at=$3
		where id=$1`, id, anonymousEmail, entry.AppliedAt)
	return err
}
