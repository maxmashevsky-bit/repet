package store

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/jackc/pgx/v5"

	"tutor-platform/services/core/internal/apperr"
	"tutor-platform/services/core/internal/domain"
	"tutor-platform/services/core/internal/exercise"
	"tutor-platform/services/core/internal/platform"
)

const homeworkAccess = `a.id=$1 and a.kind='file' and a.organization_id=$2 and a.status not in ('draft','archived')
	and (($3='tutor' and a.tutor_id=$4) or ($3='student' and a.student_id=$4))`

type homeworkState struct {
	domain.FileHomework
	tutorID   string
	studentID string
	draft     domain.HomeworkAnswers
}

func loadHomework(ctx context.Context, tx pgx.Tx, actor domain.User, id string, write bool) (homeworkState, error) {
	var out homeworkState
	if actor.Role != domain.RoleTutor && actor.Role != domain.RoleStudent {
		return out, apperr.ErrForbidden
	}
	if !platform.ValidUUID(id) {
		return out, apperr.ErrBadRequest
	}
	query := `select a.id::text,a.status,a.due_at,a.tutor_id::text,a.student_id::text,v.document,` + homeworkFileJSON + `,h.draft_revision,h.attempt,h.draft
		from assignments a join relations rel on ` + assignmentTeachingRelation + `
		join file_homework h on h.assignment_id=a.id
		join homework_versions v on (v.template_id,v.revision)=(h.template_id,h.template_revision)
		left join homework_files f on f.id=v.condition_id where ` + homeworkAccess
	if write {
		query += ` for update of a,h for share of rel`
	}
	err := tx.QueryRow(ctx, query, id, actor.OrganizationID, string(actor.Role), actor.ID).Scan(
		&out.ID, &out.Status, &out.DueAt, &out.tutorID, &out.studentID, &out.Document, &out.Condition, &out.Revision, &out.Attempt, &out.draft)
	return out, catalogError(err)
}

func (s *Store) GetFileHomework(ctx context.Context, actor domain.User, id string) (domain.FileHomework, error) {
	tx, err := s.db.BeginTx(ctx, pgx.TxOptions{AccessMode: pgx.ReadOnly, IsoLevel: pgx.RepeatableRead})
	if err != nil {
		return domain.FileHomework{}, err
	}
	defer tx.Rollback(ctx)
	state, err := loadHomework(ctx, tx, actor, id, false)
	if err != nil {
		return domain.FileHomework{}, err
	}
	out := state.FileHomework
	// Only the editor needs authoring keys. Participants receive finalized test items separately.
	for i := range out.Document.Questions {
		out.Document.Questions[i].Key = ""
	}
	if actor.Role == domain.RoleStudent && homeworkStudentCanEdit(out.Status) {
		out.Draft = &state.draft
	}
	rows, err := tx.Query(ctx, `select number,submission,test_result,report,
		case when $2 then report_draft end,case when $2 then report_revision else 0 end,submitted_at,published_at
		from homework_attempts where assignment_id=$1 order by number`, id, actor.Role == domain.RoleTutor)
	if err != nil {
		return out, err
	}
	defer rows.Close()
	out.History = make([]domain.HomeworkAttempt, 0)
	for rows.Next() {
		var item domain.HomeworkAttempt
		if err = rows.Scan(&item.Number, &item.Submission, &item.Test, &item.Report, &item.ReportDraft,
			&item.ReportRevision, &item.SubmittedAt, &item.PublishedAt); err != nil {
			return out, err
		}
		out.History = append(out.History, item)
	}
	if err = rows.Err(); err != nil {
		return out, err
	}
	return out, tx.Commit(ctx)
}

func homeworkStudentCanEdit(status string) bool {
	return status == "assigned" || status == "revision" || status == "overdue"
}

func homeworkWrittenScope(ctx context.Context, tx pgx.Tx, state homeworkState, attempt int) (map[string]bool, error) {
	out := make(map[string]bool)
	if attempt == 1 {
		for _, q := range state.Document.Questions {
			if q.Type == "long_text" {
				out[q.ID] = true
			}
		}
		return out, nil
	}
	var report domain.HomeworkReport
	err := tx.QueryRow(ctx, `select report from homework_attempts where assignment_id=$1 and number=$2 and report is not null`,
		state.ID, attempt-1).Scan(&report)
	if err != nil {
		return nil, catalogError(err)
	}
	for id, mark := range report.Marks {
		if mark.Status == "redo" {
			out[id] = true
		}
	}
	return out, nil
}

func (s *Store) SaveHomeworkDraft(ctx context.Context, actor domain.User, id string, in domain.HomeworkDraftInput, files []AssignmentFileInput) (int, domain.HomeworkAnswers, error) {
	var draft domain.HomeworkAnswers
	if actor.Role != domain.RoleStudent {
		return 0, draft, apperr.ErrForbidden
	}
	normalized, metadata, err := s.prepareAssignmentFiles(ctx, files)
	if err != nil {
		return 0, draft, err
	}
	tx, err := s.db.Begin(ctx)
	if err != nil {
		return 0, draft, err
	}
	defer tx.Rollback(ctx)
	state, err := loadHomework(ctx, tx, actor, id, true)
	if err != nil {
		return 0, draft, err
	}
	if !homeworkStudentCanEdit(state.Status) || state.Revision != in.Revision || state.Attempt != in.Attempt {
		return 0, draft, apperr.ErrConflict
	}
	scope, err := homeworkWrittenScope(ctx, tx, state, state.Attempt+1)
	if err != nil {
		return 0, draft, err
	}
	if err = validateHomeworkAnswers(state, scope, in, len(files)); err != nil {
		return 0, draft, err
	}
	draft = domain.HomeworkAnswers{Answers: in.Answers, Written: in.Written, Comment: in.Comment, Discuss: in.Discuss}
	total := 0
	seen := map[string]bool{}
	for _, fileID := range in.FileIDs {
		if !platform.ValidUUID(fileID) || seen[fileID] || !slices.ContainsFunc(state.draft.Files, func(f domain.HomeworkFile) bool { return f.ID == fileID }) {
			return 0, draft, apperr.ErrBadRequest
		}
		seen[fileID] = true
		var file domain.HomeworkFile
		var size int
		err = tx.QueryRow(ctx, `select id::text,filename,content_type,octet_length(data) from homework_files where id=$1 and assignment_id=$2`,
			fileID, id).Scan(&file.ID, &file.Name, &file.ContentType, &size)
		if err != nil {
			return 0, draft, catalogError(err)
		}
		total += size
		draft.Files = append(draft.Files, file)
	}
	for _, file := range normalized {
		total += len(file.Data)
	}
	if total > AssignmentFilesMaxBytes {
		return 0, draft, apperr.ErrBadRequest
	}
	for i, file := range normalized {
		saved, err := insertHomeworkFile(ctx, tx, "", id, file, metadata[i])
		if err != nil {
			return 0, draft, err
		}
		draft.Files = append(draft.Files, saved)
	}
	for _, old := range state.draft.Files {
		if !seen[old.ID] {
			if _, err := tx.Exec(ctx, `delete from homework_files where id=$1 and assignment_id=$2`, old.ID, id); err != nil {
				return 0, draft, err
			}
		}
	}
	next := state.Revision + 1
	_, err = tx.Exec(ctx, `update file_homework set draft=$2,draft_revision=$3 where assignment_id=$1`, id, draft, next)
	if err != nil {
		return 0, draft, err
	}
	return next, draft, tx.Commit(ctx)
}

func validateHomeworkAnswers(state homeworkState, scope map[string]bool, in domain.HomeworkDraftInput, uploads int) error {
	if len(in.FileIDs)+uploads > AssignmentFilesMaxCount || !validHomeworkText(in.Comment, 3000) ||
		len(in.Discuss) > len(state.Document.Questions) ||
		(len(scope) == 0 && (len(in.FileIDs)+uploads > 0 || in.Comment != "")) {
		return apperr.ErrBadRequest
	}
	kinds := make(map[string]string, len(state.Document.Questions))
	for _, q := range state.Document.Questions {
		kinds[q.ID] = q.Type
	}
	for id, value := range in.Answers {
		kind := kinds[id]
		if state.Attempt != 0 || (kind != "numeric" && kind != "text") || !validHomeworkText(value, 250) {
			return apperr.ErrBadRequest
		}
	}
	for id, value := range in.Written {
		if !scope[id] || !validHomeworkText(value, 3000) {
			return apperr.ErrBadRequest
		}
	}
	seen := map[string]bool{}
	for _, id := range in.Discuss {
		if kinds[id] == "" || seen[id] || (state.Attempt > 0 && !scope[id]) {
			return apperr.ErrBadRequest
		}
		seen[id] = true
	}
	return nil
}

func gradeHomeworkTest(doc domain.HomeworkDocument, answers map[string]string) *domain.HomeworkTestResult {
	out := &domain.HomeworkTestResult{}
	for i, q := range doc.Questions {
		if q.Type == "long_text" {
			continue
		}
		actual := strings.TrimSpace(answers[q.ID])
		status := "blank"
		if actual != "" {
			status = "incorrect"
			for _, key := range strings.Split(q.Key, "|") {
				if result, _ := exercise.Check(q.Type, nil, strings.TrimSpace(key), domain.ExerciseAnswer{Value: &actual}); result == "correct" {
					status = "correct"
					out.Correct++
					break
				}
			}
		}
		out.Items = append(out.Items, domain.HomeworkTestItem{ID: q.ID, Number: doc.First + i, Answer: actual, Key: q.Key, Status: status})
	}
	out.Total = len(out.Items)
	if out.Total == 0 {
		return nil
	}
	return out
}

func (s *Store) SubmitFileHomework(ctx context.Context, actor domain.User, id string, in domain.HomeworkSubmitInput) error {
	if actor.Role != domain.RoleStudent {
		return apperr.ErrForbidden
	}
	if !platform.ValidUUID(in.RequestID) {
		return apperr.ErrBadRequest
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
	var previous int
	err = tx.QueryRow(ctx, `select number from homework_attempts where assignment_id=$1 and request_id=$2`, id, in.RequestID).Scan(&previous)
	if err == nil {
		if previous == in.Attempt+1 {
			return nil
		}
		return apperr.ErrConflict
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		return err
	}
	if !homeworkStudentCanEdit(state.Status) || state.Revision != in.Revision || state.Attempt != in.Attempt {
		return apperr.ErrConflict
	}
	next := state.Attempt + 1
	scope, err := homeworkWrittenScope(ctx, tx, state, next)
	if err != nil {
		return err
	}
	var test *domain.HomeworkTestResult
	var score *int
	if next == 1 {
		test = gradeHomeworkTest(state.Document, state.draft.Answers)
		if test != nil {
			score = &test.Correct
		}
	}
	status := "done"
	if len(scope) > 0 {
		written := slices.ContainsFunc(state.Document.Questions, func(q domain.HomeworkQuestion) bool {
			return scope[q.ID] && strings.TrimSpace(state.draft.Written[q.ID]) != ""
		})
		if !written && len(state.draft.Files) == 0 && strings.TrimSpace(state.draft.Comment) == "" {
			return apperr.ErrBadRequest
		}
		status = "submitted"
	}
	_, err = tx.Exec(ctx, `insert into homework_attempts(assignment_id,number,request_id,submission,test_result) values($1,$2,$3,$4,$5)`,
		id, next, in.RequestID, state.draft, test)
	if err != nil {
		return catalogError(err)
	}
	_, err = tx.Exec(ctx, `update file_homework set draft='{}',draft_revision=draft_revision+1,attempt=$2 where assignment_id=$1`, id, next)
	if err != nil {
		return err
	}
	// The shared assignment row drives the queue, parent summary and delivery events.
	_, err = tx.Exec(ctx, `insert into assignment_submissions(id,organization_id,assignment_id,student_id,answer,score,submission_revision)
		values(gen_random_uuid(),$1,$2,$3,'',$4,$5)
		on conflict (assignment_id,student_id) do update set submission_revision=excluded.submission_revision,submitted_at=now()`,
		actor.OrganizationID, id, state.studentID, score, next)
	if err != nil {
		return err
	}
	_, err = tx.Exec(ctx, `update assignments set status=$2 where id=$1`, id, status)
	if err != nil {
		return err
	}
	if len(scope) > 0 {
		body := "Письменные решения отправлены на проверку."
		if strings.TrimSpace(state.draft.Comment) != "" {
			body += "\n" + strings.TrimSpace(state.draft.Comment)
		}
		if err = recordHomeworkChat(ctx, tx, actor, state, next, body); err != nil {
			return err
		}
		if err = notifyHomework(ctx, tx, actor, state, next, state.tutorID, "Работа на проверке", "submitted"); err != nil {
			return err
		}
	}
	familyTitle := "Тест завершён"
	if len(scope) > 0 {
		familyTitle = "Работа отправлена преподавателю"
	}
	if err = notifyHomeworkGuardians(ctx, tx, actor.OrganizationID, state.studentID, id, familyTitle, fmt.Sprintf("%d:submitted", next)); err != nil {
		return err
	}
	if err = insertAudit(ctx, tx, actor, "assignment.submitted", "assignment", id, nil); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

func (s *Store) DownloadFileHomework(ctx context.Context, actor domain.User, id, fileID string) (domain.AssignmentFile, []byte, error) {
	var file domain.AssignmentFile
	var data []byte
	if !platform.ValidUUID(id) || !platform.ValidUUID(fileID) {
		return file, nil, apperr.ErrBadRequest
	}
	tx, err := s.db.Begin(ctx)
	if err != nil {
		return file, nil, err
	}
	defer tx.Rollback(ctx)
	err = tx.QueryRow(ctx, `select f.filename,f.content_type,f.data
		from assignments a join file_homework h on h.assignment_id=a.id
		join homework_versions v on (v.template_id,v.revision)=(h.template_id,h.template_revision)
		join homework_files f on f.id=$5
		where `+homeworkAccess+` and `+assignmentHasActiveRelation+` and
		(f.id=v.condition_id or (f.assignment_id=a.id and
			(($3='student' and (h.draft->'files') @> jsonb_build_array(jsonb_build_object('id',f.id)))
			or exists(select 1 from homework_attempts x where x.assignment_id=a.id
				and (x.submission->'files') @> jsonb_build_array(jsonb_build_object('id',f.id))))))`,
		id, actor.OrganizationID, string(actor.Role), actor.ID, fileID).Scan(&file.Filename, &file.ContentType, &data)
	if err != nil {
		return file, nil, catalogError(err)
	}
	if err = insertAudit(ctx, tx, actor, "assignment_file.downloaded", "assignment_file", fileID, nil); err != nil {
		return file, nil, err
	}
	return file, data, tx.Commit(ctx)
}
