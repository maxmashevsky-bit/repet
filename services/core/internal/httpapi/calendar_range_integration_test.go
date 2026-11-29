package httpapi

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"tutor-platform/services/core/internal/auth"
	"tutor-platform/services/core/internal/domain"
	"tutor-platform/services/core/internal/platform"
	"tutor-platform/services/core/internal/store"
)

func TestCalendarRangePostgres(t *testing.T) {
	dsn := os.Getenv("TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("TEST_DATABASE_URL is not set; calendar range PostgreSQL integration not verified")
	}
	pool, err := pgxpool.New(t.Context(), dsn)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	if err := store.Migrate(t.Context(), pool, filepath.Join("..", "..", "migrations")); err != nil {
		t.Fatal(err)
	}
	st := store.New(pool)
	id := func() string {
		t.Helper()
		value, err := platform.NewUUID()
		if err != nil {
			t.Fatal(err)
		}
		return value
	}
	exec := func(query string, args ...any) {
		t.Helper()
		if _, err := pool.Exec(t.Context(), query, args...); err != nil {
			t.Fatal(err)
		}
	}
	org, foreignOrg := id(), id()
	exec(`insert into organizations(id,name) values($1,'Calendar range fixture'),($2,'Foreign calendar fixture')`, org, foreignOrg)
	// All fixture data belongs to these two new organizations in the dedicated test DB.
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		for _, query := range []string{
			`delete from lessons where organization_id in($1,$2)`,
			`delete from relations where organization_id in($1,$2)`,
			`delete from tutor_profiles where user_id in(select id from users where organization_id in($1,$2))`,
			`delete from student_profiles where user_id in(select id from users where organization_id in($1,$2))`,
			`delete from users where organization_id in($1,$2)`,
			`delete from organizations where id in($1,$2)`,
		} {
			if _, err := pool.Exec(ctx, query, org, foreignOrg); err != nil {
				t.Error("calendar fixture cleanup", err)
			}
		}
	})
	type actor struct {
		user    domain.User
		session string
	}
	newActor := func(organization string, role domain.Role) actor {
		t.Helper()
		userID := id()
		exec(`insert into users(id,organization_id,email,display_name,role) values($1,$2,$3,'Calendar fixture',$4)`, userID, organization, userID+"@example.test", role)
		user, err := st.GetUser(t.Context(), userID)
		if err != nil {
			t.Fatal(err)
		}
		session, err := st.CreateSession(t.Context(), user, "calendar-range-test", "127.0.0.1")
		if err != nil {
			t.Fatal(err)
		}
		return actor{user, session}
	}
	tutor, student := newActor(org, domain.RoleTutor), newActor(org, domain.RoleStudent)
	other, otherStudent := newActor(org, domain.RoleTutor), newActor(org, domain.RoleStudent)
	foreign, foreignStudent := newActor(foreignOrg, domain.RoleTutor), newActor(foreignOrg, domain.RoleStudent)
	admin, foreignAdmin := newActor(org, domain.RoleAdmin), newActor(foreignOrg, domain.RoleAdmin)
	relation := func(teacher, pupil actor) string {
		key := id()
		exec(`insert into relations(id,organization_id,tutor_id,student_id,status) values($1,$2,$3,$4,'active')`, key, teacher.user.OrganizationID, teacher.user.ID, pupil.user.ID)
		return key
	}
	ownRelation, otherRelation, foreignRelation := relation(tutor, student), relation(other, otherStudent), relation(foreign, foreignStudent)
	from := time.Date(2032, 3, 1, 0, 0, 0, 0, time.UTC)
	to := from.AddDate(0, 0, 7)
	insertLessons := func(teacher, pupil actor, relation string, start time.Time, count int) {
		exec(`insert into lessons(id,organization_id,relation_id,tutor_id,student_id,title,starts_at,ends_at,status,created_by)
		select gen_random_uuid(),$1,$2,$3,$4,'Calendar range fixture',$5::timestamptz,$5::timestamptz+interval '30 minutes','scheduled',$3
		from generate_series(1,$6::int)`, teacher.user.OrganizationID, relation, teacher.user.ID, pupil.user.ID, start, count)
	}
	insertLessons(tutor, student, ownRelation, from, 101)
	insertLessons(tutor, student, ownRelation, to, 1) // exclusive upper boundary
	insertLessons(tutor, student, ownRelation, from.Add(-time.Minute), 1)
	insertLessons(tutor, student, ownRelation, from.AddDate(0, 1, 0), 150)
	insertLessons(other, otherStudent, otherRelation, from, 1)
	insertLessons(foreign, foreignStudent, foreignRelation, from, 1)
	oldPage, err := st.ListLessonsPage(t.Context(), tutor.user, 0)
	if err != nil || len(oldPage) != 100 || !oldPage[99].StartsAt.After(to) {
		t.Fatal("fixture must reproduce dashboard first-100 omission", len(oldPage), err)
	}
	s := &Server{store: st, provider: auth.DevProvider{}, log: slog.New(slog.NewTextHandler(io.Discard, nil))}
	router := chi.NewRouter()
	router.Group(func(r chi.Router) { r.Use(s.authenticate); s.calendarRoutes(r) })
	server := httptest.NewServer(router)
	defer server.Close()
	call := func(a actor, offset int, extra url.Values, wantStatus int) store.CalendarLessonsPage {
		t.Helper()
		query := url.Values{"from": {from.Format(time.RFC3339)}, "to": {to.Format(time.RFC3339)}, "offset": {strconv.Itoa(offset)}}
		for key, values := range extra {
			query[key] = values
		}
		req, err := http.NewRequest("GET", server.URL+"/api/v1/calendar/lessons?"+query.Encode(), nil)
		if err != nil {
			t.Fatal(err)
		}
		if a.session != "" {
			req.AddCookie(&http.Cookie{Name: store.SessionCookieName, Value: a.session})
		}
		response, err := server.Client().Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer response.Body.Close()
		if response.StatusCode != wantStatus {
			body, _ := io.ReadAll(response.Body)
			t.Fatalf("calendar status %d want %d: %s", response.StatusCode, wantStatus, body)
		}
		var page store.CalendarLessonsPage
		if wantStatus == 200 {
			if err := json.NewDecoder(response.Body).Decode(&page); err != nil {
				t.Fatal(err)
			}
		}
		return page
	}
	call(actor{}, 0, nil, 401)
	for _, a := range []actor{tutor, student} {
		first, second := call(a, 0, nil, 200), call(a, 100, nil, 200)
		if len(first.Lessons) != 100 || !first.HasMore || first.NextOffset != 100 || len(second.Lessons) != 1 || second.HasMore || second.NextOffset != 101 {
			t.Fatal("range pagination", first, second)
		}
		all := append(first.Lessons, second.Lessons...)
		for index, lesson := range all {
			if lesson.TutorID != tutor.user.ID || !lesson.StartsAt.Equal(from) || (index > 0 && all[index-1].ID >= lesson.ID) {
				t.Fatal("foreign lesson, boundary or unstable tied ordering", lesson)
			}
		}
		if page := call(a, 101, nil, 200); len(page.Lessons) != 0 || page.HasMore {
			t.Fatal("terminal page", page)
		}
	}
	for _, a := range []actor{other, otherStudent, foreign, foreignAdmin} {
		if page := call(a, 0, nil, 200); len(page.Lessons) != 1 || page.HasMore {
			t.Fatal("role/organization isolation", a.user.ID, page)
		}
	}
	if page := call(admin, 100, nil, 200); len(page.Lessons) != 2 || page.HasMore {
		t.Fatal("admin must retain same-organization semantics", page)
	}
	foreignActor := tutor.user
	foreignActor.OrganizationID = foreignOrg
	if page, err := st.ListCalendarLessons(t.Context(), foreignActor, from, to, 0); err != nil || len(page.Lessons) != 0 {
		t.Fatal("participant match must not bypass actor organization", page, err)
	}
	for _, extra := range []url.Values{{"role": {"admin"}}, {"organization_id": {foreignOrg}}, {"lesson_id": {id()}}, {"to": {from.Add(94 * 24 * time.Hour).Format(time.RFC3339)}}} {
		call(tutor, 0, extra, 400)
	}
	call(tutor, 100001, nil, 400)
}
