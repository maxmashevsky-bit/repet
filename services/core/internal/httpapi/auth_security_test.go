package httpapi

import (
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestTrustedProxyIP(t *testing.T) {
	for _, tc := range []struct {
		name, remote, forwarded, want string
		trusted                       []string
		duplicate                     bool
	}{
		{name: "direct spoof", remote: "198.51.100.9:1234", forwarded: "203.0.113.8", want: "198.51.100.9"},
		{name: "untrusted peer", remote: "198.51.100.9:1234", trusted: []string{"172.30.55.10/32"}, forwarded: "203.0.113.8", want: "198.51.100.9"},
		{name: "trusted proxy", remote: "172.30.55.10:1234", trusted: []string{"172.30.55.10/32"}, forwarded: "203.0.113.8", want: "203.0.113.8"},
		{name: "chain rejected", remote: "172.30.55.10:1234", trusted: []string{"172.30.55.10/32"}, forwarded: "203.0.113.8, 198.51.100.9", want: "172.30.55.10"},
		{name: "duplicate rejected", remote: "172.30.55.10:1234", trusted: []string{"172.30.55.10/32"}, forwarded: "203.0.113.8", duplicate: true, want: "172.30.55.10"},
		{name: "invalid rejected", remote: "172.30.55.10:1234", trusted: []string{"172.30.55.10/32"}, forwarded: "not-an-ip", want: "172.30.55.10"},
		{name: "ipv6", remote: "[2001:db8::10]:1234", trusted: []string{"2001:db8::10/128"}, forwarded: "2001:db8::11", want: "2001:db8::11"},
		{name: "ipv6 zone rejected", remote: "172.30.55.10:1234", trusted: []string{"172.30.55.10/32"}, forwarded: "2001:db8::11%random", want: "172.30.55.10"},
		{name: "mapped peer", remote: "[::ffff:172.30.55.10]:1234", trusted: []string{"172.30.55.10/32"}, forwarded: "::ffff:203.0.113.8", want: "203.0.113.8"},
		{name: "catch all ignored", remote: "198.51.100.9:1234", trusted: []string{"0.0.0.0/0"}, forwarded: "203.0.113.8", want: "198.51.100.9"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := httptest.NewRequest(http.MethodGet, "/", nil)
			r.RemoteAddr = tc.remote
			r.Header.Set("True-Client-IP", "192.0.2.1")
			r.Header.Set("X-Real-IP", "192.0.2.2")
			r.Header.Set("X-Forwarded-For", tc.forwarded)
			if tc.duplicate {
				r.Header.Add("X-Forwarded-For", tc.forwarded)
			}
			w := httptest.NewRecorder()
			trustedProxyIP(tc.trusted)(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { io.WriteString(w, r.RemoteAddr) })).ServeHTTP(w, r)
			if w.Body.String() != tc.want {
				t.Fatalf("remote=%q want=%q", w.Body.String(), tc.want)
			}
		})
	}
}
