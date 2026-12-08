package store

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"

	"tutor-platform/services/core/internal/apperr"
	"tutor-platform/services/core/internal/platform"
)

// ReserveLoginAttempt serializes password checks for the same account across API processes.
func (s *Store) ReserveLoginAttempt(ctx context.Context, subject string, freeFailures int) (func(context.Context, error) error, time.Duration, error) {
	key := platform.TokenHash(subject)
	lease, err := platform.NewUUID()
	if err != nil {
		return nil, 0, err
	}
	var failures int
	err = s.db.QueryRow(ctx, `insert into auth_login_attempts(subject_hash,lease_id,available_at,expires_at)
		values ($1,$2,statement_timestamp()+interval '35 seconds',statement_timestamp()+interval '5 minutes')
		on conflict(subject_hash) do update set lease_id=excluded.lease_id,available_at=excluded.available_at,
		failures=case when auth_login_attempts.expires_at<=statement_timestamp() then 0 else auth_login_attempts.failures end,
		expires_at=excluded.expires_at where auth_login_attempts.available_at<=statement_timestamp()
		returning failures`, key, lease).Scan(&failures)
	if errors.Is(err, pgx.ErrNoRows) {
		var seconds int64
		err = s.db.QueryRow(ctx, `select case when lease_id is not null then 1
			else greatest(1,ceil(extract(epoch from available_at-clock_timestamp())))::bigint end
			from auth_login_attempts where subject_hash=$1`, key).Scan(&seconds)
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, time.Second, nil
		}
		return nil, time.Duration(seconds) * time.Second, err
	}
	if err != nil {
		return nil, 0, err
	}
	return func(ctx context.Context, loginErr error) error {
		if loginErr == nil || failures == 0 && !errors.Is(loginErr, apperr.ErrUnauthorized) {
			_, err := s.db.Exec(ctx, `delete from auth_login_attempts where subject_hash=$1 and lease_id=$2`, key, lease)
			return err
		}
		delay := 0
		if errors.Is(loginErr, apperr.ErrUnauthorized) {
			failures++
			if failures >= freeFailures {
				delay = min(60, 1<<min(failures-freeFailures, 6))
			}
		}
		_, err := s.db.Exec(ctx, `update auth_login_attempts set lease_id=null, failures=$3,
			available_at=statement_timestamp()+$4::int*interval '1 second'
			where subject_hash=$1 and lease_id=$2`, key, lease, failures, delay)
		return err
	}, 0, nil
}
