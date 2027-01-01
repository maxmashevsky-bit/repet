package store

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/jackc/pgx/v5"

	"tutor-platform/services/core/internal/apperr"
	"tutor-platform/services/core/internal/domain"
)

func (s *Store) SaveHomeworkReport(ctx context.Context, actor domain.User, id string, in domain.HomeworkReportInput) error {
	if in.Report.Marks == nil {
		in.Report.Marks = make(map[string]domain.HomeworkMark)
	}
	if actor.Role != domain.RoleTutor {
		return apperr.ErrForbidden
	}
	tx, err := s.db.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	state, err := loadHomework(ctx, tx, actor, id, true)
	if err != nil {
		return err
	}
	if in.Attempt < 1 || in.Attempt != state.Attempt {
		return apperr.ErrConflict
	}
	var current int
	var published *domain.HomeworkReport
	err = tx.QueryRow(ctx, `select report_revision,report from homework_attempts where assignment_id=$1 and number=$2`, id, in.Attempt).
		Scan(&current, &published)
	if err != nil {
		return catalogError(err)
	}
	if in.Publish && published != nil && current == in.Revision+1 {
		old, _ := json.Marshal(published)
		retry, _ := json.Marshal(in.Report)
		if string(old) == string(retry) {
			return nil
		}
	}
	if state.Status != "submitted" || current != in.Revision {
		return apperr.ErrConflict
	}
	scope, err := homeworkWrittenScope(ctx, tx, state, in.Attempt)
	if err != nil {
		return err
	}
	redo, err := validateHomeworkReport(in.Report, in.Publish, scope)
	if err != nil {
		return err
	}
	if !in.Publish {
		_, err = tx.Exec(ctx, `update homework_attempts set report_draft=$3,report_revision=report_revision+1
			where assignment_id=$1 and number=$2`, id, in.Attempt, in.Report)
		if err != nil {
			return err
		}
		return tx.Commit(ctx)
	}
	_, err = tx.Exec(ctx, `update homework_attempts set report=$3,report_draft=null,published_at=now(),report_revision=report_revision+1
		where assignment_id=$1 and number=$2`, id, in.Attempt, in.Report)
	if err != nil {
		return err
	}
	status, title, action := "done", "Отчёт преподавателя", "report"
	if redo {
		status, title, action = "revision", "Задание на доработке", "revision"
	}
	if _, err = tx.Exec(ctx, `update assignments set status=$2 where id=$1`, id, status); err != nil {
		return err
	}
	if err = recordHomeworkChat(ctx, tx, actor, state, in.Attempt, title); err != nil {
		return err
	}
	if err = notifyHomework(ctx, tx, actor, state, in.Attempt, state.studentID, title, action); err != nil {
		return err
	}
	if err = notifyHomeworkGuardians(ctx, tx, actor.OrganizationID, state.studentID, id, title, fmt.Sprintf("%d:%s", in.Attempt, action)); err != nil {
		return err
	}
	if err = insertAudit(ctx, tx, actor, "assignment.graded", "assignment", id, nil); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

func validateHomeworkReport(report domain.HomeworkReport, publish bool, scope map[string]bool) (bool, error) {
	if len(scope) == 0 || !validHomeworkText(report.Text, 8000) ||
		(publish && strings.TrimSpace(report.Text) == "" && len(report.Marks) == 0) {
		return false, apperr.ErrBadRequest
	}
	redo := false
	for id, mark := range report.Marks {
		if !scope[id] || !validHomeworkText(mark.Comment, 2000) || (mark.Score != nil && (*mark.Score < 0 || *mark.Score > 1000)) {
			return false, apperr.ErrBadRequest
		}
		switch mark.Status {
		case "correct", "partial", "wrong", "discuss":
		case "redo":
			redo = true
		case "":
			if mark.Score == nil && strings.TrimSpace(mark.Comment) == "" {
				return false, apperr.ErrBadRequest
			}
		default:
			return false, apperr.ErrBadRequest
		}
	}
	return redo, nil
}

func recordHomeworkChat(ctx context.Context, tx pgx.Tx, actor domain.User, state homeworkState, attempt int, body string) error {
	// Both the task state and its chat card commit together. Their retry key is the attempt and author.
	_, err := tx.Exec(ctx, `insert into conversations(id,organization_id,relation_id,tutor_id,student_id)
		select gen_random_uuid(),organization_id,id,tutor_id,student_id from relations
		where organization_id=$1 and tutor_id=$2 and student_id=$3 and status='active'
		on conflict (organization_id,tutor_id,student_id) do nothing`, actor.OrganizationID, state.tutorID, state.studentID)
	if err != nil {
		return err
	}
	_, err = tx.Exec(ctx, `insert into messages(id,organization_id,conversation_id,author_id,body,idempotency_key,assignment_id,homework_attempt)
		select gen_random_uuid(),organization_id,id,$4,$5,$6,$7,$8 from conversations
		where organization_id=$1 and tutor_id=$2 and student_id=$3 and guardian_chat_grant_id is null`,
		actor.OrganizationID, state.tutorID, state.studentID, actor.ID, body, fmt.Sprintf("homework:%s:%d", state.ID, attempt), state.ID, attempt)
	return catalogError(err)
}

func notifyHomework(ctx context.Context, tx pgx.Tx, actor domain.User, state homeworkState, attempt int, recipient, title, action string) error {
	href := fmt.Sprintf("/tasks/%s?attempt=%d", state.ID, attempt)
	key := fmt.Sprintf("homework:%s:%d:%s", state.ID, attempt, action)
	return insertNotification(ctx, tx, actor.OrganizationID, recipient, title, state.Document.Title, href, key)
}

// Guardians get the assignment status at their own family route.
func notifyHomeworkGuardians(ctx context.Context, tx pgx.Tx, organizationID, studentID, assignmentID, title, action string) error {
	_, err := tx.Exec(ctx, `insert into notifications(id,organization_id,user_id,title,body,href,idempotency_key)
		select gen_random_uuid(), g.organization_id, g.guardian_id, $4, '',
		'/family/'||g.student_id||'?view=assignments&assignment='||$3::text,'homework-family:'||$3::text||':'||$5
		from guardian_links g where g.organization_id=$1 and g.student_id=$2 and g.status='active'
		on conflict(user_id,idempotency_key) do nothing`, organizationID, studentID, assignmentID, title, action)
	return err
}
