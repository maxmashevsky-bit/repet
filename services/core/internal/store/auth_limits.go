package store

import (
	"context"
	"errors"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"tutor-platform/services/core/internal/apperr"
	"tutor-platform/services/core/internal/platform"
)

type AuthLimit struct {
	Scope, Subject string
	Maximum        int
	Window         time.Duration
}

const cleanupAuthLimitsSQL = `with candidates as materialized (
 select ctid from auth_rate_limits where reset_at<=statement_timestamp() order by reset_at limit 100
), locked as materialized (
 select ctid,reset_at from auth_rate_limits where ctid=any(array(select ctid from candidates)) for update skip locked
), expired as materialized (
 select ctid from locked where reset_at<=statement_timestamp()
)
delete from auth_rate_limits where ctid=any(array(select ctid from expired))`

func (s *Store) ConsumeAuthLimit(ctx context.Context, scope, subject string, maximum int, window time.Duration) (time.Duration, error) {
	return s.ConsumeAuthLimits(ctx, []AuthLimit{{scope, subject, maximum, window}})
}

// Shared budgets are committed together, so a full bucket cannot consume another quota.
func (s *Store) ConsumeAuthLimits(ctx context.Context, limits []AuthLimit) (time.Duration, error) {
	if len(limits) == 0 || len(limits) > 8 {
		return 0, apperr.ErrBadRequest
	}
	limits = slices.Clone(limits)
	for _, limit := range limits {
		if limit.Scope == "" || len(limit.Scope) > 100 || limit.Subject == "" || len(limit.Subject) > 1024 || limit.Maximum < 1 || limit.Window < time.Millisecond || limit.Window > 24*time.Hour {
			return 0, apperr.ErrBadRequest
		}
	}
	// Consistent lock ordering also covers future callers using the same shared buckets.
	slices.SortFunc(limits, func(a, b AuthLimit) int {
		if n := strings.Compare(a.Scope, b.Scope); n != 0 {
			return n
		}
		return strings.Compare(a.Subject, b.Subject)
	})
	for i := 1; i < len(limits); i++ {
		if limits[i].Scope == limits[i-1].Scope && limits[i].Subject == limits[i-1].Subject {
			return 0, apperr.ErrBadRequest
		}
	}
	if _, err := s.db.Exec(ctx, cleanupAuthLimitsSQL); err != nil {
		return 0, err
	}
	tx, err := s.db.Begin(ctx)
	if err != nil {
		return 0, err
	}
	defer tx.Rollback(context.Background())
	for _, limit := range limits {
		retry, err := consumeAuthLimit(ctx, tx, limit)
		if err != nil || retry > 0 {
			return retry, err
		}
	}
	return 0, tx.Commit(ctx)
}

func consumeAuthLimit(ctx context.Context, tx pgx.Tx, limit AuthLimit) (time.Duration, error) {
	key := platform.TokenHash(limit.Subject)
	var attempts int
	err := tx.QueryRow(ctx, `insert into auth_rate_limits(scope,subject_hash,attempts,reset_at)
 values($1,$2,1,statement_timestamp()+$4::bigint*interval '1 millisecond')
 on conflict(scope,subject_hash) do update set
 attempts=case when auth_rate_limits.reset_at<=statement_timestamp() then 1 else auth_rate_limits.attempts+1 end,
 reset_at=case when auth_rate_limits.reset_at<=statement_timestamp() then statement_timestamp()+$4::bigint*interval '1 millisecond' else auth_rate_limits.reset_at end
 where auth_rate_limits.reset_at<=statement_timestamp() or auth_rate_limits.attempts<$3
 returning attempts`, limit.Scope, key, limit.Maximum, limit.Window.Milliseconds()).Scan(&attempts)
	if err == nil {
		return 0, nil
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		return 0, err
	}
	var seconds int64
	err = tx.QueryRow(ctx, `select greatest(1,ceil(extract(epoch from reset_at-clock_timestamp())))::bigint from auth_rate_limits where scope=$1 and subject_hash=$2`, limit.Scope, key).Scan(&seconds)
	if errors.Is(err, pgx.ErrNoRows) {
		return time.Second, nil
	}
	return time.Duration(seconds) * time.Second, err
}
