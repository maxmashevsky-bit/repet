package store

import (
	"bytes"
	"errors"
	"fmt"
	"image"
	"image/png"
	"strings"
	"testing"
	"time"

	"tutor-platform/services/core/internal/apperr"
	"tutor-platform/services/core/internal/domain"
	"tutor-platform/services/core/internal/platform"
)

func TestFileHomeworkLifecyclePostgres(t *testing.T) {
	ctx := t.Context()
	s := postgresTestStore(t, ctx)
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	id := func() string {
		s, err := platform.NewUUID()
		must(err)
		return s
	}
	exec := func(sql string, args ...any) {
		t.Helper()
		_, err := s.db.Exec(ctx, sql, args...)
		must(err)
	}
	user := func(name string, role domain.Role) domain.User {
		u := domain.User{ID: id(), Role: role, OrganizationID: DefaultOrganizationID, DisplayName: name, Email: name + "@example.test"}
		exec(`insert into users(id,organization_id,email,display_name,role,email_verified_at)
			values($1,$2,$3,$4,$5,now())`, u.ID, u.OrganizationID, u.Email, name, role)
		return u
	}
	tutor := user("file-tutor", domain.RoleTutor)
	student := user("file-student", domain.RoleStudent)
	wrongTutor := user("file-other", domain.RoleTutor)
	parent := user("file-parent", domain.RoleStudent)
	for i, account := range []domain.User{tutor, student, parent, wrongTutor} {
		exec(`insert into learning_telegram_connections(account_id,telegram_user_id,chat_id) values($1,$2,$2)`, account.ID, int64(9001+i))
	}
	relation := id()
	exec(`insert into relations(id,organization_id,tutor_id,student_id,status)
		values($1,$2,$3,$4,'active'),($5,$2,$6,$4,'active')`, relation, tutor.OrganizationID, tutor.ID, student.ID, id(), wrongTutor.ID)
	exec(`insert into guardian_links(organization_id,student_id,guardian_id,guardian_email,token_hash,status,accepted_at)
		values($1,$2,$3,$4,'homework-family','active',now())`, tutor.OrganizationID, student.ID, parent.ID, parent.Email)
	lesson := id()
	exec(`insert into lessons(id,organization_id,relation_id,tutor_id,student_id,title,starts_at,ends_at,status,created_by,actual_started_at,actual_finished_at,homework_due_at)
		values($1,$2,$3,$4,$5,'Fixture',now()-interval '1 hour',now(),'completed',$4,now()-interval '1 hour',now(),now()+interval '1 day')`,
		lesson, tutor.OrganizationID, relation, tutor.ID, student.ID)
	var pngData bytes.Buffer
	must(png.Encode(&pngData, image.NewRGBA(image.Rect(0, 0, 3, 5))))
	files := []AssignmentFileInput{{Filename: "worksheet.png", Data: pngData.Bytes()}}
	doc := domain.HomeworkDocument{Title: "Смешанная работа", First: 1}
	for i := 1; i <= 15; i++ {
		q := domain.HomeworkQuestion{ID: id(), Type: "long_text"}
		if i <= 10 {
			q.Type, q.Key = "numeric", fmt.Sprint(i)
		}
		if i == 1 {
			q.Type, q.Key = "text", "012"
		}
		if i == 2 {
			q.Key = "0,5|2/4"
		}
		doc.Questions = append(doc.Questions, q)
	}
	doc.Questions[3], doc.Questions[11] = doc.Questions[11], doc.Questions[3]
	templateID := id()
	due := time.Now().Add(30 * time.Hour).Truncate(time.Second)
	input := domain.HomeworkTemplateInput{Document: doc, Library: true, Settings: domain.HomeworkIssueDraft{DueAt: &due, StudentIDs: []string{student.ID}}}
	template, err := s.SaveHomeworkTemplate(ctx, tutor, templateID, input, files)
	must(err)
	if template.Settings.DueAt == nil || !template.Settings.DueAt.Equal(due) || len(template.Settings.StudentIDs) != 1 || template.Settings.StudentIDs[0] != student.ID {
		t.Fatal("issue draft was not saved")
	}
	issue := domain.HomeworkIssueInput{Revision: template.Revision, StudentIDs: []string{student.ID}, DueAt: due, RequestID: id(), LessonID: lesson}
	issued, err := s.IssueHomework(ctx, tutor, template.ID, issue)
	must(err)
	retry, err := s.IssueHomework(ctx, tutor, template.ID, issue)
	must(err)
	if len(issued) != 1 || len(retry) != 1 || retry[0] != issued[0] {
		t.Fatalf("issue retry returned different assignments")
	}
	workID := issued[0]
	// Check the actual queue twice per transition, including the second submission.
	fanout := func(kind string, copies int, recipients ...domain.User) {
		t.Helper()
		for range 2 {
			must(s.telegramNotificationQueue().expand(ctx, 48*time.Hour, time.Hour))
		}
		rows, err := s.db.Query(ctx, `select recipient_id::text,count(*) from learning_telegram_deliveries d
			join learning_telegram_events e on e.id=d.event_id where e.kind=$1 and e.entity_id=$2 group by recipient_id`, kind, workID)
		must(err)
		defer rows.Close()
		got := make(map[string]int)
		for rows.Next() {
			var key string
			var count int
			must(rows.Scan(&key, &count))
			got[key] = count
		}
		must(rows.Err())
		if len(got) != len(recipients) {
			t.Fatalf("%s: unexpected audience %v", kind, got)
		}
		for _, recipient := range recipients {
			if got[recipient.ID] != copies {
				t.Fatalf("%s: expected %d per recipient, got %v", kind, copies, got)
			}
		}
	}
	fanout("assignment_assigned", 1, student, parent)
	fanout("assignment_due", 1, student, parent)
	must(s.EnqueueLessonReminders(ctx, due.Add(-time.Hour)))
	must(s.EnqueueLessonReminders(ctx, due.Add(-time.Hour)))
	var reminders int
	must(s.db.QueryRow(ctx, `select count(*) from notifications where user_id=$1 and idempotency_key like 'assignment_due:'||$2::text||':%'`, parent.ID, workID).Scan(&reminders))
	if reminders != 1 {
		t.Fatalf("want one parent deadline reminder, got %d", reminders)
	}
	var lessonOK bool
	must(s.db.QueryRow(ctx, `select homework_sent_at is not null and homework_due_at is null from lessons where id=$1`, lesson).Scan(&lessonOK))
	if !lessonOK {
		t.Fatal("lesson reminder was not closed")
	}
	_, err = s.GetHomeworkTemplate(ctx, student, templateID, 0)
	if !errors.Is(err, apperr.ErrForbidden) {
		t.Fatalf("student template access: %v", err)
	}
	for _, actor := range []domain.User{parent, wrongTutor} {
		_, err = s.GetFileHomework(ctx, actor, workID)
		if !errors.Is(err, apperr.ErrNotFound) {
			t.Fatalf("unrelated actor can read issued work: %v", err)
		}
		_, _, err = s.DownloadFileHomework(ctx, actor, workID, template.File.ID)
		if !errors.Is(err, apperr.ErrNotFound) {
			t.Fatalf("unrelated actor can read attachment: %v", err)
		}
	}
	input.Revision = 1
	input.Document.Title = "Изменённый вариант"
	input.Document.Questions = append([]domain.HomeworkQuestion(nil), doc.Questions...)
	input.Document.Questions[0].Key = "other"
	_, err = s.SaveHomeworkTemplate(ctx, tutor, templateID, input, nil)
	must(err)
	copy, err := s.CopyHomeworkTemplate(ctx, tutor, templateID)
	must(err)
	if copy.Document.Questions[0].ID == doc.Questions[0].ID || copy.File.ID == template.File.ID {
		t.Fatal("template copy did not get independent identifiers")
	}
	original, err := s.GetHomeworkTemplate(ctx, tutor, templateID, 1)
	must(err)
	if original.Document.Questions[0].Key != "012" || original.Document.Title != doc.Title {
		t.Fatal("historical template changed")
	}
	must(s.EnqueueLessonReminders(ctx, due.Add(time.Second)))
	must(s.EnqueueLessonReminders(ctx, due.Add(time.Second)))
	must(s.db.QueryRow(ctx, `select count(*) from learning_telegram_events where entity_id=$1 and kind='assignment_overdue'`, workID).Scan(&reminders))
	if reminders != 1 {
		t.Fatalf("want one overdue event, got %d", reminders)
	}
	work, err := s.GetFileHomework(ctx, student, workID)
	must(err)
	if work.Document.Title != doc.Title || work.Condition == nil || len(work.History) != 0 {
		t.Fatal("issued version changed")
	}
	for _, q := range work.Document.Questions {
		if q.Key != "" {
			t.Fatal("unsubmitted work leaks keys")
		}
	}
	_, _, err = s.DownloadFileHomework(ctx, student, workID, work.Condition.ID)
	must(err)
	draft := domain.HomeworkDraftInput{Answers: map[string]string{}, Comment: "Листы решения", Discuss: []string{doc.Questions[3].ID}}
	for _, q := range doc.Questions {
		if q.Type != "long_text" {
			draft.Answers[q.ID] = strings.Split(q.Key, "|")[0]
		}
	}
	draft.Answers[doc.Questions[1].ID] = "1/2"
	draft.Answers[doc.Questions[2].ID] = "9999"
	delete(draft.Answers, doc.Questions[4].ID)
	rev, saved, err := s.SaveHomeworkDraft(ctx, student, workID, draft, files)
	must(err)
	_, _, err = s.SaveHomeworkDraft(ctx, student, workID, draft, nil)
	if !errors.Is(err, apperr.ErrConflict) {
		t.Fatalf("stale draft: %v", err)
	}
	_, _, err = s.DownloadFileHomework(ctx, tutor, workID, saved.Files[0].ID)
	if !errors.Is(err, apperr.ErrNotFound) {
		t.Fatalf("tutor draft attachment access: %v", err)
	}
	submit := domain.HomeworkSubmitInput{Revision: rev, RequestID: id()}
	results := make(chan error, 2)
	for range 2 {
		go func() { results <- s.SubmitFileHomework(ctx, student, workID, submit) }()
	}
	for range 2 {
		must(<-results)
	}
	work, err = s.GetFileHomework(ctx, student, workID)
	must(err)
	if work.Status != "submitted" || len(work.History) != 1 || work.History[0].Test == nil ||
		work.History[0].Test.Correct != 8 || work.History[0].Test.Total != 10 || work.History[0].Test.Items[0].Key != "012" {
		t.Fatalf("incorrect test result: %+v", work.History)
	}
	fanout("assignment_submitted", 1, tutor, parent)
	queue, err := s.SearchAssignmentCards(ctx, tutor, 0, "review", "")
	must(err)
	if len(queue.Assignments) != 1 || queue.Assignments[0].ID != workID {
		t.Fatal("missing manual review")
	}
	_, _, err = s.DownloadFileHomework(ctx, tutor, workID, saved.Files[0].ID)
	must(err)
	var conversation string
	must(s.db.QueryRow(ctx, `select id::text from conversations where tutor_id=$1 and student_id=$2`, tutor.ID, student.ID).Scan(&conversation))
	messages, err := s.ListConversationMessages(ctx, tutor, conversation, MessagePageQuery{})
	must(err)
	if len(messages.Messages) != 1 || messages.Messages[0].Attachment == nil || messages.Messages[0].Attachment.HomeworkAttempt != 1 {
		t.Fatal("missing or duplicate chat card")
	}

	redo := doc.Questions[12].ID
	report := domain.HomeworkReportInput{Attempt: 1, Report: domain.HomeworkReport{Text: "Исправь №13", Marks: map[string]domain.HomeworkMark{redo: {Status: "redo"}}}}
	must(s.SaveHomeworkReport(ctx, tutor, workID, report))
	work, err = s.GetFileHomework(ctx, student, workID)
	must(err)
	if work.History[0].ReportDraft != nil || work.History[0].Report != nil {
		t.Fatal("draft report leaked")
	}
	report.Publish = true
	if !errors.Is(s.SaveHomeworkReport(ctx, tutor, workID, report), apperr.ErrConflict) {
		t.Fatal("stale report accepted")
	}
	report.Revision = 1
	must(s.SaveHomeworkReport(ctx, tutor, workID, report))
	must(s.SaveHomeworkReport(ctx, tutor, workID, report))
	work, err = s.GetFileHomework(ctx, student, workID)
	must(err)
	if work.Status != "revision" || work.History[0].Report == nil {
		t.Fatal("correction was not unlocked")
	}
	fanout("assignment_revision", 1, student, parent)
	fix := domain.HomeworkDraftInput{Attempt: 1, Revision: work.Revision, Written: map[string]string{redo: "Новое решение"},
		Answers: map[string]string{doc.Questions[0].ID: "013"}}
	_, _, err = s.SaveHomeworkDraft(ctx, student, workID, fix, nil)
	if !errors.Is(err, apperr.ErrBadRequest) {
		t.Fatalf("was able to change test in correction: %v", err)
	}
	fix.Answers = nil
	fix.Written[doc.Questions[3].ID] = "Задание не было возвращено"
	_, _, err = s.SaveHomeworkDraft(ctx, student, workID, fix, nil)
	if !errors.Is(err, apperr.ErrBadRequest) {
		t.Fatalf("was able to update another written task: %v", err)
	}
	delete(fix.Written, doc.Questions[3].ID)
	rev, _, err = s.SaveHomeworkDraft(ctx, student, workID, fix, nil)
	must(err)
	must(s.SubmitFileHomework(ctx, student, workID, domain.HomeworkSubmitInput{Attempt: 1, Revision: rev, RequestID: id()}))
	fanout("assignment_submitted", 2, tutor, parent)
	must(s.SaveHomeworkReport(ctx, tutor, workID, domain.HomeworkReportInput{Attempt: 2, Publish: true,
		Report: domain.HomeworkReport{Text: "Работа принята"}}))
	work, err = s.GetFileHomework(ctx, student, workID)
	must(err)
	fanout("assignment_graded", 1, student, parent)
	if work.Status != "done" || len(work.History) != 2 || work.History[1].Test != nil ||
		work.History[1].Report == nil || work.History[0].Test.Correct != 8 {
		t.Fatal("incorrect corrected homework history")
	}

	// Move a separate assignment past its actual deadline to exercise the delivery-time guard.
	late := domain.HomeworkIssueInput{Revision: 1, StudentIDs: []string{student.ID}, DueAt: due, RequestID: id()}
	lateDoc := domain.HomeworkDocument{Title: "Late", First: 1, Questions: []domain.HomeworkQuestion{{ID: id(), Type: "long_text", Prompt: "Write"}}}
	lateID := id()
	_, err = s.SaveHomeworkTemplate(ctx, tutor, lateID, domain.HomeworkTemplateInput{Document: lateDoc}, nil)
	must(err)
	lateIDs, err := s.IssueHomework(ctx, tutor, lateID, late)
	must(err)
	workID = lateIDs[0]
	exec(`update assignments set due_at=now()-interval '10 minutes' where id=$1`, workID)
	// Expansion compares scheduled_for with the database clock. Use that
	// same clock even if the Docker host and PostgreSQL are out of sync.
	var observedAt time.Time
	must(s.db.QueryRow(ctx, "select clock_timestamp()").Scan(&observedAt))
	for range 2 {
		must(s.EnqueueLessonReminders(ctx, observedAt))
	}
	fanout("assignment_overdue", 1, student, parent)
	must(s.db.QueryRow(ctx, `select count(*) from notifications where user_id in ($1,$2) and idempotency_key like 'assignment_overdue:'||$3::text||':%'`, student.ID, parent.ID, workID).Scan(&reminders))
	if reminders != 2 {
		t.Fatalf("expected two overdue notices, got %d", reminders)
	}

	for _, kind := range []string{"numeric", "long_text"} {
		t.Run(kind, func(t *testing.T) {
			templateID := id()
			q := domain.HomeworkQuestion{ID: id(), Type: kind, Prompt: "Условие №13"}
			if kind == "numeric" {
				q.Key = "1/0"
			}
			doc := domain.HomeworkDocument{Title: kind, First: 13, Questions: []domain.HomeworkQuestion{q}}
			_, err := s.SaveHomeworkTemplate(ctx, tutor, templateID, domain.HomeworkTemplateInput{Document: doc}, nil)
			must(err)
			issue := domain.HomeworkIssueInput{Revision: 1, StudentIDs: []string{student.ID}, DueAt: due, RequestID: id()}
			if kind == "numeric" {
				_, err = s.IssueHomework(ctx, tutor, templateID, issue)
				if !errors.Is(err, apperr.ErrBadRequest) {
					t.Fatalf("invalid key accepted: %v", err)
				}
				doc.Questions[0].Key = "2"
				_, err = s.SaveHomeworkTemplate(ctx, tutor, templateID, domain.HomeworkTemplateInput{Document: doc, Revision: 1}, nil)
				must(err)
				issue.Revision = 2
			}
			ids, err := s.IssueHomework(ctx, tutor, templateID, issue)
			must(err)
			in := domain.HomeworkDraftInput{}
			if kind == "numeric" {
				in.Answers = map[string]string{q.ID: "2"}
			} else {
				in.Comment = "Решение без баллов"
			}
			rev, _, err := s.SaveHomeworkDraft(ctx, student, ids[0], in, nil)
			must(err)
			must(s.SubmitFileHomework(ctx, student, ids[0], domain.HomeworkSubmitInput{RequestID: id(), Revision: rev}))
			work, err := s.GetFileHomework(ctx, student, ids[0])
			must(err)
			if kind == "numeric" && (work.Status != "done" || work.History[0].Test == nil) ||
				kind == "long_text" && (work.Status != "submitted" || work.History[0].Test != nil) {
				t.Fatalf("unexpected result for %s", kind)
			}
		})
	}
}
