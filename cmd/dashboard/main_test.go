package main

import (
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
	"testing/fstest"

	"github.com/paperplanehq/tripbuddy-points-service/internal/config"
)

func TestNewServerServesBuiltApp(t *testing.T) {
	cfg := config.Dashboard{BackendURL: "https://api.tripbuddy.la", AdminAPIBase: "/api/v1/admin", Environment: "dev", Port: 0}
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
	srv, err := newServer(config.Dashboard{BackendURL: "http://localhost:8000"}, files)
	if err != nil {
		t.Fatal(err)
	}
	res := httptest.NewRecorder()
	srv.Handler.ServeHTTP(res, httptest.NewRequest(http.MethodGet, "/healthz", nil))
	if res.Code != http.StatusOK && res.Code != http.StatusServiceUnavailable {
		t.Errorf("healthz = %d", res.Code)
	}
}
