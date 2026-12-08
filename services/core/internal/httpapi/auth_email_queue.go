package httpapi

import (
	"context"
	"log/slog"
	"sync"
	"time"

	"tutor-platform/services/core/internal/config"
	"tutor-platform/services/core/internal/store"
)

func RunAuthEmailQueue(ctx context.Context, cfg config.Config, st *store.Store, log *slog.Logger) {
	var workers sync.WaitGroup
	for _, kind := range []store.AuthEmailKind{store.PasswordResetMail, store.VerificationMail} {
		workers.Go(func() { runAuthEmailWorker(ctx, cfg, st, log, kind) })
	}
	workers.Wait()
}

func runAuthEmailWorker(ctx context.Context, cfg config.Config, st *store.Store, log *slog.Logger, kind store.AuthEmailKind) {
	ticker := time.NewTicker(500 * time.Millisecond)
	defer ticker.Stop()
	for ctx.Err() == nil {
		jobCtx, cancel := context.WithTimeout(ctx, 20*time.Second)
		claimed, err := processAuthEmail(jobCtx, cfg, st, kind)
		cancel()
		if err != nil && ctx.Err() == nil {
			log.Warn("authentication email job failed", "kind", kind)
		}
		if claimed && err == nil {
			continue
		}
		select {
		case <-ctx.Done():
		case <-ticker.C:
		}
	}
}

func processAuthEmail(ctx context.Context, cfg config.Config, st *store.Store, kind store.AuthEmailKind) (bool, error) {
	key := cfg.AuthMailKey
	if len(key) == 0 {
		// Existing production setups already supply a private SMTP credential.
		key = []byte(cfg.SMTPPassword)
	}
	return st.ProcessAuthEmail(ctx, kind, key, func(ctx context.Context, recipient, token string) error {
		if kind == store.VerificationMail {
			return sendVerificationEmail(ctx, cfg, recipient, token)
		}
		return sendResetEmail(ctx, cfg, recipient, token)
	})
}
