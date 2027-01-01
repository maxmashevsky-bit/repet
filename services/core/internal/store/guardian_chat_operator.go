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

// SetGuardianChatGrant is used by the database operator tool. There is no
// product endpoint that can issue a grant, and repet_runtime cannot insert one.
func (s *Store) SetGuardianChatGrant(ctx context.Context, operatorID, relationID, linkID, reference, revokeID string) (string, error) {
	reference = strings.TrimSpace(reference)
	revoke := revokeID != ""
	if !platform.ValidUUID(operatorID) || !platform.ValidUUID(relationID) ||
		!platform.ValidUUID(linkID) || (revoke && !platform.ValidUUID(revokeID)) || reference == "" || len(reference) > 160 {
		return "", apperr.ErrBadRequest
	}
	tx, err := s.db.Begin(ctx)
	if err != nil {
		return "", err
	}
	defer tx.Rollback(ctx)
	operator := domain.User{ID: operatorID, Role: domain.RoleAdmin}
	if err = tx.QueryRow(ctx, `select organization_id::text from users
		where id=$1 and role='admin' and erased_at is null for share`, operatorID).Scan(&operator.OrganizationID); err != nil {
		return "", catalogError(err)
	}
	var studentID string
	if err = tx.QueryRow(ctx, `select student_id::text from relations
		where id=$1 and organization_id=$2 and ($3 or status='active') for share`,
		relationID, operator.OrganizationID, revoke).Scan(&studentID); err != nil {
		return "", catalogError(err)
	}
	var guardianID string
	if err = tx.QueryRow(ctx, `select guardian_id::text from guardian_links
		where id=$1 and organization_id=$2 and student_id=$3 and requested_by_relation_id=$4
		and ($5 or status='active' and student_confirmed_at is not null) for update`,
		linkID, operator.OrganizationID, studentID, relationID, revoke).Scan(&guardianID); err != nil {
		return "", catalogError(err)
	}

	var grantID string
	if revoke {
		err = tx.QueryRow(ctx, `update guardian_chat_grants set revoked_at=clock_timestamp()
			where relation_id=$1 and guardian_link_id=$2 and id=$3 and revoked_at is null returning id::text`,
			relationID, linkID, revokeID).Scan(&grantID)
	} else {
		err = tx.QueryRow(ctx, `insert into guardian_chat_grants(relation_id,guardian_link_id,guardian_id)
			values ($1,$2,$3) on conflict (relation_id,guardian_id) where revoked_at is null do nothing
			returning id::text`, relationID, linkID, guardianID).Scan(&grantID)
	}
	if errors.Is(err, pgx.ErrNoRows) {
		if revoke {
			err = tx.QueryRow(ctx, `select id::text from guardian_chat_grants where relation_id=$1
				and guardian_link_id=$2 and id=$3 and revoked_at is not null`,
				relationID, linkID, revokeID).Scan(&grantID)
		} else {
			err = tx.QueryRow(ctx, `select id::text from guardian_chat_grants where relation_id=$1
				and guardian_link_id=$2 and revoked_at is null`, relationID, linkID).Scan(&grantID)
		}
		if err != nil {
			return "", catalogError(err)
		}
		return grantID, tx.Commit(ctx)
	}
	if err != nil {
		return "", err
	}
	action := "guardian_chat.granted"
	if revoke {
		action = "guardian_chat.revoked"
	}
	if err := insertAudit(ctx, tx, operator, action, "guardian_chat_grant", grantID, map[string]any{"reference": reference}); err != nil {
		return "", err
	}
	return grantID, tx.Commit(ctx)
}
