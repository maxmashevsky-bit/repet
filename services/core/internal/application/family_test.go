package application

import (
	"context"
	"errors"
	"testing"

	"tutor-platform/services/core/internal/apperr"
	"tutor-platform/services/core/internal/domain"
)

type revokeFunc func(context.Context, domain.User, string) error

func (f revokeFunc) RevokeGuardianLink(ctx context.Context, actor domain.User, id string) error {
	return f(ctx, actor, id)
}

func TestFamilyRevoke(t *testing.T) {
	const id = "c2006410-790c-48af-a1bc-9d4db21c3701"
	actor := domain.User{ID: "actor", OrganizationID: "tenant", Role: domain.RoleStudent}
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	calls := 0
	family := NewFamily(revokeFunc(func(got context.Context, u domain.User, key string) error {
		calls++
		if got != ctx || u.ID != actor.ID || u.OrganizationID != actor.OrganizationID || u.Role != actor.Role || key != id {
			t.Fatal("session actor, request context or link changed")
		}
		return apperr.ErrNotFound
	}))
	if err := family.Revoke(ctx, actor, "invalid"); !errors.Is(err, apperr.ErrBadRequest) || calls != 0 {
		t.Fatalf("invalid link: err=%v calls=%d", err, calls)
	}
	if err := family.Revoke(ctx, actor, id); !errors.Is(err, apperr.ErrNotFound) || calls != 1 {
		t.Fatalf("repository result: err=%v calls=%d", err, calls)
	}
}
