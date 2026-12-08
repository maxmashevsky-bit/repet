package store

import (
	"errors"
	"testing"
	"time"

	"tutor-platform/services/core/internal/apperr"
	"tutor-platform/services/core/internal/domain"
	"tutor-platform/services/core/internal/platform"
)

func TestAssignmentDraftVisibilityPostgres(t *testing.T) {
	st, pool := authTestStore(t)
	student, _ := authTestUser(t, st)
	id, err := platform.NewUUID()
	if err != nil {
		t.Fatal(err)
	}
	tutor, _, err := st.RegisterUser(t.Context(), id+"@example.test", "Assignment tutor", "FixturePassword123!", domain.RoleTutor, "test", "127.0.0.1")
	if err != nil {
		t.Fatal(err)
	}
	_, token, err := st.CreateInvitation(t.Context(), tutor, student.Email, student.DisplayName)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := st.AcceptInvitation(t.Context(), student, token); err != nil {
		t.Fatal(err)
	}
	var assignmentID, fileID string
	err = pool.QueryRow(t.Context(), `
		insert into assignments(id,organization_id,tutor_id,student_id,title,subject,topic,body,status,due_at)
		values(gen_random_uuid(),$1,$2,$3,'Draft exercise','Math','Fixtures','Problem','draft',now()+interval '1 day')
		returning id::text`, tutor.OrganizationID, tutor.ID, student.ID).Scan(&assignmentID)
	if err != nil {
		t.Fatal(err)
	}
	err = pool.QueryRow(t.Context(), `
		insert into assignment_files(assignment_id,purpose,position,filename,content_type,size_bytes,sha256,data)
		values($1,'condition',0,'example.pdf','application/pdf',1,repeat('a',64),decode('ab','hex'))
		returning id::text`, assignmentID).Scan(&fileID)
	if err != nil {
		t.Fatal(err)
	}

	page, err := st.SearchAssignments(t.Context(), student, 0, "", "")
	if err != nil || len(page.Assignments) != 0 {
		t.Fatalf("student assignments: %+v, %v", page, err)
	}
	cards, err := st.SearchAssignmentCards(t.Context(), student, 0, "", "")
	if err != nil || len(cards.Assignments) != 0 {
		t.Fatalf("student assignment cards: %+v, %v", cards, err)
	}
	if _, err := st.GetAssignment(t.Context(), student, assignmentID); !errors.Is(err, apperr.ErrNotFound) {
		t.Fatalf("student draft access = %v, want not found", err)
	}
	if _, _, err := st.DownloadAssignmentFile(t.Context(), student, assignmentID, fileID); !errors.Is(err, apperr.ErrNotFound) {
		t.Fatalf("student draft attachment access = %v, want not found", err)
	}
	if assignment, err := st.GetAssignment(t.Context(), tutor, assignmentID); err != nil || assignment.Status != "draft" || len(assignment.Files) != 1 {
		t.Fatalf("tutor draft: %+v, %v", assignment, err)
	}
	today := time.Now().UTC().Truncate(24 * time.Hour)
	filter := domain.AnalyticsFilter{From: today.AddDate(0, 0, -1), To: today.AddDate(0, 0, 1)}
	if report, err := st.LearningAnalytics(t.Context(), student, student.ID, filter); err != nil || report.Homework.Total != 0 {
		t.Fatalf("student draft homework count: %+v, %v", report.Homework, err)
	}

	if _, err := pool.Exec(t.Context(), `update assignments set status='assigned' where id=$1`, assignmentID); err != nil {
		t.Fatal(err)
	}
	if assignment, err := st.GetAssignment(t.Context(), student, assignmentID); err != nil || assignment.Status != "assigned" || len(assignment.Files) != 1 {
		t.Fatalf("published assignment: %+v, %v", assignment, err)
	}
	if file, _, err := st.DownloadAssignmentFile(t.Context(), student, assignmentID, fileID); err != nil || file.Filename != "example.pdf" {
		t.Fatalf("published assignment attachment: %+v, %v", file, err)
	}
	if report, err := st.LearningAnalytics(t.Context(), student, student.ID, filter); err != nil || report.Homework.Total != 1 {
		t.Fatalf("student published homework count: %+v, %v", report.Homework, err)
	}
}

func TestAssignmentSearchPostgres(t *testing.T) {
	st, pool := authTestStore(t)
	pupil, _ := authTestUser(t, st)
	stranger, _ := authTestUser(t, st)
	id, err := platform.NewUUID()
	if err != nil {
		t.Fatal(err)
	}
	teacher, _, err := st.RegisterUser(t.Context(), id+"@example.test", "Assignment tutor", "FixturePassword123!", domain.RoleTutor, "test", "127.0.0.1")
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC().Truncate(time.Second)
	_, err = pool.Exec(t.Context(), `
		insert into assignments(id,organization_id,tutor_id,student_id,title,subject,topic,body,status,due_at,max_score)
		select gen_random_uuid(),$1,$2,$3,case when i=101 then 'Tail target' else 'Earlier' end,
		  'Math','Fixtures','Problem',case when i=101 then 'submitted' else 'done' end,$4::timestamptz+(i*interval '1 minute'),10
		from generate_series(1,101) i`, pupil.OrganizationID, teacher.ID, pupil.ID, now)
	if err != nil {
		t.Fatal(err)
	}
	page, err := st.SearchAssignments(t.Context(), pupil, 0, "", "")
	if err != nil || len(page.Assignments) != 100 || !page.HasMore || page.NextOffset != 100 {
		t.Fatalf("first page: length=%d hasMore=%t next=%d: %v", len(page.Assignments), page.HasMore, page.NextOffset, err)
	}
	tail, err := st.SearchAssignments(t.Context(), pupil, page.NextOffset, "", "")
	if err != nil || len(tail.Assignments) != 1 || tail.HasMore || tail.Assignments[0].Title != "Tail target" {
		t.Fatalf("second page: %+v: %v", tail, err)
	}
	matched, err := st.SearchAssignments(t.Context(), teacher, 0, "review", "TAIL")
	if err != nil || len(matched.Assignments) != 1 || matched.Assignments[0].ID != tail.Assignments[0].ID {
		t.Fatalf("search: %+v: %v", matched, err)
	}
	hidden, err := st.SearchAssignments(t.Context(), stranger, 0, "", "TAIL")
	if err != nil || len(hidden.Assignments) != 0 {
		t.Fatalf("unrelated student: %+v: %v", hidden, err)
	}
}
