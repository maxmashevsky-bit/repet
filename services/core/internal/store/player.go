package store

import (
	"context"
	"encoding/json"
	"slices"
	"strings"
	"tutor-platform/services/core/internal/apperr"
	"tutor-platform/services/core/internal/domain"
	"tutor-platform/services/core/internal/platform"
)

type playerNavigation struct {
	step        string
	theorySeen  bool
	exampleSeen bool
	completed   bool
	hasExample  bool
	timedExam   bool
	exerciseIDs []string
	answeredIDs []string
}

func readPlayerNavigation(ctx context.Context, q catalogQuerier, actor domain.User, lessonID, runID string) (playerNavigation, error) {
	var state playerNavigation
	err := q.QueryRow(ctx, `select la.player_step,la.theory_seen,la.example_seen,la.completed_at is not null,
		v.example is not null and v.example<>'null'::jsonb,ss.deadline_at is not null,
		coalesce(ma.exercise_keys,ss.exercise_keys,rs.exercise_keys,
			array(select e.exercise_key from exercises e where e.version_id=la.version_id order by e.position,e.exercise_key)),
		array(select distinct e.exercise_key from exercise_attempts a join exercises e on e.id=a.exercise_id
			where a.learning_attempt_id=la.id and a.student_id=la.student_id)
		from learning_attempts la join lesson_versions v on v.id=la.version_id and v.lesson_id=la.lesson_id and v.sealed
		left join material_assignments ma on ma.assignment_id=la.assignment_id
		left join study_sessions ss on ss.learning_attempt_id=la.id
		left join learning_review_sessions rs on rs.learning_attempt_id=la.id
		where la.id=$1 and la.lesson_id=$2 and la.student_id=$3`, runID, lessonID, actor.ID).
		Scan(&state.step, &state.theorySeen, &state.exampleSeen, &state.completed, &state.hasExample, &state.timedExam, &state.exerciseIDs, &state.answeredIDs)
	return state, catalogError(err)
}

func (state playerNavigation) canVisit(step string) bool {
	if state.timedExam && !state.completed {
		return strings.HasPrefix(step, "exercise:") && slices.Contains(state.exerciseIDs, strings.TrimPrefix(step, "exercise:"))
	}
	if step == "theory" {
		return true
	}
	if step == "results" {
		return state.completed
	}
	if step == "example" {
		return state.hasExample && (state.theorySeen || state.step == "theory")
	}
	if state.timedExam {
		return strings.HasPrefix(step, "exercise:") && slices.Contains(state.exerciseIDs, strings.TrimPrefix(step, "exercise:"))
	}
	ready := state.theorySeen || state.step == "theory"
	if state.hasExample {
		ready = state.theorySeen && (state.exampleSeen || state.step == "example")
	}
	if !ready {
		return false
	}
	answered := make(map[string]struct{}, len(state.answeredIDs))
	for _, id := range state.answeredIDs {
		answered[id] = struct{}{}
	}
	for _, id := range state.exerciseIDs {
		if step == "exercise:"+id {
			return true
		}
		if _, ok := answered[id]; !ok {
			return false
		}
	}
	return false
}
func (s *Store) NavigateLearning(ctx context.Context, actor domain.User, lessonID, id string, in domain.LearningNavigateInput) (domain.LearningState, error) {
	var out domain.LearningState
	if !platform.ValidUUID(id) || !platform.ValidUUID(in.RequestID) || len(in.Step) > 60 {
		return out, apperr.ErrBadRequest
	}
	tx, err := s.db.Begin(ctx)
	if err != nil {
		return out, err
	}
	defer tx.Rollback(ctx)
	if err = lockLearning(ctx, tx, actor.ID); err != nil {
		return out, err
	}
	if err = lockLearningRunAccess(ctx, tx, actor, lessonID, id); err != nil {
		return out, err
	}
	payload, _ := json.Marshal(map[string]string{"lesson_id": lessonID, "id": id, "step": in.Step})
	previous, err := learningReplay(ctx, tx, actor.ID, in.RequestID, "navigate", payload)
	if err != nil {
		return out, err
	}
	if previous == "" {
		state, err := readPlayerNavigation(ctx, tx, actor, lessonID, id)
		if err != nil {
			return out, err
		}
		if !state.canVisit(in.Step) {
			return out, apperr.ErrInvalidState
		}
		theory := state.theorySeen || in.Step != "theory"
		example := state.exampleSeen || strings.HasPrefix(in.Step, "exercise:") || in.Step == "results"
		if _, err = tx.Exec(ctx, `update learning_attempts set player_step=$2,theory_seen=$3,example_seen=$4 where id=$1`, id, in.Step, theory, example); err != nil {
			return out, err
		}
		if err = learningEvent(ctx, tx, actor.ID, in.RequestID, id, "navigate", payload); err != nil {
			return out, err
		}
	}
	if err = tx.Commit(ctx); err != nil {
		return out, err
	}
	return s.getLearningSnapshot(ctx, actor, lessonID, id, in.ProgressOnly)
}
func (s *Store) LearningSolution(ctx context.Context, actor domain.User, lessonID, id, exerciseID string) (domain.LearningSolution, error) {
	out := domain.LearningSolution{ExerciseID: exerciseID}
	if !platform.ValidUUID(id) || !platform.ValidUUID(exerciseID) {
		return out, apperr.ErrBadRequest
	}
	state, err := s.GetLearningProgress(ctx, actor, lessonID, id)
	if err != nil {
		return out, err
	}
	var activeExam bool
	if err = s.db.QueryRow(ctx, `select exists(select 1 from learning_attempts where student_id=$1 and lesson_id=$2 and mode='exam' and completed_at is null)`, actor.ID, lessonID).Scan(&activeExam); err != nil {
		return out, err
	}
	if activeExam {
		return out, apperr.ErrInvalidState
	}
	if state.Attempt.Mode == "exam" && state.Attempt.CompletedAt == nil {
		return out, apperr.ErrInvalidState
	}
	var latest *domain.ExerciseAttempt
	for i := range state.Answers {
		if state.Answers[i].ExerciseID == exerciseID {
			latest = &state.Answers[i]
			break
		}
	}
	if latest == nil {
		return out, apperr.ErrInvalidState
	}
	if latest.Kind == "long_text" && latest.ReviewedAt == nil {
		return out, apperr.ErrInvalidState
	}
	var key, text string
	err = s.db.QueryRow(ctx, `select case when exists(select 1 from html_conversions h where h.learning_lesson_id=v.lesson_id and h.protected_assessment) then '' else k.answer end,k.explanation
		from exercises e join exercise_answer_keys k on k.exercise_id=e.id join lesson_versions v on v.id=e.version_id
		where e.version_id=$1 and e.exercise_key=$2`, state.Attempt.VersionID, exerciseID).Scan(&key, &text)
	if err != nil {
		return out, catalogError(err)
	}
	if strings.TrimSpace(text) == "" {
		if latest.Kind == "long_text" {
			text = latest.Feedback
		} else if key != "" {
			var options []string
			if json.Unmarshal([]byte(key), &options) == nil {
				key = strings.Join(options, ", ")
			}
			text = "Ответ: " + key
		}
	}
	out.Text = text
	out.Available = strings.TrimSpace(text) != ""
	return out, nil
}
