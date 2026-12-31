package store

import (
	"context"
	"errors"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"

	"tutor-platform/services/core/internal/apperr"
	"tutor-platform/services/core/internal/domain"
	"tutor-platform/services/core/internal/exercise"
	"tutor-platform/services/core/internal/platform"
)

const maxHomeworkQuestions = 100

func validHomeworkText(text string, max int) bool {
	return utf8.ValidString(text) && utf8.RuneCountInString(text) <= max && !strings.ContainsRune(text, 0)
}

func validateHomeworkDocument(doc domain.HomeworkDocument, publish, hasFile bool) error {
	if !validHomeworkText(doc.Title, 160) || !validHomeworkText(doc.Note, 2000) ||
		len(doc.Questions) > maxHomeworkQuestions || doc.First < 1 || doc.First > 9999 {
		return apperr.ErrBadRequest
	}
	if publish && (strings.TrimSpace(doc.Title) == "" || len(doc.Questions) == 0) {
		return apperr.ErrBadRequest
	}
	seen := make(map[string]bool, len(doc.Questions))
	for _, q := range doc.Questions {
		if !platform.ValidUUID(q.ID) || seen[q.ID] || !validHomeworkText(q.Prompt, 1000) || !validHomeworkText(q.Key, 250) ||
			(publish && !hasFile && strings.TrimSpace(q.Prompt) == "") {
			return apperr.ErrBadRequest
		}
		seen[q.ID] = true
		switch q.Type {
		case "long_text":
			if q.Key != "" {
				return apperr.ErrBadRequest
			}
		case "numeric", "text":
			if publish {
				for _, key := range strings.Split(q.Key, "|") {
					if exercise.ValidateKey(q.Type, nil, strings.TrimSpace(key)) != nil {
						return apperr.ErrBadRequest
					}
				}
			}
		default:
			return apperr.ErrBadRequest
		}
	}
	return nil
}

const homeworkFileJSON = `case when f.id is not null then
	jsonb_build_object('id',f.id,'name',f.filename,'content_type',f.content_type) end`
const homeworkTemplatesSelect = `select t.id::text, v.revision, v.document,v.settings,` + homeworkFileJSON + `,t.in_library,t.updated_at
	from homework_templates t join homework_versions v on v.template_id=t.id
	left join homework_files f on f.id=v.condition_id
	where t.organization_id=$1 and t.tutor_id=$2`

func scanHomeworkTemplate(row pgx.Row) (domain.HomeworkTemplate, error) {
	var out domain.HomeworkTemplate
	err := row.Scan(&out.ID, &out.Revision, &out.Document, &out.Settings, &out.File, &out.InLibrary, &out.UpdatedAt)
	return out, catalogError(err)
}

func (s *Store) ListHomeworkTemplates(ctx context.Context, actor domain.User, query string, offset int) ([]domain.HomeworkTemplate, error) {
	if actor.Role != domain.RoleTutor {
		return nil, apperr.ErrForbidden
	}
	if !validHomeworkText(query, 160) || offset < 0 || offset > 100000 {
		return nil, apperr.ErrBadRequest
	}
	rows, err := s.db.Query(ctx, homeworkTemplatesSelect+` and v.revision=t.revision
		and strpos(lower(v.document->>'title'),lower($3))>0
		order by t.updated_at desc,t.id limit 21 offset $4`, actor.OrganizationID, actor.ID, strings.TrimSpace(query), offset)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := make([]domain.HomeworkTemplate, 0)
	for rows.Next() {
		item, err := scanHomeworkTemplate(rows)
		if err != nil {
			return nil, err
		}
		items = append(items, item)
	}
	return items, rows.Err()
}

func (s *Store) GetHomeworkTemplate(ctx context.Context, actor domain.User, id string, revision int) (domain.HomeworkTemplate, error) {
	if actor.Role != domain.RoleTutor {
		return domain.HomeworkTemplate{}, apperr.ErrForbidden
	}
	if !platform.ValidUUID(id) || revision < 0 {
		return domain.HomeworkTemplate{}, apperr.ErrBadRequest
	}
	return scanHomeworkTemplate(s.db.QueryRow(ctx, homeworkTemplatesSelect+` and t.id=$3 and v.revision=coalesce(nullif($4,0),t.revision)`,
		actor.OrganizationID, actor.ID, id, revision))
}

func (s *Store) SaveHomeworkTemplate(ctx context.Context, actor domain.User, id string, input domain.HomeworkTemplateInput, files []AssignmentFileInput) (domain.HomeworkTemplate, error) {
	if actor.Role != domain.RoleTutor {
		return domain.HomeworkTemplate{}, apperr.ErrForbidden
	}
	if !platform.ValidUUID(id) || input.Revision < 0 || len(files) > 1 || (len(files) > 0 && input.RemoveFile) {
		return domain.HomeworkTemplate{}, apperr.ErrBadRequest
	}
	if len(input.Settings.StudentIDs) > 30 || slices.ContainsFunc(input.Settings.StudentIDs, func(id string) bool { return !platform.ValidUUID(id) }) {
		return domain.HomeworkTemplate{}, apperr.ErrBadRequest
	}
	if err := validateHomeworkDocument(input.Document, false, false); err != nil {
		return domain.HomeworkTemplate{}, err
	}
	normalized, metadata, err := s.prepareAssignmentFiles(ctx, files)
	if err != nil {
		return domain.HomeworkTemplate{}, err
	}
	tx, err := s.db.Begin(ctx)
	if err != nil {
		return domain.HomeworkTemplate{}, err
	}
	defer tx.Rollback(ctx)
	if input.Revision == 0 {
		tag, err := tx.Exec(ctx, `insert into homework_templates(id,organization_id,tutor_id,revision,in_library)
			values($1,$2,$3,1,$4) on conflict do nothing`, id, actor.OrganizationID, actor.ID, input.Library)
		if err != nil {
			return domain.HomeworkTemplate{}, err
		}
		if tag.RowsAffected() == 0 {
			return domain.HomeworkTemplate{}, apperr.ErrConflict
		}
	}
	var current int
	err = tx.QueryRow(ctx, `select revision from homework_templates
		where id=$1 and organization_id=$2 and tutor_id=$3 for update`, id, actor.OrganizationID, actor.ID).Scan(&current)
	if err != nil {
		return domain.HomeworkTemplate{}, catalogError(err)
	}
	if input.Revision > 0 && current != input.Revision {
		return domain.HomeworkTemplate{}, apperr.ErrConflict
	}
	var conditionID *string
	if input.Revision > 0 && !input.RemoveFile && len(files) == 0 {
		err = tx.QueryRow(ctx, `select condition_id::text from homework_versions where template_id=$1 and revision=$2`, id, current).Scan(&conditionID)
		if err != nil {
			return domain.HomeworkTemplate{}, err
		}
	}
	if len(files) > 0 {
		file, err := insertHomeworkFile(ctx, tx, id, "", normalized[0], metadata[0])
		if err != nil {
			return domain.HomeworkTemplate{}, err
		}
		conditionID = &file.ID
	}
	input.Document.Title = strings.TrimSpace(input.Document.Title)
	if input.Document.Questions == nil {
		input.Document.Questions = []domain.HomeworkQuestion{}
	}
	next := input.Revision + 1
	_, err = tx.Exec(ctx, `insert into homework_versions(template_id,revision,document,condition_id,settings) values($1,$2,$3,$4,$5)`,
		id, next, input.Document, conditionID, input.Settings)
	if err != nil {
		return domain.HomeworkTemplate{}, err
	}
	_, err = tx.Exec(ctx, `update homework_templates set revision=$2,in_library=$3,updated_at=now() where id=$1`, id, next, input.Library)
	if err != nil {
		return domain.HomeworkTemplate{}, err
	}
	out, err := scanHomeworkTemplate(tx.QueryRow(ctx, homeworkTemplatesSelect+` and t.id=$3 and v.revision=t.revision`, actor.OrganizationID, actor.ID, id))
	if err != nil {
		return out, err
	}
	return out, tx.Commit(ctx)
}

func (s *Store) CopyHomeworkTemplate(ctx context.Context, actor domain.User, id string) (domain.HomeworkTemplate, error) {
	base, err := s.GetHomeworkTemplate(ctx, actor, id, 0)
	if err != nil {
		return domain.HomeworkTemplate{}, err
	}
	newID, err := platform.NewUUID()
	if err != nil {
		return domain.HomeworkTemplate{}, err
	}
	for i := range base.Document.Questions {
		base.Document.Questions[i].ID, err = platform.NewUUID()
		if err != nil {
			return domain.HomeworkTemplate{}, err
		}
	}
	tx, err := s.db.Begin(ctx)
	if err != nil {
		return domain.HomeworkTemplate{}, err
	}
	defer tx.Rollback(ctx)
	_, err = tx.Exec(ctx, `insert into homework_templates(id,organization_id,tutor_id,revision) values($1,$2,$3,1)`, newID, actor.OrganizationID, actor.ID)
	if err != nil {
		return domain.HomeworkTemplate{}, err
	}
	var conditionID *string
	if base.File != nil {
		err = tx.QueryRow(ctx, `insert into homework_files(template_id,filename,content_type,data)
			select $1,filename,content_type,data from homework_files where id=$2 and template_id=$3 returning id::text`,
			newID, base.File.ID, id).Scan(&conditionID)
		if err != nil {
			return domain.HomeworkTemplate{}, catalogError(err)
		}
	}
	_, err = tx.Exec(ctx, `insert into homework_versions(template_id,revision,document,condition_id) values($1,1,$2,$3)`,
		newID, base.Document, conditionID)
	if err != nil {
		return domain.HomeworkTemplate{}, err
	}
	out, err := scanHomeworkTemplate(tx.QueryRow(ctx, homeworkTemplatesSelect+` and t.id=$3`, actor.OrganizationID, actor.ID, newID))
	if err != nil {
		return out, err
	}
	return out, tx.Commit(ctx)
}

func (s *Store) IssueHomework(ctx context.Context, actor domain.User, id string, in domain.HomeworkIssueInput) ([]string, error) {
	if actor.Role != domain.RoleTutor {
		return nil, apperr.ErrForbidden
	}
	if !platform.ValidUUID(id) || !platform.ValidUUID(in.RequestID) || in.Revision < 1 || len(in.StudentIDs) == 0 || len(in.StudentIDs) > 30 ||
		(in.LessonID != "" && (!platform.ValidUUID(in.LessonID) || len(in.StudentIDs) != 1)) {
		return nil, apperr.ErrBadRequest
	}
	students := slices.Clone(in.StudentIDs)
	slices.Sort(students)
	for i, student := range students {
		if !platform.ValidUUID(student) || (i > 0 && student == students[i-1]) {
			return nil, apperr.ErrBadRequest
		}
	}
	tx, err := s.db.Begin(ctx)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback(ctx)
	var current int
	err = tx.QueryRow(ctx, `select revision from homework_templates where id=$1 and organization_id=$2 and tutor_id=$3 for update`,
		id, actor.OrganizationID, actor.ID).Scan(&current)
	if err != nil {
		return nil, catalogError(err)
	}
	ids, err := previousHomeworkIssue(ctx, tx, id, in, students)
	if err != nil || len(ids) > 0 {
		return ids, err
	}
	if current != in.Revision {
		return nil, apperr.ErrConflict
	}
	if !in.DueAt.After(time.Now()) {
		return nil, apperr.ErrBadRequest
	}
	template, err := scanHomeworkTemplate(tx.QueryRow(ctx, homeworkTemplatesSelect+` and t.id=$3 and v.revision=t.revision`, actor.OrganizationID, actor.ID, id))
	if err != nil {
		return nil, err
	}
	if err := validateHomeworkDocument(template.Document, true, template.File != nil); err != nil {
		return nil, err
	}
	testCount := 0
	for _, q := range template.Document.Questions {
		if q.Type != "long_text" {
			testCount++
		}
	}
	for _, student := range students {
		if err = lockActiveTeachingRelation(ctx, tx, actor.OrganizationID, actor.ID, student); err != nil {
			return nil, err
		}
		if in.LessonID != "" {
			if err = markLessonHomeworkIssued(ctx, tx, actor, in.LessonID, student); err != nil {
				return nil, err
			}
		}
		var assignmentID string
		err = tx.QueryRow(ctx, `insert into assignments(id,organization_id,tutor_id,student_id,title,subject,topic,body,status,due_at,max_score,source_lesson_id,kind)
			values(gen_random_uuid(),$1,$2,$3,$4,'','Работа из файла',$5,'assigned',$6,$7,nullif($8,'')::uuid,'file') returning id::text`,
			actor.OrganizationID, actor.ID, student, template.Document.Title, template.Document.Note, in.DueAt, max(1, testCount), in.LessonID).Scan(&assignmentID)
		if err != nil {
			return nil, catalogError(err)
		}
		_, err = tx.Exec(ctx, `insert into file_homework(assignment_id,template_id,template_revision,request_id) values($1,$2,$3,$4)`, assignmentID, id, current, in.RequestID)
		if err != nil {
			return nil, catalogError(err)
		}
		if err := insertNotification(ctx, tx, actor.OrganizationID, student, "Новое задание", template.Document.Title, "/tasks/"+assignmentID, "assignment:"+assignmentID+":published"); err != nil {
			return nil, err
		}
		if err := notifyHomeworkGuardians(ctx, tx, actor.OrganizationID, student, assignmentID, "Новое задание", "assigned"); err != nil {
			return nil, err
		}
		if err := insertAudit(ctx, tx, actor, "assignment.published", "assignment", assignmentID, nil); err != nil {
			return nil, err
		}
		ids = append(ids, assignmentID)
	}
	return ids, tx.Commit(ctx)
}

func previousHomeworkIssue(ctx context.Context, tx pgx.Tx, id string, in domain.HomeworkIssueInput, students []string) ([]string, error) {
	rows, err := tx.Query(ctx, `select a.id::text,a.student_id::text,a.due_at,coalesce(a.source_lesson_id::text,''),h.template_revision
		from file_homework h join assignments a on a.id=h.assignment_id where h.template_id=$1 and h.request_id=$2 order by a.student_id`, id, in.RequestID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	ids := make([]string, 0, len(students))
	for rows.Next() {
		var assignment, student, lesson string
		var due time.Time
		var revision int
		if err = rows.Scan(&assignment, &student, &due, &lesson, &revision); err != nil {
			return nil, err
		}
		if len(ids) >= len(students) || student != students[len(ids)] || !due.Equal(in.DueAt.Truncate(time.Microsecond)) || lesson != in.LessonID || revision != in.Revision {
			return nil, apperr.ErrConflict
		}
		ids = append(ids, assignment)
	}
	if len(ids) > 0 && len(ids) != len(students) {
		return nil, apperr.ErrConflict
	}
	return ids, rows.Err()
}

func insertHomeworkFile(ctx context.Context, tx pgx.Tx, templateID, assignmentID string, file AssignmentFileInput, meta domain.AssignmentFile) (domain.HomeworkFile, error) {
	var out domain.HomeworkFile
	err := tx.QueryRow(ctx, `insert into homework_files(template_id,assignment_id,filename,content_type,data)
		values($1,$2,$3,$4,$5) returning id::text,filename,content_type`, nullableUUID(templateID), nullableUUID(assignmentID),
		meta.Filename, meta.ContentType, file.Data).Scan(&out.ID, &out.Name, &out.ContentType)
	return out, catalogError(err)
}

func (s *Store) DownloadHomeworkTemplateFile(ctx context.Context, actor domain.User, id, fileID string) (domain.AssignmentFile, []byte, error) {
	var file domain.AssignmentFile
	var data []byte
	if actor.Role != domain.RoleTutor {
		return file, nil, apperr.ErrForbidden
	}
	if !platform.ValidUUID(id) || !platform.ValidUUID(fileID) {
		return file, nil, apperr.ErrBadRequest
	}
	err := s.db.QueryRow(ctx, `select f.filename,f.content_type,f.data from homework_files f
		join homework_templates t on t.id=f.template_id
		where f.id=$1 and t.id=$2 and t.organization_id=$3 and t.tutor_id=$4`, fileID, id, actor.OrganizationID, actor.ID).Scan(&file.Filename, &file.ContentType, &data)
	if errors.Is(err, pgx.ErrNoRows) {
		return file, nil, apperr.ErrNotFound
	}
	return file, data, err
}
