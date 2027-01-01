package application

import (
	"context"

	"tutor-platform/services/core/internal/domain"
)

type paymentRepository interface {
	ReconcilePayment(context.Context, domain.User, string, domain.PaymentDecision) error
}

type Billing struct {
	repository paymentRepository
}

func NewBilling(repository paymentRepository) Billing {
	return Billing{repository: repository}
}

func (b Billing) Reconcile(ctx context.Context, actor domain.User, paymentID string, decision domain.PaymentDecision) error {
	if err := decision.ValidateReconciliation(actor.Role, paymentID); err != nil {
		return err
	}
	return b.repository.ReconcilePayment(ctx, actor, paymentID, decision)
}
