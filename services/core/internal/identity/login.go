package identity

import (
	"context"
	"errors"
	"log/slog"
	"strings"
	"time"

	"tutor-platform/services/core/internal/apperr"
	"tutor-platform/services/core/internal/domain"
)

type LoginRepository interface {
	LoginUser(ctx context.Context, email, password, userAgent, ip string) (domain.User, string, error)
	ReserveLoginFailure(ctx context.Context, subject string, maximum int) (func(context.Context) error, time.Duration, error)
}

type Login struct {
	repository LoginRepository
	log        *slog.Logger
	limit      int
}

func NewLogin(repository LoginRepository, log *slog.Logger, failureLimit int) Login {
	return Login{repository: repository, log: log, limit: failureLimit}
}

type LoginResult struct {
	User       domain.User
	Session    string
	RetryAfter time.Duration
}

func (l Login) Run(ctx context.Context, email, password, userAgent, ip string) (LoginResult, error) {
	var release func(context.Context) error
	if l.limit > 0 {
		subject := ip
		if subject == "" {
			subject = "unknown"
		}
		subject += "\x00" + strings.ToLower(strings.TrimSpace(email))
		var retry time.Duration
		var err error
		release, retry, err = l.repository.ReserveLoginFailure(ctx, subject, l.limit)
		if err != nil || retry > 0 {
			return LoginResult{RetryAfter: retry}, err
		}
	}
	user, session, err := l.repository.LoginUser(ctx, email, password, userAgent, ip)
	if release != nil && !errors.Is(err, apperr.ErrUnauthorized) {
		releaseCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 2*time.Second)
		defer cancel()
		if err := release(releaseCtx); err != nil {
			l.log.Warn("could not release login quota reservation")
		}
	}
	return LoginResult{User: user, Session: session}, err
}
