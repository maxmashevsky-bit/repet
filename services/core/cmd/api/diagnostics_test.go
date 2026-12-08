package main

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestDiagnosticsRequireLoopback(t *testing.T) {
	for _, addr := range []string{":6060", "0.0.0.0:6060", "localhost:6060", "[::]:6060", "127.0.0.1:0"} {
		if server, err := diagnosticsServer(addr); err == nil || server != nil {
			t.Errorf("diagnostics accepted %q", addr)
		}
	}
	if server, err := diagnosticsServer(""); err != nil || server != nil {
		t.Fatal("diagnostics must be disabled by default")
	}
	server, err := diagnosticsServer("127.0.0.1:6060")
	if err != nil {
		t.Fatal(err)
	}
	for path, want := range map[string]int{"/debug/pprof/goroutine": 200, "/debug/pprof/cmdline": 404, "/metrics": 404} {
		w := httptest.NewRecorder()
		server.Handler.ServeHTTP(w, httptest.NewRequest(http.MethodGet, path, nil))
		if w.Code != want {
			t.Errorf("%s returned %d, want %d", path, w.Code, want)
		}
	}
}
