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

type authLimitReservation struct {
	scope, subjectHash string
	resetAt            time.Time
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
	if len(limits) == 1 {
		_, retry, err := consumeAuthLimit(ctx, s.db, limits[0])
		return retry, err
	}
	tx, err := s.db.Begin(ctx)
	if err != nil {
		return 0, err
	}
	defer tx.Rollback(context.Background())
	for _, limit := range limits {
		_, retry, err := consumeAuthLimit(ctx, tx, limit)
		if err != nil || retry > 0 {
			return retry, err
		}
	}
	return 0, tx.Commit(ctx)
}

// ReserveLoginFailure claims capacity before bcrypt. A successful login returns
// its own reservation to the same window without erasing concurrent failures.
func (s *Store) ReserveLoginFailure(ctx context.Context, subject string, maximum int) (func(context.Context) error, time.Duration, error) {
	limit := AuthLimit{Scope: "login:pair", Subject: subject, Maximum: maximum, Window: 5 * time.Minute}
	reservation, retry, err := consumeAuthLimit(ctx, s.db, limit)
	if err != nil || retry > 0 {
		return nil, retry, err
	}
	return func(ctx context.Context) error { return s.releaseLoginFailure(ctx, reservation) }, 0, nil
}

func (s *Store) releaseLoginFailure(ctx context.Context, reservation authLimitReservation) error {
	_, err := s.db.Exec(ctx, `merge into auth_rate_limits as a
		using (select $1::text as scope, $2::text as subject_hash, $3::timestamptz as reset_at) as r
		on a.scope=r.scope and a.subject_hash=r.subject_hash and a.reset_at=r.reset_at
		when matched and a.attempts=1 then delete
		when matched then update set attempts=a.attempts-1`, reservation.scope, reservation.subjectHash, reservation.resetAt)
	return err
}

func consumeAuthLimit(ctx context.Context, db catalogQuerier, limit AuthLimit) (authLimitReservation, time.Duration, error) {
	key := platform.TokenHash(limit.Subject)
	reservation := authLimitReservation{scope: limit.Scope, subjectHash: key}
	err := db.QueryRow(ctx, `insert into auth_rate_limits(scope,subject_hash,attempts,reset_at)
 values($1,$2,1,statement_timestamp()+$4::bigint*interval '1 millisecond')
 on conflict(scope,subject_hash) do update set
 attempts=case when auth_rate_limits.reset_at<=statement_timestamp() then 1 else auth_rate_limits.attempts+1 end,
 reset_at=case when auth_rate_limits.reset_at<=statement_timestamp() then statement_timestamp()+$4::bigint*interval '1 millisecond' else auth_rate_limits.reset_at end
 where auth_rate_limits.reset_at<=statement_timestamp() or auth_rate_limits.attempts<$3
 returning reset_at`, limit.Scope, key, limit.Maximum, limit.Window.Milliseconds()).Scan(&reservation.resetAt)
	if err == nil {
		return reservation, 0, nil
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		return authLimitReservation{}, 0, err
	}
	var seconds int64
	err = db.QueryRow(ctx, `select greatest(1,ceil(extract(epoch from reset_at-clock_timestamp())))::bigint from auth_rate_limits where scope=$1 and subject_hash=$2`, limit.Scope, key).Scan(&seconds)
	if errors.Is(err, pgx.ErrNoRows) {
		return authLimitReservation{}, time.Second, nil
	}
	return authLimitReservation{}, time.Duration(seconds) * time.Second, err
}
