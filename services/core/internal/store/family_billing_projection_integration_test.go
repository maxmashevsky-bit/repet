package store

import (
	"testing"
	"time"

	"tutor-platform/services/core/internal/domain"
	"tutor-platform/services/core/internal/platform"
)

func TestFamilyBillingProjectionCoverageStartPostgres(t *testing.T) {
	st, db := authTestStore(t)
	ctx := t.Context()
	student, _ := authTestUser(t, st)
	guardian, _ := authTestUser(t, st)
	createTutor := func() domain.User {
		t.Helper()
		id, err := platform.NewUUID()
		if err != nil {
			t.Fatal(err)
		}
		tutor, _, err := st.RegisterUser(ctx, id+"@example.test", "Billing tutor", "FixturePassword123!", domain.RoleTutor, "test", "127.0.0.1")
		if err != nil {
			t.Fatal(err)
		}
		return tutor
	}
	createRelation := func(tutor domain.User) string {
		t.Helper()
		var id string
		err := db.QueryRow(ctx, `insert into relations(id,organization_id,tutor_id,student_id,status)
			values(gen_random_uuid(),$1,$2,$3,'active') returning id`,
			tutor.OrganizationID, tutor.ID, student.ID).Scan(&id)
		if err != nil {
			t.Fatal(err)
		}
		return id
	}
	tutor, other := createTutor(), createTutor()
	relationID, otherRelationID := createRelation(tutor), createRelation(other)
	finish := time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)
	before, after := finish.Add(-time.Hour), finish.Add(time.Hour)
	lesson := func(owner domain.User, relationID, status string, planned time.Time, actual *time.Time) {
		t.Helper()
		if _, err := db.Exec(ctx, `insert into lessons(id,organization_id,relation_id,tutor_id,student_id,title,
			starts_at,ends_at,status,created_by,actual_started_at,actual_finished_at)
			values(gen_random_uuid(),$1,$2,$3,$4,'Billing fixture',$5::timestamptz-interval '40 minutes',
				$5,$6,$3,$7::timestamptz-interval '40 minutes',$7)`,
			owner.OrganizationID, relationID, owner.ID, student.ID, planned, status, actual); err != nil {
			t.Fatal(err)
		}
	}
	lesson(tutor, relationID, "completed", after, &finish)
	lesson(tutor, relationID, "cancelled", after, nil)
	lesson(other, otherRelationID, "completed", after, nil)

	for _, tc := range []struct {
		name      string
		confirmed *time.Time
		second    bool
		credited  int
		used      int
	}{
		{name: "pending"},
		{name: "confirmed before completion", confirmed: &before, credited: 3, used: 1},
		{name: "confirmed at completion", confirmed: &finish, credited: 3, used: 1},
		{name: "confirmed after actual completion", confirmed: &after, credited: 3},
		{name: "second package keeps first coverage boundary", confirmed: &before, second: true, credited: 6, used: 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := db.Exec(ctx, "delete from family_lesson_payments where relation_id=$1", relationID); err != nil {
				t.Fatal(err)
			}
			insert := func(decided *time.Time) {
				t.Helper()
				if _, err := db.Exec(ctx, `insert into family_lesson_payments(relation_id,guardian_id,request_id,lessons,
					price_kopecks,receipt_type,receipt_hash,receipt_image,created_at,status,decided_at)
					values($1,$2,gen_random_uuid(),3,120000,'image/png',digest(gen_random_uuid()::text,'sha256'),
						decode('01','hex'),$3,case when $4::timestamptz is null then 'pending' else 'confirmed' end,$4)`,
					relationID, guardian.ID, before.Add(-time.Hour), decided); err != nil {
					t.Fatal(err)
				}
			}
			insert(tc.confirmed)
			if tc.second {
				insert(&after)
			}
			rows, err := st.FamilyBillingAccounts(ctx, tutor, student.ID)
			if err != nil || len(rows) != 1 {
				t.Fatalf("expected one billing account: len=%d error=%v", len(rows), err)
			}
			account := rows[0]
			if account.CreditedLessons != tc.credited || account.UsedLessons != tc.used || account.Balance != tc.credited-tc.used {
				t.Fatalf("credited=%d used=%d balance=%d", account.CreditedLessons, account.UsedLessons, account.Balance)
			}
		})
	}
}
