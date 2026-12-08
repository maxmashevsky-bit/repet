package bottransport

import (
	"errors"
	"net/http"
	"net/netip"
	"net/url"
	"strings"
	"time"
)

const DefaultURL = "http://127.0.0.1:8082"

func Client(origin string, transport http.RoundTripper) (string, *http.Client, error) {
	if origin == "" {
		origin = DefaultURL
	}
	u, err := url.Parse(origin)
	if err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.User != nil || u.Opaque != "" || u.RawQuery != "" ||
		u.ForceQuery || u.Fragment != "" || (u.EscapedPath() != "" && u.EscapedPath() != "/") || !privateHost(u.Hostname()) {
		return "", nil, errors.New("BOT_INTERNAL_URL must point to the private API listener")
	}
	if transport == nil {
		transport = http.DefaultTransport
	}
	if original, ok := transport.(*http.Transport); ok {
		direct := original.Clone()
		direct.Proxy = nil
		transport = direct
	}
	return strings.TrimSuffix(u.String(), "/"), &http.Client{
		Transport: transport,
		Timeout:   5 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}, nil
}

func privateHost(host string) bool {
	if strings.EqualFold(host, "localhost") || strings.EqualFold(host, "bot-api") {
		return true
	}
	ip, err := netip.ParseAddr(host)
	return err == nil && (ip.Unmap().IsLoopback() || ip.Unmap().IsPrivate())
}
