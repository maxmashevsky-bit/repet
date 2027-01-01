package store

import (
	"context"
	"sync/atomic"
	"time"
)

type learningTelegramCounters struct {
	sent, skipped, failed, retries, rateLimited, delayNanoseconds atomic.Uint64
}

type LearningTelegramStats struct {
	PendingEvents, Queued, Leased             int64
	Sent, Skipped, Failed, Retries, RateLimit uint64
	DeliveryDelaySeconds                      float64
	OldestReadySeconds, FailedLast30Minutes   int64
}

func (s *Store) observeLearningTelegramDelivery(state, outcome string, delay time.Duration) {
	counters := &s.learningTelegram
	switch state {
	case "sent":
		counters.delayNanoseconds.Add(uint64(max(0, delay)))
		counters.sent.Add(1)
	case "skipped":
		counters.skipped.Add(1)
	case "failed":
		counters.failed.Add(1)
	case "queued":
		counters.retries.Add(1)
	}
	if outcome == "rate_limited" {
		counters.rateLimited.Add(1)
	}
}

func (s *Store) LearningTelegramStats(ctx context.Context) (LearningTelegramStats, error) {
	counters := &s.learningTelegram
	stats := LearningTelegramStats{
		Sent: counters.sent.Load(), Skipped: counters.skipped.Load(), Failed: counters.failed.Load(),
		Retries: counters.retries.Load(), RateLimit: counters.rateLimited.Load(),
		DeliveryDelaySeconds: float64(counters.delayNanoseconds.Load()) / float64(time.Second),
	}
	err := s.db.QueryRow(ctx, `
		select (select count(*) from learning_telegram_events where expanded_at is null),
		       count(*) filter (where state='queued'),count(*) filter (where state='leased'),
		       coalesce(extract(epoch from statement_timestamp()-min(available_at) filter(where available_at<=statement_timestamp())),0)::bigint,
		       (select count(*) from learning_telegram_deliveries where state='failed' and finished_at>=statement_timestamp()-interval '30 minutes')
		from learning_telegram_deliveries where state in ('queued','leased')`).Scan(&stats.PendingEvents, &stats.Queued, &stats.Leased,
		&stats.OldestReadySeconds, &stats.FailedLast30Minutes)
	return stats, err
}
