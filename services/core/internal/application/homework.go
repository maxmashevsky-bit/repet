package application

import (
	"context"

	"tutor-platform/services/core/internal/domain"
)

type homeworkRepository interface {
	SaveHomeworkDraft(context.Context, domain.User, string, domain.HomeworkDraftInput, []domain.AssignmentFileInput) (int, domain.HomeworkAnswers, error)
	SubmitFileHomework(context.Context, domain.User, string, domain.HomeworkSubmitInput) error
	GetFileHomework(context.Context, domain.User, string) (domain.FileHomework, error)
}

type Homework struct {
	repository homeworkRepository
}

func NewHomework(repository homeworkRepository) Homework {
	return Homework{repository: repository}
}

type HomeworkDraftResult struct {
	Revision int                    `json:"revision"`
	Draft    domain.HomeworkAnswers `json:"draft"`
}

func (h Homework) SaveDraft(ctx context.Context, actor domain.User, id string, input domain.HomeworkDraftInput, files []domain.AssignmentFileInput) (HomeworkDraftResult, error) {
	revision, draft, err := h.repository.SaveHomeworkDraft(ctx, actor, id, input, files)
	return HomeworkDraftResult{Revision: revision, Draft: draft}, err
}

func (h Homework) Submit(ctx context.Context, actor domain.User, id string, input domain.HomeworkSubmitInput) (domain.FileHomework, error) {
	if err := h.repository.SubmitFileHomework(ctx, actor, id, input); err != nil {
		return domain.FileHomework{}, err
	}
	return h.repository.GetFileHomework(ctx, actor, id)
}
