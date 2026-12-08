package store

import (
	"context"
	"time"

	"tutor-platform/services/core/internal/apperr"
	"tutor-platform/services/core/internal/domain"
	"tutor-platform/services/core/internal/platform"
)

const telegramStudentActive = `u.role='student' and exists(select 1 from relations r where r.student_id=u.id
	and r.organization_id=u.organization_id and r.status='active')`

func (s *Store) TelegramRecords(ctx context.Context, chatID int64, section, studentID string, offset int) (domain.TelegramRecords, error) {
	result := domain.TelegramRecords{Items: []domain.TelegramRecord{}}
	switch section {
	case "students", "cards", "children":
		if studentID != "" {
			return result, apperr.ErrBadRequest
		}
	case "calendar", "homework":
		if studentID != "" && !platform.ValidUUID(studentID) {
			return result, apperr.ErrBadRequest
		}
	default:
		return result, apperr.ErrBadRequest
	}
	if offset < 0 || offset > 100000 || offset%domain.TelegramRecordsPageSize != 0 {
		return result, apperr.ErrBadRequest
	}
	var actor domain.User
	var studentActive, tutorReady bool
	err := s.db.QueryRow(ctx, `select u.id::text,u.organization_id::text,u.role,u.timezone,
		`+telegramStudentActive+`,u.role='tutor' and `+telegramTutorMFA+` `+telegramIdentity, chatID).
		Scan(&actor.ID, &actor.OrganizationID, &actor.Role, &actor.Timezone, &studentActive, &tutorReady)
	if err != nil {
		return result, catalogError(err)
	}
	result.Timezone = actor.Timezone
	location, err := time.LoadLocation(actor.Timezone)
	if err != nil {
		location = time.UTC
	}
	now := time.Now().In(location)
	today := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, location)
	var more bool
	switch {
	case section == "children":
		result.Items, err = s.telegramChildren(ctx, actor, offset)
	case studentID != "":
		result.Student, result.Items, more, err = s.telegramFamilyRecords(ctx, actor, section, studentID, offset, today)
	case !studentActive && !tutorReady, (section == "students" || section == "cards") && !tutorReady:
		return result, apperr.ErrForbidden
	default:
		result.Items, more, err = s.telegramOwnRecords(ctx, actor, section, offset, today)
	}
	if err != nil {
		return result, err
	}
	pageSize := domain.TelegramRecordsPageSize
	if (len(result.Items) > pageSize || more) && offset+pageSize <= 100000 {
		next := offset + pageSize
		result.NextOffset = &next
	}
	if len(result.Items) > pageSize {
		result.Items = result.Items[:pageSize]
	}
	return result, nil
}

func (s *Store) telegramChildren(ctx context.Context, actor domain.User, offset int) ([]domain.TelegramRecord, error) {
	rows, err := s.db.Query(ctx, `select u.id::text,u.display_name from users u where u.organization_id=$1
		and u.role='student' and exists(select 1 from guardian_links g where g.student_id=u.id
		and g.organization_id=$1 and g.guardian_id=$2 and g.status='active')
		order by u.display_name,u.id limit $3 offset $4`, actor.OrganizationID, actor.ID, domain.TelegramRecordsPageSize+1, offset)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := make([]domain.TelegramRecord, 0, domain.TelegramRecordsPageSize+1)
	for rows.Next() {
		var item domain.TelegramRecord
		if err = rows.Scan(&item.ID, &item.Name); err != nil {
			return nil, err
		}
		items = append(items, item)
	}
	return items, rows.Err()
}

func (s *Store) telegramOwnRecords(ctx context.Context, actor domain.User, section string, offset int, today time.Time) ([]domain.TelegramRecord, bool, error) {
	items := make([]domain.TelegramRecord, 0, domain.TelegramRecordsPageSize+1)
	switch section {
	case "students":
		page, err := s.ListTutorRoster(ctx, actor, offset)
		for _, student := range page.Students {
			items = append(items, domain.TelegramRecord{ID: student.ID, Name: student.Name})
		}
		return items, page.NextOffset != nil, err
	case "cards":
		plan, err := s.GetTutorPlan(ctx, actor)
		if err != nil || offset >= len(plan.Students) {
			return items, false, err
		}
		for _, student := range plan.Students[offset:min(len(plan.Students), offset+domain.TelegramRecordsPageSize+1)] {
			items = append(items, domain.TelegramRecord{ID: student.ID, Name: student.Name})
		}
		return items, false, nil
	case "calendar":
		page, err := s.ListCalendarLessons(ctx, actor, today, today.AddDate(0, 0, 28), offset)
		for _, lesson := range page.Lessons {
			items = append(items, domain.TelegramRecord{ID: lesson.ID, Name: lesson.Title, Status: lesson.Status, At: &lesson.StartsAt})
		}
		return items, page.HasMore, err
	default:
		page, err := s.SearchAssignmentCards(ctx, actor, offset, "", "")
		for _, assignment := range page.Assignments {
			item := domain.TelegramRecord{ID: assignment.ID, Name: assignment.Title, Status: assignment.Status, At: &assignment.DueAt}
			if actor.Role == domain.RoleTutor {
				item.Details = assignment.StudentName
			}
			items = append(items, item)
		}
		return items, page.HasMore, err
	}
}

func (s *Store) telegramFamilyRecords(ctx context.Context, actor domain.User, section, studentID string, offset int, today time.Time) (string, []domain.TelegramRecord, bool, error) {
	// The family report accepts UTC dates and reads the same day range as the family cabinet.
	date := time.Date(today.Year(), today.Month(), today.Day(), 0, 0, 0, 0, time.UTC)
	filter := domain.FamilyFilter{AnalyticsFilter: domain.AnalyticsFilter{From: date, To: date.AddDate(0, 0, 27)},
		Section: domain.FamilyLessons, LessonOffset: offset}
	if section == "homework" {
		filter.Section, filter.AssignmentOffset = domain.FamilyAssignments, offset
		filter.From = date.AddDate(0, 0, -30)
	}
	page, err := s.FamilyReport(ctx, actor, studentID, filter)
	if err != nil {
		return "", nil, false, err
	}
	items := make([]domain.TelegramRecord, 0, domain.TelegramRecordsPageSize+1)
	if section == "calendar" {
		for _, lesson := range page.Lessons.Items {
			items = append(items, domain.TelegramRecord{ID: lesson.ID, Name: lesson.Title, Details: lesson.TutorName, Status: lesson.Status, At: &lesson.StartsAt})
		}
		return page.Student.DisplayName, items, offset+len(items) < page.Lessons.Total, nil
	}
	for _, assignment := range page.Assignments.Items {
		items = append(items, domain.TelegramRecord{ID: assignment.ID, Name: assignment.Title, Details: assignment.TutorName, Status: assignment.Status, At: &assignment.DueAt})
	}
	return page.Student.DisplayName, items, offset+len(items) < page.Assignments.Total, nil
}
