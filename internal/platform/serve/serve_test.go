package serve_test

import (
	"context"
	"log/slog"
	"net"
	"net/http"
	"testing"
	"time"

	"github.com/paperplanehq/tripbuddy-points-service/internal/platform/serve"
)

var quiet = slog.New(slog.DiscardHandler)

// A cancelled context (SIGTERM from the orchestrator) shuts the server down cleanly: Run returns nil.
func TestRunStopsOnCancel(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- serve.Run(ctx, quiet, serve.Server(0, http.NotFoundHandler()), time.Second) }()
	cancel()
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("Run after cancel = %v, want nil", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("Run did not stop after cancel")
	}
}

// A port already in use is an error at start, not a server that never answers.
func TestRunFailsOnTakenPort(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = ln.Close() }()
	srv := &http.Server{Addr: ln.Addr().String(), Handler: http.NotFoundHandler(), ReadHeaderTimeout: time.Second}
	if err := serve.Run(context.Background(), quiet, srv, time.Second); err == nil {
		t.Fatal("Run on a taken port = nil, want an error")
	}
}
