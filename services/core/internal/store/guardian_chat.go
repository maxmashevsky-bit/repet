package store

import (
	"context"

	"github.com/jackc/pgx/v5"
	"tutor-platform/services/core/internal/apperr"
	"tutor-platform/services/core/internal/domain"
	"tutor-platform/services/core/internal/platform"
)

type GuardianChatContact struct {
	ID           string `json:"id"`
	GuardianName string `json:"guardian_name"`
	StudentName  string `json:"student_name"`
	TutorName    string `json:"tutor_name"`
	TutorID      string `json:"tutor_id"`
}

const guardianChatContactFrom = `from guardian_chat_grants grant_row
 join relations r on r.id=grant_row.relation_id and r.status='active'
 join guardian_links g on g.id=grant_row.guardian_link_id and g.status='active'
 join users guardian on guardian.id=grant_row.guardian_id and guardian.erased_at is null
 join users student on student.id=r.student_id and student.erased_at is null
 join users tutor on tutor.id=r.tutor_id and tutor.erased_at is null`

const guardianChatContactAccess = `grant_row.revoked_at is null and r.organization_id=$1
 and (($2='tutor' and r.tutor_id=$3) or ($2<>'admin' and guardian.id=$3))`

func (s *Store) GuardianChatContacts(ctx context.Context, actor domain.User) ([]GuardianChatContact, error) {
	return catalogJSON[[]GuardianChatContact](ctx, s.db, `
		select coalesce(jsonb_agg(to_jsonb(contact) order by student_name,guardian_name,id),'[]'::jsonb) from (
			select grant_row.id,guardian.display_name as guardian_name,student.display_name as student_name,
				tutor.display_name as tutor_name,tutor.id as tutor_id
			`+guardianChatContactFrom+` where `+guardianChatContactAccess+`
			order by student.display_name,guardian.display_name,grant_row.id limit 100
		) contact
	`, actor.OrganizationID, string(actor.Role), actor.ID)
}

// Lock the relation first, then the family link and grant. This matches the
// existing revocation transactions before the conversation row is locked.
func lockGuardianGrant(ctx context.Context, tx pgx.Tx, grantID, relationID string) error {
	var linkID string
	if err := tx.QueryRow(ctx, `select guardian_link_id::text from guardian_chat_grants where id=$1 and relation_id=$2`,
		grantID, relationID).Scan(&linkID); err != nil {
		return catalogError(err)
	}
	var active bool
	if err := tx.QueryRow(ctx, `select true from guardian_links where id=$1 and status='active' for share`, linkID).Scan(&active); err != nil {
		return catalogError(err)
	}
	err := tx.QueryRow(ctx, `select true from guardian_chat_grants where id=$1 and revoked_at is null for share`, grantID).Scan(&active)
	return catalogError(err)
}

func (s *Store) StartGuardianChat(ctx context.Context, actor domain.User, grantID string) (string, error) {
	if !platform.ValidUUID(grantID) {
		return "", apperr.ErrBadRequest
	}
	tx, err := s.db.Begin(ctx)
	if err != nil {
		return "", err
	}
	defer tx.Rollback(ctx)
	var relationID, tutorID, guardianID string
	err = tx.QueryRow(ctx, `select r.id::text,r.tutor_id::text,guardian.id::text
		`+guardianChatContactFrom+` where `+guardianChatContactAccess+` and grant_row.id=$4 for share of r`,
		actor.OrganizationID, string(actor.Role), actor.ID, grantID).Scan(&relationID, &tutorID, &guardianID)
	if err != nil {
		return "", catalogError(err)
	}
	if err := lockGuardianGrant(ctx, tx, grantID, relationID); err != nil {
		return "", err
	}
	if _, err := tx.Exec(ctx, `insert into conversations(id,organization_id,relation_id,tutor_id,student_id,guardian_chat_grant_id,guardian_id)
		values(gen_random_uuid(),$1,$2,$3,null,$4,$5) on conflict (guardian_chat_grant_id) do nothing`,
		actor.OrganizationID, relationID, tutorID, grantID, guardianID); err != nil {
		return "", catalogError(err)
	}
	var id string
	if err := tx.QueryRow(ctx, `select id::text from conversations where guardian_chat_grant_id=$1`, grantID).Scan(&id); err != nil {
		return "", catalogError(err)
	}
	return id, tx.Commit(ctx)
}
