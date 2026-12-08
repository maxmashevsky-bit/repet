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

func (s *Store) ListTutorRoster(ctx context.Context, actor domain.User, offset int) (domain.TutorRosterPage, error) {
	if actor.Role != domain.RoleTutor {
		return domain.TutorRosterPage{}, apperr.ErrForbidden
	}
	if offset < 0 || offset > 100000 {
		return domain.TutorRosterPage{}, apperr.ErrBadRequest
	}

	const pageSize = 25
	rows, err := s.db.Query(ctx, `
		select u.id::text, u.display_name, r.id::text
		from relations r join users u on u.id=r.student_id and u.organization_id=r.organization_id
		where r.organization_id=$1 and r.tutor_id=$2 and r.status='active' and u.role='student'
		order by r.created_at desc, r.id desc limit $3 offset $4
	`, actor.OrganizationID, actor.ID, pageSize+1, offset)
	if err != nil {
		return domain.TutorRosterPage{}, err
	}
	defer rows.Close()

	page := domain.TutorRosterPage{Students: make([]domain.TutorRosterStudent, 0, pageSize+1)}
	for rows.Next() {
		var student domain.TutorRosterStudent
		if err := rows.Scan(&student.ID, &student.Name, &student.RelationID); err != nil {
			return domain.TutorRosterPage{}, err
		}
		page.Students = append(page.Students, student)
	}
	if err := rows.Err(); err != nil {
		return domain.TutorRosterPage{}, err
	}
	if len(page.Students) > pageSize {
		nextOffset := offset + pageSize
		page.NextOffset = &nextOffset
		page.Students = page.Students[:pageSize]
	}
	return page, nil
}
