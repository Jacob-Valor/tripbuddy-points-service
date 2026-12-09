package main

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"testing"
	"testing/fstest"
	"time"

	"github.com/paperplanehq/tripbuddy-points-service/internal/platform/config"
)

func TestNewServerServesBuiltApp(t *testing.T) {
	cfg := config.Dashboard{BackendURL: "https://api.tripbuddy.la", IdentityURL: "https://identity.tripbuddy.la", Environment: "dev", Port: 0}
	files := fstest.MapFS{"index.html": {Data: []byte("<title>Points</title>")}}
	srv, err := newServer(cfg, files)
	if err != nil {
		t.Fatal(err)
	}
	ts := httptest.NewServer(srv.Handler)
	defer ts.Close()
	res, err := http.Get(ts.URL + "/wallets/u1")
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(res.Body)
	_ = res.Body.Close()
	if res.StatusCode != 200 || string(body) != "<title>Points</title>" {
		t.Errorf("%d %q", res.StatusCode, body)
	}
	if srv.ReadHeaderTimeout == 0 || srv.WriteTimeout == 0 {
		t.Error("server without timeouts")
	}
}

// The embedded dist has only .gitkeep until `bun run build`: the server still starts, healthz says 503.
func TestEmbeddedDistLoads(t *testing.T) {
	files, err := dist()
	if err != nil {
		t.Fatal(err)
	}
	srv, err := newServer(config.Dashboard{BackendURL: "http://localhost:8000", IdentityURL: "http://localhost:8080"}, files)
	if err != nil {
		t.Fatal(err)
	}
	res := httptest.NewRecorder()
	srv.Handler.ServeHTTP(res, httptest.NewRequest(http.MethodGet, "/healthz", nil))
	if res.Code != http.StatusOK && res.Code != http.StatusServiceUnavailable {
		t.Errorf("healthz = %d", res.Code)
	}
}

// run serves the embedded app until its context ends (SIGTERM), then stops cleanly.
func TestRunServesUntilCancel(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	cfg := config.Dashboard{BackendURL: "http://localhost:8000", IdentityURL: "http://localhost:8080", Environment: "dev", Port: ln.Addr().(*net.TCPAddr).Port, ShutdownTimeout: time.Second}
	_ = ln.Close()

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan error, 1)
	go func() { done <- run(ctx, cfg, slog.New(slog.DiscardHandler)) }()
	// healthz is 200 with a built app and 503 with only .gitkeep: any answer means it serves.
	for deadline := time.Now().Add(5 * time.Second); ; time.Sleep(20 * time.Millisecond) {
		if res, err := http.Get(fmt.Sprintf("http://127.0.0.1:%d/healthz", cfg.Port)); err == nil {
			_ = res.Body.Close()
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("dashboard never answered /healthz")
		}
	}
	cancel()
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("run after cancel: %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("run did not stop after cancel")
	}
}
