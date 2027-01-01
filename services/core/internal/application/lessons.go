package application

import (
	"context"
	"time"

	"tutor-platform/services/core/internal/domain"
)

type lessonWorkflowRepository interface {
	UpdateLessonWorkflow(context.Context, domain.User, string, domain.LessonWorkflowInput,
		func(domain.LessonWorkflow) (domain.LessonWorkflow, error)) (domain.LessonWorkflow, error)
}

type Lessons struct {
	repository lessonWorkflowRepository
}

func NewLessons(repository lessonWorkflowRepository) Lessons {
	return Lessons{repository: repository}
}

func (l Lessons) ChangeWorkflow(ctx context.Context, actor domain.User, id string, input domain.LessonWorkflowInput) (domain.LessonWorkflow, error) {
	return l.repository.UpdateLessonWorkflow(ctx, actor, id, input, func(current domain.LessonWorkflow) (domain.LessonWorkflow, error) {
		return current.Advance(input, time.Now().UTC())
	})
}
