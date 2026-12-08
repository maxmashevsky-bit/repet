package identity

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"testing"
	"time"

	"tutor-platform/services/core/internal/apperr"
	"tutor-platform/services/core/internal/domain"
)

type loginFixture struct {
	loginErr, reserveErr          error
	retry                         time.Duration
	subject                       string
	attempts, releases, allowance int
	releaseCtxErr                 error
	completedWith                 error
}

func (f *loginFixture) LoginWithMFA(context.Context, string, string, string, string, string, []byte) (domain.User, string, error) {
	f.attempts++
	return domain.User{}, "session", f.loginErr
}

func (f *loginFixture) ReserveLoginAttempt(_ context.Context, subject string, maximum int) (func(context.Context, error) error, time.Duration, error) {
	f.subject, f.allowance = subject, maximum
	return func(ctx context.Context, outcome error) error {
		f.releases++
		f.releaseCtxErr = ctx.Err()
		f.completedWith = outcome
		return nil
	}, f.retry, f.reserveErr
}

func TestLoginQuotaReservation(t *testing.T) {
	infrastructure := errors.New("database unavailable")
	for _, tc := range []struct {
		name                 string
		loginErr, reserveErr error
		retry                time.Duration
		attempts, releases   int
	}{
		{name: "success returns reservation", attempts: 1, releases: 1},
		{name: "invalid credentials complete a failed attempt", loginErr: apperr.ErrUnauthorized, attempts: 1, releases: 1},
		{name: "a required MFA code does not count as bad credentials", loginErr: apperr.ErrMFARequired, attempts: 1, releases: 1},
		{name: "database error returns reservation", loginErr: infrastructure, attempts: 1, releases: 1},
		{name: "full quota avoids authentication", retry: time.Minute},
		{name: "quota failure denies access", reserveErr: infrastructure},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := &loginFixture{loginErr: tc.loginErr, reserveErr: tc.reserveErr, retry: tc.retry}
			login := NewLogin(f, slog.New(slog.NewTextHandler(io.Discard, nil)), 5)
			ctx, cancel := context.WithCancel(t.Context())
			cancel()
			result, err := login.Run(ctx, " Fixture@Example.Test ", "placeholder", "", "", "", nil)
			want := tc.loginErr
			if tc.reserveErr != nil {
				want = tc.reserveErr
			}
			if !errors.Is(err, want) {
				t.Fatalf("error = %v, want %v", err, want)
			}
			if f.attempts != tc.attempts || f.releases != tc.releases || result.RetryAfter != tc.retry ||
				f.releaseCtxErr != nil || f.allowance != 5 || f.subject != "fixture@example.test" || !errors.Is(f.completedWith, tc.loginErr) {
				t.Fatalf("unexpected quota behavior: attempts=%d releases=%d retry=%s", f.attempts, f.releases, result.RetryAfter)
			}
		})
	}
}
