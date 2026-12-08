package store

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

func BenchmarkConsumeSingleAuthLimit(b *testing.B) {
	dsn := os.Getenv("TEST_DATABASE_URL")
	if dsn == "" {
		b.Skip("TEST_DATABASE_URL is not set")
	}
	db, err := pgxpool.New(b.Context(), dsn)
	if err != nil {
		b.Fatal(err)
	}
	defer db.Close()
	if err := Migrate(b.Context(), db, filepath.Join("..", "..", "migrations")); err != nil {
		b.Fatal(err)
	}
	st := New(db)
	const workers = 8
	subject := fmt.Sprintf("benchmark-%d", time.Now().UnixNano())
	b.ReportAllocs()
	b.ResetTimer()
	for i := range b.N {
		if retry, err := st.ConsumeAuthLimit(b.Context(), "benchmark:api", fmt.Sprintf("%s-%d", subject, i%workers), 1<<30, time.Hour); err != nil || retry != 0 {
			b.Fatalf("unexpected quota result: retry=%s err=%v", retry, err)
		}
	}
}
