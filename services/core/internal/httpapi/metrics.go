package httpapi

import (
	"context"
	"fmt"
	"io"
	"maps"
	"net/http"
	"runtime"
	"slices"
	"strings"
	"sync"
	"time"
)

func (s *Server) metrics(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "text/plain; version=0.0.4")
	s.telemetry.write(w)
	var memory runtime.MemStats
	runtime.ReadMemStats(&memory)
	fmt.Fprintf(w, "repet_go_heap_bytes %d\nrepet_go_goroutines %d\n", memory.HeapAlloc, runtime.NumGoroutine())
	if s.store == nil {
		return
	}
	pool := s.store.PoolStats()
	fmt.Fprintf(w, "repet_postgres_connections %d\nrepet_postgres_acquired_connections %d\nrepet_postgres_pool_max_connections %d\n", pool.TotalConns(), pool.AcquiredConns(), pool.MaxConns())
	fmt.Fprintf(w, "# TYPE repet_postgres_pool_acquires_total counter\nrepet_postgres_pool_acquires_total %d\n", pool.AcquireCount())
	fmt.Fprintf(w, "# TYPE repet_postgres_pool_wait_seconds_total counter\nrepet_postgres_pool_wait_seconds_total %g\n", pool.EmptyAcquireWaitTime().Seconds())
	fmt.Fprintf(w, "# TYPE repet_postgres_pool_canceled_acquires_total counter\nrepet_postgres_pool_canceled_acquires_total %d\n", pool.CanceledAcquireCount())
	fmt.Fprintln(w, "# TYPE repet_background_job_runs_total counter")
	jobs := s.store.BackgroundStats()
	for _, job := range jobs {
		fmt.Fprintf(w, "repet_background_job_runs_total{job_name=%q,result=\"succeeded\"} %d\n", job.Name, job.Succeeded)
		fmt.Fprintf(w, "repet_background_job_runs_total{job_name=%q,result=\"failed\"} %d\n", job.Name, job.Failed)
	}
	fmt.Fprintln(w, "# TYPE repet_background_job_duration_seconds_total counter")
	for _, job := range jobs {
		fmt.Fprintf(w, "repet_background_job_duration_seconds_total{job_name=%q} %g\n", job.Name, job.DurationSeconds)
	}
	ctx, cancel := context.WithTimeout(r.Context(), time.Second)
	defer cancel()
	stats, err := s.store.OperationalStats(ctx)
	if !stats.PingOK {
		fmt.Fprintln(w, "repet_postgres_up 0")
		return
	}
	// #nosec G705 -- Plain-text Prometheus samples interpolate numbers only.
	fmt.Fprintf(w, "repet_postgres_up 1\n# TYPE repet_postgres_xact_commits_total counter\nrepet_postgres_xact_commits_total %d\n# TYPE repet_postgres_xact_rollbacks_total counter\nrepet_postgres_xact_rollbacks_total %d\n", stats.Commits, stats.Rollbacks)
	// #nosec G705 -- Plain-text Prometheus samples interpolate numbers only.
	fmt.Fprintf(w, "# TYPE repet_postgres_deadlocks_total counter\nrepet_postgres_deadlocks_total %d\n", stats.Deadlocks)
	// #nosec G705 -- Plain-text Prometheus samples interpolate numbers only.
	fmt.Fprintf(w, "# TYPE repet_postgres_block_accesses_total counter\nrepet_postgres_block_accesses_total{result=\"read\"} %d\nrepet_postgres_block_accesses_total{result=\"hit\"} %d\n", stats.BlocksRead, stats.BlocksHit)
	if err != nil {
		fmt.Fprintln(w, "repet_pdf_queue_stats_up 0")
		return
	}
	// #nosec G705 -- Plain-text Prometheus samples interpolate numbers only.
	fmt.Fprintf(w, "repet_pdf_queue_stats_up 1\nrepet_pdf_queue_oldest_ready_seconds %g\n", stats.PDFOldestReadySeconds)
	// #nosec G705 -- Plain-text Prometheus samples interpolate numbers only.
	fmt.Fprintf(w, "repet_pdf_imports{status=\"queued\"} %d\nrepet_pdf_imports{status=\"extracting\"} %d\nrepet_pdf_imports{status=\"failed\"} %d\n", stats.PDFQueued, stats.PDFActive, stats.PDFFailed)
	if s.cfg.LearningTelegram.Enabled() {
		s.learningTelegramMetrics(w, r)
	}
}

func (s *Server) learningTelegramMetrics(w io.Writer, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), time.Second)
	defer cancel()
	stats, err := s.store.LearningTelegramStats(ctx)
	if err != nil {
		fmt.Fprintln(w, "repet_learning_telegram_queue_stats_up 0")
		return
	}
	// #nosec G705 -- Plain-text Prometheus samples interpolate numbers only.
	fmt.Fprintf(w, "repet_learning_telegram_queue_stats_up 1\nrepet_learning_telegram_pending_events %d\nrepet_learning_telegram_jobs{state=\"queued\"} %d\nrepet_learning_telegram_jobs{state=\"leased\"} %d\n", stats.PendingEvents, stats.Queued, stats.Leased)
	// #nosec G705 -- Plain-text Prometheus samples interpolate numbers only.
	fmt.Fprintf(w, "repet_learning_telegram_oldest_ready_seconds %d\nrepet_learning_telegram_failed_last_30_minutes %d\n", stats.OldestReadySeconds, stats.FailedLast30Minutes)
	fmt.Fprintln(w, "# TYPE repet_learning_telegram_outcomes_total counter")
	// #nosec G705 -- Plain-text Prometheus samples interpolate numbers only.
	fmt.Fprintf(w, "repet_learning_telegram_outcomes_total{outcome=\"sent\"} %d\nrepet_learning_telegram_outcomes_total{outcome=\"skipped\"} %d\nrepet_learning_telegram_outcomes_total{outcome=\"failed\"} %d\nrepet_learning_telegram_outcomes_total{outcome=\"retry\"} %d\n", stats.Sent, stats.Skipped, stats.Failed, stats.Retries)
	fmt.Fprintln(w, "# TYPE repet_learning_telegram_rate_limited_total counter\n# TYPE repet_learning_telegram_delivery_delay_seconds summary")
	// #nosec G705 -- Plain-text Prometheus samples interpolate numbers only.
	fmt.Fprintf(w, "repet_learning_telegram_rate_limited_total %d\nrepet_learning_telegram_delivery_delay_seconds_sum %g\nrepet_learning_telegram_delivery_delay_seconds_count %d\n", stats.RateLimit, stats.DeliveryDelaySeconds, stats.Sent)
}

var latencyBuckets = [...]time.Duration{5 * time.Millisecond, 20 * time.Millisecond, 50 * time.Millisecond,
	100 * time.Millisecond, 250 * time.Millisecond, 500 * time.Millisecond, time.Second, 3 * time.Second, 10 * time.Second, 30 * time.Second}

type requestStats struct {
	statuses [5]uint64
	buckets  [len(latencyBuckets)]uint64
	total    uint64
	elapsed  time.Duration
}

func (m *requestStats) observe(status int, elapsed time.Duration) {
	class := min(max(status/100, 1), len(m.statuses))
	m.statuses[class-1]++
	for i, bound := range latencyBuckets {
		if elapsed <= bound {
			m.buckets[i]++
		}
	}
	m.total++
	m.elapsed += elapsed
}

type apiTelemetry struct {
	mu      sync.Mutex
	http    requestStats
	routes  map[string]requestStats
	limited map[string]uint64
	email   [2]uint64
}

func (m *apiTelemetry) observeEmail(err error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if err != nil {
		m.email[1]++
	} else {
		m.email[0]++
	}
}

func (m *apiTelemetry) observeHTTP(method, route string, status int, elapsed time.Duration) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.http.observe(status, elapsed)
	if route == "[unmatched]" {
		return
	}
	if m.routes == nil {
		m.routes = make(map[string]requestStats)
	}
	key := method + " " + route
	stats := m.routes[key]
	stats.observe(status, elapsed)
	m.routes[key] = stats
}

func (m *apiTelemetry) rateLimit(operation string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.limited == nil {
		m.limited = make(map[string]uint64)
	}
	m.limited[operation]++
}

func (m *apiTelemetry) write(w io.Writer) {
	m.mu.Lock()
	httpStats, routes, limited, email := m.http, maps.Clone(m.routes), maps.Clone(m.limited), m.email
	m.mu.Unlock()
	fmt.Fprintln(w, "# TYPE repet_core_up gauge\nrepet_core_up 1")
	fmt.Fprintln(w, "# TYPE repet_http_requests_total counter")
	for i, count := range httpStats.statuses {
		fmt.Fprintf(w, "repet_http_requests_total{status_class=\"%dxx\"} %d\n", i+1, count)
	}
	fmt.Fprintln(w, "# TYPE repet_http_request_duration_seconds histogram")
	writeLatency(w, "repet_http_request_duration_seconds", "", httpStats)
	fmt.Fprintln(w, "# TYPE repet_http_route_requests_total counter")
	for _, key := range slices.Sorted(maps.Keys(routes)) {
		method, route, _ := strings.Cut(key, " ")
		for i, count := range routes[key].statuses {
			fmt.Fprintf(w, "repet_http_route_requests_total{method=%q,route=%q,status_class=\"%dxx\"} %d\n", method, route, i+1, count)
		}
	}
	fmt.Fprintln(w, "# TYPE repet_http_route_duration_seconds histogram")
	for _, key := range slices.Sorted(maps.Keys(routes)) {
		method, route, _ := strings.Cut(key, " ")
		writeLatency(w, "repet_http_route_duration_seconds", fmt.Sprintf("method=%q,route=%q", method, route), routes[key])
	}
	fmt.Fprintln(w, "# TYPE repet_rate_limited_total counter")
	for _, operation := range slices.Sorted(maps.Keys(limited)) {
		fmt.Fprintf(w, "repet_rate_limited_total{operation=%q} %d\n", operation, limited[operation])
	}
	fmt.Fprintf(w, "# TYPE repet_email_errors_total counter\nrepet_email_errors_total %d\n", email[1])
	fmt.Fprintf(w, "# TYPE repet_email_sent_total counter\nrepet_email_sent_total %d\n", email[0])
}

func writeLatency(w io.Writer, name, labels string, stats requestStats) {
	bucketLabels := labels
	if labels != "" {
		labels = "{" + labels + "}"
		bucketLabels += ","
	}
	for i, bound := range latencyBuckets {
		fmt.Fprintf(w, "%s_bucket{%sle=\"%g\"} %d\n", name, bucketLabels, bound.Seconds(), stats.buckets[i])
	}
	fmt.Fprintf(w, "%s_bucket{%sle=\"+Inf\"} %d\n", name, bucketLabels, stats.total)
	fmt.Fprintf(w, "%s_sum%s %g\n%s_count%s %d\n", name, labels, stats.elapsed.Seconds(), name, labels, stats.total)
}
