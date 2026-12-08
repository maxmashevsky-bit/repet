package store

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"tutor-platform/services/core/internal/apperr"
	"tutor-platform/services/core/internal/domain"
	"tutor-platform/services/core/internal/platform"
)

func authTestStore(t *testing.T) (*Store, *pgxpool.Pool) {
	t.Helper()
	dsn := os.Getenv("TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("TEST_DATABASE_URL is not set")
	}
	config, err := pgxpool.ParseConfig(dsn)
	if err != nil {
		t.Fatal(err)
	}
	config.MaxConns = 8
	pool, err := pgxpool.NewWithConfig(t.Context(), config)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	if err = Migrate(t.Context(), pool, filepath.Join("..", "..", "migrations")); err != nil {
		t.Fatal(err)
	}
	return New(pool), pool
}

func authTestUser(t *testing.T, st *Store) (domain.User, string) {
	t.Helper()
	id, err := platform.NewUUID()
	if err != nil {
		t.Fatal(err)
	}
	user, session, err := st.RegisterUser(t.Context(), id+"@example.test", "Security fixture", "OldPassword123!", domain.RoleStudent, "test", "127.0.0.1")
	if err != nil {
		t.Fatal(err)
	}
	return user, session
}

func waitAuthBlocked(t *testing.T, pool *pgxpool.Pool, blocker int32) int32 {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	for {
		var pid int32
		err := pool.QueryRow(ctx, `select pid from pg_stat_activity where datname=current_database() and $1=any(pg_blocking_pids(pid)) limit 1`, blocker).Scan(&pid)
		if err == nil {
			return pid
		}
		if !errors.Is(err, pgx.ErrNoRows) {
			t.Fatal(err)
		}
		select {
		case <-ctx.Done():
			t.Fatal("authentication operation did not reach its lock barrier")
		case <-time.After(10 * time.Millisecond):
		}
	}
}

func TestPasswordResetConcurrencyPostgres(t *testing.T) {
	st, pool := authTestStore(t)
	t.Run("login wins lock then reset revokes its new session", func(t *testing.T) {
		user, _ := authTestUser(t, st)
		token, _, err := st.IssuePasswordReset(t.Context(), user.Email)
		if err != nil {
			t.Fatal(err)
		}
		ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
		defer cancel()
		blocker, err := pool.Acquire(ctx)
		if err != nil {
			t.Fatal(err)
		}
		defer blocker.Release()
		var blockerPID int32
		if err = blocker.QueryRow(ctx, `select pg_backend_pid()`).Scan(&blockerPID); err != nil {
			t.Fatal(err)
		}
		const lockKey = 823741026
		if _, err = blocker.Exec(ctx, `select pg_advisory_lock($1)`, lockKey); err != nil {
			t.Fatal(err)
		}
		defer blocker.Exec(context.Background(), `select pg_advisory_unlock($1)`, lockKey)
		name := "auth_test_" + strings.ReplaceAll(user.ID, "-", "")
		identifier := pgx.Identifier{name}.Sanitize()
		// Pause the real INSERT after login has acquired the user's reset lock.
		definition := fmt.Sprintf(`create function %s() returns trigger language plpgsql as $$ begin if new.user_id='%s'::uuid then perform pg_advisory_xact_lock(%d); end if; return new; end $$; create trigger %s before insert on sessions for each row execute function %s()`, identifier, user.ID, lockKey, identifier, identifier)
		if _, err = pool.Exec(ctx, definition); err != nil {
			t.Fatal(err)
		}
		defer func() {
			cancel()
			cleanup, stop := context.WithTimeout(context.Background(), 5*time.Second)
			defer stop()
			blocker.Exec(cleanup, `select pg_advisory_unlock($1)`, lockKey)
			pool.Exec(cleanup, `drop trigger `+identifier+` on sessions; drop function `+identifier+`()`)
		}()
		type loginResult struct {
			session string
			err     error
		}
		login := make(chan loginResult, 1)
		go func() {
			_, session, err := st.LoginUser(ctx, user.Email, "OldPassword123!", "test", "127.0.0.1")
			login <- loginResult{session, err}
		}()
		loginPID := waitAuthBlocked(t, pool, blockerPID)
		reset := make(chan error, 1)
		go func() { reset <- st.ResetPassword(ctx, token, "NewPassword123!") }()
		waitAuthBlocked(t, pool, loginPID)
		if _, err = blocker.Exec(ctx, `select pg_advisory_unlock($1)`, lockKey); err != nil {
			t.Fatal(err)
		}
		result := <-login
		if result.err != nil {
			t.Fatal(result.err)
		}
		if err = <-reset; err != nil {
			t.Fatal(err)
		}
		if _, err = st.UserBySessionToken(ctx, result.session); !errors.Is(err, apperr.ErrUnauthorized) {
			t.Fatal("old-credential session survived reset", err)
		}
	})
	t.Run("reset wins lock and stale verified login is rejected", func(t *testing.T) {
		user, session := authTestUser(t, st)
		token, _, err := st.IssuePasswordReset(t.Context(), user.Email)
		if err != nil {
			t.Fatal(err)
		}
		ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
		defer cancel()
		blocker, err := pool.Acquire(ctx)
		if err != nil {
			t.Fatal(err)
		}
		defer blocker.Release()
		tx, err := blocker.Begin(ctx)
		if err != nil {
			t.Fatal(err)
		}
		defer tx.Rollback(context.Background())
		var blockerPID int32
		if err = tx.QueryRow(ctx, `select pg_backend_pid() from sessions where token_hash=$1 for update`, platform.TokenHash(session)).Scan(&blockerPID); err != nil {
			t.Fatal(err)
		}
		reset := make(chan error, 1)
		go func() { reset <- st.ResetPassword(ctx, token, "NewPassword123!") }()
		resetPID := waitAuthBlocked(t, pool, blockerPID)
		login := make(chan error, 1)
		go func() {
			_, _, err := st.LoginUser(ctx, user.Email, "OldPassword123!", "test", "127.0.0.1")
			login <- err
		}()
		waitAuthBlocked(t, pool, resetPID)
		if err = tx.Commit(ctx); err != nil {
			t.Fatal(err)
		}
		if err = <-reset; err != nil {
			t.Fatal(err)
		}
		if err = <-login; !errors.Is(err, apperr.ErrUnauthorized) {
			t.Fatal("stale login accepted", err)
		}
		verify, stop := context.WithTimeout(t.Context(), 20*time.Second)
		defer stop()
		if _, err = st.UserBySessionToken(verify, session); !errors.Is(err, apperr.ErrUnauthorized) {
			t.Fatal("previous session survived", err)
		}
		if _, _, err = st.LoginUser(verify, user.Email, "NewPassword123!", "test", "127.0.0.1"); err != nil {
			t.Fatal(err)
		}
	})
}

func TestPasswordResetCooldownPostgres(t *testing.T) {
	st, pool := authTestStore(t)
	user, _ := authTestUser(t, st)
	first, _, err := st.IssuePasswordReset(t.Context(), user.Email)
	if err != nil || first == "" {
		t.Fatal("initial reset", err)
	}
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			token, _, err := st.IssuePasswordReset(t.Context(), user.Email)
			if err != nil || token != "" {
				t.Error("cooldown request rotated token", err)
			}
		}()
	}
	wg.Wait()
	if _, err = pool.Exec(t.Context(), `update password_reset_tokens set created_at=clock_timestamp()-interval '61 seconds' where user_id=$1`, user.ID); err != nil {
		t.Fatal(err)
	}
	second, _, err := st.IssuePasswordReset(t.Context(), user.Email)
	if err != nil || second == "" || second == first {
		t.Fatal("later reset", err)
	}
	// A later request whose mail fails must not invalidate the code already delivered.
	if err = st.ResetPassword(t.Context(), first, "NewPassword123!"); err != nil {
		t.Fatal("earlier code was invalidated", err)
	}
	if err = st.ResetPassword(t.Context(), second, "AnotherPassword123!"); !errors.Is(err, apperr.ErrInvalidState) {
		t.Fatal("other active code survived reset", err)
	}
	if err = st.ResetPassword(t.Context(), strings.Repeat("x", 43), "NewPassword123!"); !errors.Is(err, apperr.ErrInvalidState) {
		t.Fatal("unknown code", err)
	}
}

func TestConcurrentPasswordResetsPostgres(t *testing.T) {
	st, pool := authTestStore(t)
	user, _ := authTestUser(t, st)
	first, _, err := st.IssuePasswordReset(t.Context(), user.Email)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = pool.Exec(t.Context(), `update password_reset_tokens set created_at=clock_timestamp()-interval '61 seconds' where user_id=$1`, user.ID); err != nil {
		t.Fatal(err)
	}
	second, _, err := st.IssuePasswordReset(t.Context(), user.Email)
	if err != nil {
		t.Fatal(err)
	}
	results := make(chan error, 2)
	for _, token := range []string{first, second} {
		go func(token string) { results <- st.ResetPassword(t.Context(), token, "NewPassword123!") }(token)
	}
	a, b := <-results, <-results
	if !(a == nil && errors.Is(b, apperr.ErrInvalidState) || b == nil && errors.Is(a, apperr.ErrInvalidState)) {
		t.Fatalf("two resets must have one winner: %v, %v", a, b)
	}
}

func TestAuthLimitsPostgres(t *testing.T) {
	st, pool := authTestStore(t)
	id, err := platform.NewUUID()
	if err != nil {
		t.Fatal(err)
	}
	scope := "test:" + id
	if _, err = pool.Exec(t.Context(), `insert into auth_rate_limits(scope,subject_hash,attempts,reset_at) select $1,md5(n::text)||md5(n::text),1,clock_timestamp()-interval '1 second' from generate_series(1,1000)n`, "expired:"+id); err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	var accepted atomic.Int32
	for i := 0; i < 20; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			retry, err := New(pool).ConsumeAuthLimit(t.Context(), scope, "account@example.test", 5, time.Minute)
			if err != nil {
				t.Error(err)
			} else if retry == 0 {
				accepted.Add(1)
			} else if retry < time.Second {
				t.Error("missing retry duration")
			}
		}()
	}
	wg.Wait()
	if accepted.Load() != 5 {
		t.Fatal("concurrent limit was exceeded", accepted.Load())
	}
	var expired int
	countExpired := `select count(*) from auth_rate_limits where scope=$1`
	if err = pool.QueryRow(t.Context(), countExpired, "expired:"+id).Scan(&expired); err != nil || expired != 1000 {
		t.Fatalf("consuming quotas must leave unrelated expired rows for the cleanup job: %d, %v", expired, err)
	}
	if err = st.cleanExpiredAuthData(t.Context()); err != nil {
		t.Fatal(err)
	}
	if err = pool.QueryRow(t.Context(), countExpired, "expired:"+id).Scan(&expired); err != nil || expired != 0 {
		t.Fatalf("cleanup did not drain multiple batches: %d, %v", expired, err)
	}
	if retry, err := New(pool).ConsumeAuthLimit(t.Context(), scope, "account@example.test", 5, time.Minute); err != nil || retry <= 0 {
		t.Fatal("limit did not survive Store recreation", retry, err)
	}
	if _, err = pool.Exec(t.Context(), `update auth_rate_limits set reset_at=clock_timestamp()-interval '1 second' where scope=$1`, scope); err != nil {
		t.Fatal(err)
	}
	if retry, err := st.ConsumeAuthLimit(t.Context(), scope, "account@example.test", 5, time.Minute); err != nil || retry != 0 {
		t.Fatal("expired window did not reset", retry, err)
	}
	var key string
	if err = pool.QueryRow(t.Context(), `select subject_hash from auth_rate_limits where scope=$1`, scope).Scan(&key); err != nil {
		t.Fatal(err)
	}
	if key != platform.TokenHash("account@example.test") {
		t.Fatal("limiter stored an unhashed subject")
	}
}

func TestAuthLimitBatchPostgres(t *testing.T) {
	st, pool := authTestStore(t)
	id, err := platform.NewUUID()
	if err != nil {
		t.Fatal(err)
	}
	limits := []AuthLimit{{"batch:" + id + ":a", "server", 7, time.Minute}, {"batch:" + id + ":b", "server", 5, time.Minute}}
	var accepted atomic.Int32
	var wg sync.WaitGroup
	for i := 0; i < 20; i++ {
		wg.Add(1)
		go func(reverse bool) {
			defer wg.Done()
			batch := append([]AuthLimit(nil), limits...)
			if reverse {
				batch[0], batch[1] = batch[1], batch[0]
			}
			retry, err := st.ConsumeAuthLimits(t.Context(), batch)
			if err != nil {
				t.Error(err)
			} else if retry == 0 {
				accepted.Add(1)
			}
		}(i%2 == 0)
	}
	wg.Wait()
	if accepted.Load() != 5 {
		t.Fatal("shared batch did not enforce the tightest quota", accepted.Load())
	}
	for _, limit := range limits {
		var n int
		if err := pool.QueryRow(t.Context(), `select attempts from auth_rate_limits where scope=$1 and subject_hash=$2`, limit.Scope, platform.TokenHash(limit.Subject)).Scan(&n); err != nil || n != 5 {
			t.Fatal("denied batch partially consumed quota", n, err)
		}
	}
	newBucket := AuthLimit{"batch:" + id + ":0", "server", 20, time.Minute}
	if retry, err := st.ConsumeAuthLimits(t.Context(), []AuthLimit{newBucket, limits[1]}); err != nil || retry <= 0 {
		t.Fatal("full batch accepted", retry, err)
	}
	var count int
	if err := pool.QueryRow(t.Context(), `select count(*) from auth_rate_limits where scope=$1`, newBucket.Scope).Scan(&count); err != nil || count != 0 {
		t.Fatal("rejected batch left a new counter", count, err)
	}
}

func TestAuthLimitCleanupPostgres(t *testing.T) {
	_, pool := authTestStore(t)
	id, err := platform.NewUUID()
	if err != nil {
		t.Fatal(err)
	}
	scope := "gc:" + id
	if _, err := pool.Exec(t.Context(), `insert into auth_rate_limits(scope,subject_hash,attempts,reset_at) select $1,md5(n::text)||md5(n::text),1,statement_timestamp()+interval '1 hour' from generate_series(1,5000)n`, scope); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(t.Context(), `analyze auth_rate_limits`); err != nil {
		t.Fatal(err)
	}
	checkPlan := func(ctx context.Context) {
		t.Helper()
		var data []byte
		if err := pool.QueryRow(ctx, "explain (analyze, format json) "+cleanupAuthLimitsSQL).Scan(&data); err != nil {
			t.Fatal(err)
		}
		var plans []struct {
			Plan map[string]any
		}
		if err := json.Unmarshal(data, &plans); err != nil {
			t.Fatal(err)
		}
		var walk func(map[string]any)
		walk = func(plan map[string]any) {
			if plan["Relation Name"] == "auth_rate_limits" {
				if plan["Node Type"] == "Seq Scan" {
					t.Error("cleanup scanned the entire rate table")
				}
				rows, _ := plan["Actual Rows"].(float64)
				filtered, _ := plan["Rows Removed by Filter"].(float64)
				if rows+filtered > 100 {
					t.Error("cleanup scanned more than its candidate bound", rows, filtered)
				}
			}
			children, _ := plan["Plans"].([]any)
			for _, child := range children {
				walk(child.(map[string]any))
			}
		}
		walk(plans[0].Plan)
	}
	t.Run("no expired rows uses the expiry index", func(t *testing.T) { checkPlan(t.Context()) })
	t.Run("stale statistics cannot expand locking or deletion scans", func(t *testing.T) {
		if _, err := pool.Exec(t.Context(), `insert into auth_rate_limits(scope,subject_hash,attempts,reset_at) select $1,md5(n::text)||md5(n::text),1,statement_timestamp()-interval '1 second' from generate_series(1,300)n`, scope+":stale"); err != nil {
			t.Fatal(err)
		}
		checkPlan(t.Context())
		if _, err := pool.Exec(t.Context(), `delete from auth_rate_limits where scope=$1`, scope+":stale"); err != nil {
			t.Fatal(err)
		}
	})
	t.Run("locked expired rows cannot extend candidate scanning", func(t *testing.T) {
		if _, err := pool.Exec(t.Context(), `update auth_rate_limits set reset_at=statement_timestamp()-interval '1 second' where scope=$1`, scope); err != nil {
			t.Fatal(err)
		}
		if _, err := pool.Exec(t.Context(), `analyze auth_rate_limits`); err != nil {
			t.Fatal(err)
		}
		tx, err := pool.Begin(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		defer tx.Rollback(context.Background())
		if _, err := tx.Exec(t.Context(), `select 1 from auth_rate_limits where scope=$1 for update`, scope); err != nil {
			t.Fatal(err)
		}
		ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
		defer cancel()
		checkPlan(ctx)
	})
}
