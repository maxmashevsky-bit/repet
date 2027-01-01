package application

import (
	"context"

	"tutor-platform/services/core/internal/domain"
)

type paymentRepository interface {
	ReconcilePayment(context.Context, domain.User, string, domain.PaymentDecision) error
	ResolveRefund(context.Context, domain.User, string, domain.RefundResolution) error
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

func (b Billing) ResolveRefund(ctx context.Context, actor domain.User, paymentID string, input domain.RefundResolution) error {
	if err := input.Validate(); err != nil {
		return err
	}
	return b.repository.ResolveRefund(ctx, actor, paymentID, input)
}
