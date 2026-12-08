package store

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"tutor-platform/services/core/internal/apperr"
	"tutor-platform/services/core/internal/domain"
	"tutor-platform/services/core/internal/platform"
)

func TestHTMLReplaySingleConnectionPostgres(t *testing.T) {
	dsn := os.Getenv("TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("TEST_DATABASE_URL is not set")
	}
	config, err := pgxpool.ParseConfig(dsn)
	if err != nil {
		t.Fatal(err)
	}
	config.MaxConns = 1
	pool, err := pgxpool.NewWithConfig(t.Context(), config)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	ctx, cancel := context.WithTimeout(t.Context(), 45*time.Second)
	defer cancel()
	if err = Migrate(ctx, pool, filepath.Join("..", "..", "migrations")); err != nil {
		t.Fatal(err)
	}
	st := New(pool)
	id := func() string {
		t.Helper()
		value, err := platform.NewUUID()
		if err != nil {
			t.Fatal(err)
		}
		return value
	}
	register := func(role domain.Role) (domain.User, string) {
		t.Helper()
		user, token, err := st.RegisterUser(ctx, id()+"@example.test", "HTML replay fixture", "Password123!", role, "test", "127.0.0.1")
		if err != nil {
			t.Fatal(err)
		}
		return user, token
	}
	tutor, _ := register(domain.RoleTutor)
	student, studentToken := register(domain.RoleStudent)
	otherTutor, _ := register(domain.RoleTutor)
	_, token, err := st.CreateInvitation(ctx, tutor, student.Email, student.DisplayName)
	if err != nil {
		t.Fatal(err)
	}
	relation, err := st.AcceptInvitation(ctx, student, token)
	if err != nil {
		t.Fatal(err)
	}
	course, err := st.CreateCourse(ctx, tutor, domain.CourseInput{Title: "HTML replay", Track: "school", GradeMin: 5, GradeMax: 7, Difficulty: 1, Visibility: "linked_students"})
	if err != nil {
		t.Fatal(err)
	}
	topic, err := st.CreateTopic(ctx, tutor, course.ID, domain.TopicInput{Title: "Replay topic"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err = st.PublishCourse(ctx, tutor, course.ID); err != nil {
		t.Fatal(err)
	}
	if _, err = st.PublishTopic(ctx, tutor, topic.ID); err != nil {
		t.Fatal(err)
	}
	source := `<!doctype html><html><head><title>Original</title></head><body>Version one<script>const original=1;</script></body></html>`
	input := domain.HTMLImportInput{RequestID: id(), CourseID: course.ID, TopicID: topic.ID, Track: "school", GradeMin: 5, GradeMax: 7, Difficulty: 1, Filename: "lesson.html", Source: source, RightsStatus: "own"}
	lesson, err := st.ImportHTMLLesson(ctx, tutor, "", input)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = st.PublishHTMLLesson(ctx, tutor, lesson.ID, lesson.Version.ID); err != nil {
		t.Fatal(err)
	}
	assignInput := domain.HTMLAssignInput{RequestID: id(), StudentID: student.ID, DueAt: time.Now().UTC().Add(24 * time.Hour)}
	assignment, err := st.AssignHTMLLesson(ctx, tutor, lesson.ID, assignInput)
	if err != nil {
		t.Fatal(err)
	}
	nextInput := input
	nextInput.RequestID = id()
	nextInput.Source = `<!doctype html><html><head><title>Latest</title></head><body>Version two</body></html>`
	next, err := st.ImportHTMLLesson(ctx, tutor, lesson.ID, nextInput)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = st.PublishHTMLLesson(ctx, tutor, lesson.ID, next.Version.ID); err != nil {
		t.Fatal(err)
	}

	t.Run("import replay releases connection and preserves original version", func(t *testing.T) {
		ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
		defer cancel()
		for range 2 {
			replay, err := st.ImportHTMLLesson(ctx, tutor, "", input)
			if err != nil {
				t.Fatalf("import replay with MaxConns=1: %v", err)
			}
			if replay.ID != lesson.ID || replay.Version.ID != lesson.Version.ID || replay.Version.Number != 1 {
				t.Fatalf("import replay returned a different version: %+v", replay)
			}
		}
		replay, err := st.ImportHTMLLesson(ctx, tutor, lesson.ID, nextInput)
		if err != nil || replay.ID != lesson.ID || replay.Version.ID != next.Version.ID {
			t.Fatalf("version import replay: %+v, %v", replay, err)
		}
		original, err := st.HTMLOriginal(ctx, tutor, lesson.ID, lesson.Version.ID)
		if err != nil || original != source {
			t.Fatalf("original source changed: %v", err)
		}
	})
	t.Run("assign replay releases connection and preserves pinned source", func(t *testing.T) {
		ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
		defer cancel()
		for range 2 {
			replay, err := st.AssignHTMLLesson(ctx, tutor, lesson.ID, assignInput)
			if err != nil {
				t.Fatalf("assign replay with MaxConns=1: %v", err)
			}
			if replay.ID != assignment.ID || replay.HTML == nil || replay.HTML.LessonID != lesson.ID || replay.HTML.VersionID != lesson.Version.ID || !replay.DueAt.Equal(assignment.DueAt) {
				t.Fatalf("assignment replay changed its snapshot: %+v", replay)
			}
		}
		pinned, err := st.GetHTMLLesson(ctx, student, lesson.ID, "", assignment.ID)
		if err != nil || pinned.Version.ID != lesson.Version.ID {
			t.Fatalf("student lost pinned version after publication: %+v, %v", pinned, err)
		}
		grant, err := st.CreateHTMLPreview(ctx, student, studentToken, lesson.ID, "", assignment.ID)
		if err != nil {
			t.Fatal(err)
		}
		original, err := st.ReadHTMLPreview(ctx, grant, false, false)
		if err != nil || original != source {
			t.Fatalf("assignment preview did not retain pinned source: %v", err)
		}
	})
	t.Run("replay rejects changed payloads", func(t *testing.T) {
		ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
		defer cancel()
		changed := input
		changed.Source = nextInput.Source
		if _, err := st.ImportHTMLLesson(ctx, tutor, "", changed); !errors.Is(err, apperr.ErrConflict) {
			t.Fatalf("changed import replay: %v", err)
		}
		changedAssign := assignInput
		changedAssign.DueAt = changedAssign.DueAt.Add(time.Hour)
		if _, err := st.AssignHTMLLesson(ctx, tutor, lesson.ID, changedAssign); !errors.Is(err, apperr.ErrConflict) {
			t.Fatalf("changed assignment replay: %v", err)
		}
		if _, err := st.AssignHTMLLesson(ctx, tutor, id(), assignInput); !errors.Is(err, apperr.ErrConflict) {
			t.Fatalf("assignment replay for another lesson: %v", err)
		}
	})
	t.Run("replay retains actor and organization scope", func(t *testing.T) {
		wrongOrganization := tutor
		wrongOrganization.OrganizationID = id()
		for _, tc := range []struct {
			name  string
			actor domain.User
			want  error
		}{
			{"student", student, apperr.ErrForbidden},
			{"another tutor", otherTutor, apperr.ErrNotFound},
			{"another organization", wrongOrganization, apperr.ErrNotFound},
		} {
			t.Run(tc.name, func(t *testing.T) {
				ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
				defer cancel()
				if _, err := st.ImportHTMLLesson(ctx, tc.actor, "", input); !errors.Is(err, tc.want) {
					t.Fatalf("import actor scope: %v, want %v", err, tc.want)
				}
				if _, err := st.AssignHTMLLesson(ctx, tc.actor, lesson.ID, assignInput); !errors.Is(err, tc.want) {
					t.Fatalf("assignment actor scope: %v, want %v", err, tc.want)
				}
			})
		}
	})
	t.Run("assignment replay rechecks revoked relation", func(t *testing.T) {
		ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
		defer cancel()
		if _, err := pool.Exec(ctx, `update relations set status='blocked' where id=$1`, relation.ID); err != nil {
			t.Fatal(err)
		}
		if _, err := st.AssignHTMLLesson(ctx, tutor, lesson.ID, assignInput); !errors.Is(err, apperr.ErrNotFound) {
			t.Fatalf("revoked relation replay: %v", err)
		}
	})
	t.Run("replays do not duplicate writes", func(t *testing.T) {
		ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
		defer cancel()
		var lessons, versions, assignments, notifications int
		err := pool.QueryRow(ctx, `select
 (select count(*) from html_lessons where author_id=$1),
 (select count(*) from html_lesson_versions where lesson_id=$2),
 (select count(*) from html_assignment_links h join assignments a on a.id=h.assignment_id where a.tutor_id=$1),
 (select count(*) from notifications where idempotency_key=$3)`, tutor.ID, lesson.ID, "html-assignment:"+assignment.ID).Scan(&lessons, &versions, &assignments, &notifications)
		if err != nil {
			t.Fatal(err)
		}
		if lessons != 1 || versions != 2 || assignments != 1 || notifications != 1 {
			t.Fatalf("replay wrote duplicates: lessons=%d versions=%d assignments=%d notifications=%d", lessons, versions, assignments, notifications)
		}
	})
}
