package store

import (
	"testing"
	"time"

	"tutor-platform/services/core/internal/domain"
	"tutor-platform/services/core/internal/platform"
)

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
