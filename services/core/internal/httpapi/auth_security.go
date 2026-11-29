package httpapi

import (
	"context"
	"net"
	"net/http"
	"net/netip"
	"strconv"
	"strings"
	"time"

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

type authRequestLimiter interface {
	ConsumeAuthLimits(context.Context, []store.AuthLimit) (time.Duration, error)
}

func writeAuthLimited(w http.ResponseWriter, retry time.Duration) {
	seconds := max(1, int((retry+time.Second-1)/time.Second))
	w.Header().Set("Retry-After", strconv.Itoa(seconds))
	WriteJSON(w, http.StatusTooManyRequests, map[string]AppError{"error": {Code: "rate_limited", Message: "Слишком много запросов. Попробуйте позже.", Status: http.StatusTooManyRequests}})
}
