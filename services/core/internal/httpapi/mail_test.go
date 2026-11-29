package httpapi

import (
	"context"
	"net"
	"testing"
	"time"

	"tutor-platform/services/core/internal/config"
)

func TestSMTPStopsWhenRequestIsCancelled(t *testing.T) {
	listener, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	result := make(chan error, 1)
	go func() {
		cfg := config.Config{SMTPAddr: listener.Addr().String(), SMTPFrom: "sender@example.test"}
		result <- sendEmail(ctx, cfg, "recipient@example.test", "Fixture", "Synthetic message")
	}()
	if err := listener.(*net.TCPListener).SetDeadline(time.Now().Add(5 * time.Second)); err != nil {
		t.Fatal(err)
	}
	conn, err := listener.Accept()
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	cancel()
	select {
	case err := <-result:
		if err == nil {
			t.Fatal("SMTP unexpectedly accepted the message")
		}
	case <-time.After(2 * time.Second):
		t.Fatal("SMTP did not stop waiting for the greeting after cancellation")
	}
}
