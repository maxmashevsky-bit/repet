package main

import (
	"fmt"
	"net/http"
	"net/http/pprof"
	"net/netip"
	"time"
)

func diagnosticsServer(addr string) (*http.Server, error) {
	if addr == "" {
		return nil, nil
	}
	listen, err := netip.ParseAddrPort(addr)
	if err != nil || !listen.Addr().IsLoopback() || listen.Port() == 0 {
		return nil, fmt.Errorf("diagnostics address must be a loopback IP and nonzero port")
	}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /debug/pprof/", pprof.Index)
	mux.HandleFunc("GET /debug/pprof/cmdline", http.NotFound)
	mux.HandleFunc("GET /debug/pprof/symbol", pprof.Symbol)
	mux.HandleFunc("GET /debug/pprof/profile", pprof.Profile)
	mux.HandleFunc("GET /debug/pprof/trace", pprof.Trace)
	return &http.Server{
		Addr: addr, Handler: mux, ReadHeaderTimeout: 5 * time.Second,
		IdleTimeout: 10 * time.Second, WriteTimeout: 60 * time.Second,
	}, nil
}
