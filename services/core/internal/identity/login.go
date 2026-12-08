package identity

import (
	"context"
	"log/slog"
	"strings"
	"time"

	"tutor-platform/services/core/internal/domain"
)

type LoginRepository interface {
	LoginWithMFA(ctx context.Context, email, password, userAgent, ip, code string, key []byte) (domain.User, string, error)
	ReserveLoginAttempt(ctx context.Context, subject string, freeFailures int) (func(context.Context, error) error, time.Duration, error)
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

func (l Login) Run(ctx context.Context, email, password, userAgent, ip, code string, key []byte) (LoginResult, error) {
	var complete func(context.Context, error) error
	if l.limit > 0 {
		subject := strings.ToLower(strings.TrimSpace(email))
		var retry time.Duration
		var err error
		complete, retry, err = l.repository.ReserveLoginAttempt(ctx, subject, l.limit)
		if err != nil || retry > 0 {
			return LoginResult{RetryAfter: retry}, err
		}
	}
	user, session, err := l.repository.LoginWithMFA(ctx, email, password, userAgent, ip, code, key)
	if complete != nil {
		releaseCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 2*time.Second)
		defer cancel()
		if err := complete(releaseCtx, err); err != nil {
			l.log.Warn("could not finish login attempt reservation")
		}
	}
	return LoginResult{User: user, Session: session}, err
}
