package httpapi

import (
	"context"
	"net"
	"net/http"
	"net/netip"
	"strconv"
	"strings"
	"time"

	"tutor-platform/services/core/internal/config"
	"tutor-platform/services/core/internal/store"
)

func trustedProxyIP(cidrs []string) func(http.Handler) http.Handler {
	prefixes := make([]netip.Prefix, 0, len(cidrs))
	for _, value := range cidrs {
		if prefix, err := netip.ParsePrefix(value); err == nil && prefix.Bits() > 0 {
			prefixes = append(prefixes, prefix)
		}
	}
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			host := r.RemoteAddr
			if value, _, err := net.SplitHostPort(host); err == nil {
				host = value
			}
			if peer, err := netip.ParseAddr(host); err == nil {
				peer = peer.Unmap()
				r.RemoteAddr = peer.String()
				for _, prefix := range prefixes {
					if !prefix.Contains(peer) {
						continue
					}
					values := r.Header.Values("X-Forwarded-For")
					if len(values) == 1 {
						if ip, err := netip.ParseAddr(strings.TrimSpace(values[0])); err == nil && ip.Zone() == "" && !ip.IsUnspecified() && !ip.IsMulticast() {
							r.RemoteAddr = ip.Unmap().String()
						}
					}
					break
				}
			}
			next.ServeHTTP(w, r)
		})
	}
}

type authBudget struct {
	scope   string
	subject string
	maximum int
	window  time.Duration
}

type authRequestLimiter interface {
	ConsumeAuthLimit(context.Context, string, string, int, time.Duration) (time.Duration, error)
	ConsumeAuthLimits(context.Context, []store.AuthLimit) (time.Duration, error)
}

func newAuthWork() map[string]chan struct{} {
	return map[string]chan struct{}{
		"login": make(chan struct{}, 2), "register": make(chan struct{}, 1),
		"forgot-password": make(chan struct{}, 1), "reset-password": make(chan struct{}, 1),
		"verification-email": make(chan struct{}, 1), "mfa-enroll": make(chan struct{}, 1),
		"mfa-confirm": make(chan struct{}, 1),
	}
}

func (s *Server) beginAuth(w http.ResponseWriter, r *http.Request, action, subject string) (func(), bool) {
	// Load always enables limits; zero-value configurations are used only by in-process fixtures.
	if !s.cfg.AuthRateLimitsEnabled {
		return func() {}, true
	}
	if action != "reset-password" {
		subject = strings.ToLower(strings.TrimSpace(subject))
	}
	if subject == "" {
		subject = "empty"
	}
	ip := requestIP(r)
	var budgets []authBudget
	shared := []store.AuthLimit{{Scope: "auth:global", Subject: "server", Maximum: 120, Window: time.Minute}}
	switch action {
	case "register":
		budgets = append(budgets, authBudget{"register:ip", ip, s.cfg.RateLimit(config.RateRegisterIP), time.Hour}, authBudget{"register:account", subject, 3, time.Hour})
		shared = append(shared, store.AuthLimit{Scope: "register:global", Subject: "server", Maximum: s.cfg.RateLimit(config.RateRegisterTotal), Window: time.Hour}, store.AuthLimit{Scope: "mail:global", Subject: "server", Maximum: 120, Window: time.Hour})
	case "login":
		budgets = append(budgets, authBudget{"login:ip", ip, 30, time.Minute})
	case "forgot-password":
		budgets = append(budgets, authBudget{"forgot:ip", ip, s.cfg.RateLimit(config.RateResetIP), 15 * time.Minute}, authBudget{"forgot:account", subject, s.cfg.RateLimit(config.RateResetEmail), time.Hour})
		shared = append(shared, store.AuthLimit{Scope: "forgot:global", Subject: "server", Maximum: 60, Window: time.Hour}, store.AuthLimit{Scope: "mail:global", Subject: "server", Maximum: 120, Window: time.Hour})
	case "verification-email":
		budgets = append(budgets, authBudget{"verification:ip", ip, 10, 15 * time.Minute})
		shared = append(shared, store.AuthLimit{Scope: "verification:minute", Subject: subject, Maximum: s.cfg.RateLimit(config.RateVerifyMinute), Window: time.Minute},
			store.AuthLimit{Scope: "verification:hour", Subject: subject, Maximum: s.cfg.RateLimit(config.RateVerifyHour), Window: time.Hour})
		shared = append(shared, store.AuthLimit{Scope: "mail:global", Subject: "server", Maximum: 120, Window: time.Hour})
	case "reset-password":
		budgets = append(budgets, authBudget{"reset:ip", ip, 10, time.Minute}, authBudget{"reset:token", subject, 5, time.Minute})
	case "mfa-enroll", "mfa-confirm":
		budgets = append(budgets, authBudget{action + ":ip", ip, 15, time.Minute}, authBudget{action + ":account", subject, 5, 5 * time.Minute})
		shared = append(shared, store.AuthLimit{Scope: action + ":global", Subject: "server", Maximum: 60, Window: time.Minute})
	default:
		WriteError(w, ErrBadRequest)
		return nil, false
	}
	work := s.authWork[action]
	select {
	case work <- struct{}{}:
		release := func() { <-work }
		limits := make([]store.AuthLimit, 0, len(budgets)+len(shared))
		for _, budget := range budgets {
			limits = append(limits, store.AuthLimit{Scope: budget.scope, Subject: budget.subject, Maximum: budget.maximum, Window: budget.window})
		}
		limits = append(limits, shared...)
		retry, err := s.authLimits.ConsumeAuthLimits(r.Context(), limits)
		if err != nil || retry > 0 {
			release()
			if err != nil {
				WriteError(w, err)
			} else {
				s.writeRateLimited(w, action, retry)
			}
			return nil, false
		}
		return release, true
	default:
		s.writeRateLimited(w, action, time.Second)
		return nil, false
	}
}

func requestIP(r *http.Request) string {
	if r.RemoteAddr == "" {
		return "unknown"
	}
	return r.RemoteAddr
}

func (s *Server) writeRateLimited(w http.ResponseWriter, scope string, retry time.Duration) {
	s.telemetry.rateLimit(scope)
	writeAuthLimited(w, retry)
}

func writeAuthLimited(w http.ResponseWriter, retry time.Duration) {
	seconds := max(1, int((retry+time.Second-1)/time.Second))
	w.Header().Set("Retry-After", strconv.Itoa(seconds))
	WriteJSON(w, http.StatusTooManyRequests, map[string]AppError{"error": {Code: "rate_limited", Message: "Слишком много запросов. Попробуйте позже.", Status: http.StatusTooManyRequests}})
}
