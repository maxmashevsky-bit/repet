package store

import (
	"testing"
	"time"

	"tutor-platform/services/core/internal/domain"
)

func TestReleaseHomeworkGrading(t *testing.T) {
	for _, tc := range []struct{ kind, key, input, want string }{
		{"numeric", "12", " +12 ", "correct"}, {"numeric", "-3", "−3", "correct"},
		{"numeric", "-3", "–3", "correct"}, {"numeric", "-3", "—3", "correct"},
		{"numeric", "0", "-0", "correct"}, {"numeric", "1/2", "0,5", "correct"},
		{"numeric", "0.5", " 1 / 2 ", "correct"}, {"numeric", "0,5", "0.5", "correct"},
		{"numeric", "1|2|3", "2", "correct"}, {"text", "А Б", " а  б ", "correct"},
		{"text", "012", "12", "incorrect"}, {"text", "012", " 012 ", "correct"},
		{"numeric", "1", "1/0", "incorrect"}, {"numeric", "1", "1x", "incorrect"},
		{"numeric", "1", "   ", "blank"}, {"numeric", "1", "1–2", "incorrect"},
	} {
		t.Run(tc.kind+"_"+tc.input, func(t *testing.T) {
			doc := domain.HomeworkDocument{First: 13, Questions: []domain.HomeworkQuestion{{ID: "a", Type: "long_text"}, {ID: "b", Type: tc.kind, Key: tc.key}}}
			got := gradeHomeworkTest(doc, map[string]string{"a": "42", "b": tc.input})
			if got == nil || got.Total != 1 || len(got.Items) != 1 || got.Items[0].Number != 14 || got.Items[0].Status != tc.want || (got.Correct == 1) != (tc.want == "correct") {
				t.Fatalf("expected %s, got %+v", tc.want, got)
			}
			doc.Questions = doc.Questions[:1]
			if gradeHomeworkTest(doc, nil) != nil {
				t.Fatal("written-only work received a test score")
			}
		})
	}
}

func TestReleaseLessonHomeworkActions(t *testing.T) {
	now := time.Now().UTC()
	w := domain.LessonWorkflow{Status: "completed", FinishedAt: &now}
	change := func(action string) (domain.LessonWorkflow, error) {
		return advanceLessonWorkflow(w, domain.LessonWorkflowInput{Revision: &w.Revision, Action: action}, now)
	}
	later, err := change("homework_later")
	if err != nil || later.HomeworkDueAt == nil || !later.HomeworkDueAt.Equal(now.Add(30*time.Minute)) {
		t.Fatal(later, err)
	}
	w = later
	none, err := change("homework_none")
	if err != nil || none.HomeworkDueAt != nil || !none.HomeworkSkipped {
		t.Fatal(none, err)
	}
	w = none
	if _, err = change("homework_later"); err == nil {
		t.Fatal("reopened skipped homework")
	}
}
