package store

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"tutor-platform/services/core/internal/domain"
	"tutor-platform/services/core/internal/platform"
)

func TestInvitationAuditAtomicPostgres(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 45*time.Second)
	defer cancel()
	st := postgresTestStore(t, ctx)
	tutor, _, err := st.RegisterUser(ctx, "owner@example.test", "Owner", "FixturePassword123!", domain.RoleTutor, "fixture", "127.0.0.1")
	if err != nil {
		t.Fatal(err)
	}
	cfg := st.db.Config()
	cfg.MaxConns = 1
	cfg.MinConns = 0
	single, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer single.Close()
	one := New(single)
	create := func(s *Store, id, token string) (domain.Invitation, string, error) {
		return s.CreateReplayableInvitation(ctx, tutor, "student@example.test", "Student", id, token)
	}
	ids := func() (string, string) {
		t.Helper()
		id, err := platform.NewUUID()
		if err != nil {
			t.Fatal(err)
		}
		token, err := platform.RandomToken(32)
		if err != nil {
			t.Fatal(err)
		}
		return id, token
	}
	checkCounts := func(id string, want int) {
		t.Helper()
		var rows, events int
		if err := st.db.QueryRow(ctx, `select (select count(*) from invitations where id=$1),
   (select count(*) from audit_events where action='invitation.created' and resource_id=$1)`, id).Scan(&rows, &events); err != nil {
			t.Fatal(err)
		}
		if rows != want || events != want {
			t.Fatalf("invitations=%d events=%d, want %d each", rows, events, want)
		}
	}

	// Only this test connection sees the temporary table. Its constraint simulates
	// an unavailable audit write without touching permissions or shared tables.
	id, token := ids()
	if _, err = single.Exec(ctx, `create temporary table audit_events (
  like audit_events including defaults, constraint fail_test_audit check (action <> 'invitation.created'))`); err != nil {
		t.Fatal(err)
	}
	inv, returned, err := create(one, id, token)
	var pgErr *pgconn.PgError
	if !errors.As(err, &pgErr) || pgErr.Code != "23514" || pgErr.ConstraintName != "fail_test_audit" || inv.ID != "" || returned != "" {
		t.Fatal("failed audit write must fail the invitation and return no token")
	}
	checkCounts(id, 0)
	if _, err = single.Exec(ctx, "drop table pg_temp.audit_events"); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 2; i++ {
		v, key, e := create(one, id, token)
		if e != nil || v.ID != id || key != token {
			t.Fatal("retry after rollback failed")
		}
	}
	checkCounts(id, 1)

	// Two concurrent submissions of a fresh operation must agree on both times.
	raceID, raceToken := ids()
	type result struct {
		inv domain.Invitation
		key string
		err error
	}
	start := make(chan struct{})
	done := make(chan result, 2)
	for i := 0; i < 2; i++ {
		go func() {
			<-start
			v, key, e := create(st, raceID, raceToken)
			done <- result{v, key, e}
		}()
	}
	close(start)
	a, b := <-done, <-done
	if a.err != nil || b.err != nil || a.inv.ID != raceID || b.inv.ID != raceID || a.key != raceToken || b.key != raceToken ||
		a.inv.CreatedAt.IsZero() || a.inv.ExpiresAt.IsZero() ||
		!a.inv.CreatedAt.Equal(b.inv.CreatedAt) || !a.inv.ExpiresAt.Equal(b.inv.ExpiresAt) {
		t.Fatal("concurrent invitation responses differ")
	}
	checkCounts(raceID, 1)
}
