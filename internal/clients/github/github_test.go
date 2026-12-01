package github

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

const token = "ghp_FAKE-token" //nolint:gosec // G101: fake token

func TestDispatch(t *testing.T) {
	var got struct {
		path, method, auth, accept, version, ctype string
		body                                       map[string]any
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got.path, got.method = r.URL.Path, r.Method
		got.auth, got.accept, got.version, got.ctype = r.Header.Get("Authorization"), r.Header.Get("Accept"), r.Header.Get("X-GitHub-Api-Version"), r.Header.Get("Content-Type")
		b, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(b, &got.body)
		w.WriteHeader(http.StatusNoContent)
	}))
	defer srv.Close()

	err := New(srv.URL+"/", token, nil).Dispatch(context.Background(), "paperplanehq/points", "band-breach", map[string]string{"rule": "r"})
	if err != nil {
		t.Fatal(err)
	}
	if got.path != "/repos/paperplanehq/points/dispatches" || got.method != http.MethodPost || got.auth != "Bearer "+token ||
		got.accept != "application/vnd.github+json" || got.version != "2022-11-28" || got.ctype != "application/json" {
		t.Errorf("request %+v", got)
	}
	if b, _ := json.Marshal(got.body); string(b) != `{"client_payload":{"rule":"r"},"event_type":"band-breach"}` {
		t.Errorf("body %s", b)
	}
}

func TestDispatchErrors(t *testing.T) {
	ctx := context.Background()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusNotFound)
		_, _ = io.WriteString(w, `{"message":"Not Found"}`)
	}))
	defer srv.Close()
	err := New(srv.URL, token, nil).Dispatch(ctx, "o/r", "e", nil)
	var se *StatusError
	if !errors.As(err, &se) || se.Status != 404 || se.Message != "Not Found" {
		t.Errorf("404: %v", err)
	}

	dead := httptest.NewServer(http.NotFoundHandler())
	dead.Close()
	errs := []error{
		err,
		New(dead.URL, token, nil).Dispatch(ctx, "o/r", "e", nil),
		New("://bad", token, nil).Dispatch(ctx, "o/r", "e", nil),
		New(srv.URL, token, nil).Dispatch(ctx, "../../user", "e", nil),
		New(srv.URL, token, nil).Dispatch(ctx, "o/r", "e", map[string]any{"f": func() {}}),
	}
	for i, err := range errs {
		if err == nil || strings.Contains(err.Error(), token) {
			t.Errorf("error %d: %v", i, err)
		}
	}

	tls := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusNoContent) }))
	defer tls.Close()
	if err := New(tls.URL, token, nil).Dispatch(ctx, "o/r", "e", nil); err == nil || !strings.Contains(err.Error(), "certificate") {
		t.Errorf("self-signed certificate accepted: %v", err)
	}
}

func TestValidRepository(t *testing.T) {
	for repo, want := range map[string]bool{
		"paperplanehq/tripbuddy-points-service": true, "o/r.go": true,
		"": false, "o": false, "o/r/x": false, "../r": false, "o/r?x=1": false, "o /r": false,
	} {
		if ValidRepository(repo) != want {
			t.Errorf("ValidRepository(%q) != %v", repo, want)
		}
	}
}
