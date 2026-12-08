package store

import (
	"context"
	"sync/atomic"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

type OperationalStats struct {
	PingOK                                               bool
	Commits, Rollbacks, Deadlocks, BlocksRead, BlocksHit int64
	PDFQueued, PDFActive, PDFFailed                      int64
	PDFOldestReadySeconds                                float64
}

func (s *Store) PoolStats() *pgxpool.Stat {
	return s.db.Stat()
}

func (s *Store) OperationalStats(ctx context.Context) (OperationalStats, error) {
	var result OperationalStats
	err := s.db.QueryRow(ctx, `select xact_commit, xact_rollback, deadlocks, blks_read, blks_hit
		from pg_stat_database where datname=current_database()`,
	).Scan(&result.Commits, &result.Rollbacks, &result.Deadlocks, &result.BlocksRead, &result.BlocksHit)
	if err != nil {
		return result, err
	}
	result.PingOK = true
	err = s.db.QueryRow(ctx, `select
		count(*) filter(where status='queued'), count(*) filter(where status='extracting'),
		count(*) filter(where status='failed'),
		coalesce(extract(epoch from (now()-min(created_at) filter(
			where status='queued' and (lease_until is null or lease_until<=now())))),0)
		from pdf_imports where status in ('queued','extracting','failed')`,
	).Scan(&result.PDFQueued, &result.PDFActive, &result.PDFFailed, &result.PDFOldestReadySeconds)
	return result, err
}

type backgroundJob int

const (
	pdfExtraction backgroundJob = iota
	lessonReminders
	authCleanup
)

var backgroundJobNames = [...]string{"pdf_extraction", "lesson_reminders", "auth_cleanup"}

type jobCounters struct {
	ok, failed, durationNS atomic.Uint64
}

type BackgroundJobStats struct {
	Name              string
	Succeeded, Failed uint64
	DurationSeconds   float64
}

func (s *Store) recordBackgroundJob(job backgroundJob, started time.Time, err error) {
	counters := &s.background[job]
	elapsed := time.Since(started)
	if elapsed > 0 {
		counters.durationNS.Add(uint64(elapsed))
	}
	if err != nil {
		counters.failed.Add(1)
	} else {
		counters.ok.Add(1)
	}
}

func (s *Store) BackgroundStats() []BackgroundJobStats {
	result := make([]BackgroundJobStats, 0, len(backgroundJobNames))
	for i, name := range backgroundJobNames {
		counters := &s.background[i]
		result = append(result, BackgroundJobStats{name, counters.ok.Load(), counters.failed.Load(), float64(counters.durationNS.Load()) / float64(time.Second)})
	}
	return result
}
