package httpx_test

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/paperplanehq/tripbuddy-points-service/internal/platform/apperr"
	"github.com/paperplanehq/tripbuddy-points-service/internal/platform/httpx"
)

// Fail is the one error mapping for every route: each Kind has a status, Busy asks for a retry, and
// an error that is not an *apperr.Error never leaks its text.
func TestFailMapsEveryKind(t *testing.T) {
	for _, tc := range []struct {
		name   string
		err    error
		status int
		code   string
		retry  bool
	}{
		{"invalid", apperr.New(apperr.Invalid, "INSUFFICIENT_BALANCE", "x"), 422, "INSUFFICIENT_BALANCE", false},
		{"validation", apperr.Validation("bad"), 422, "VALIDATION_ERROR", false},
		{"not found", apperr.New(apperr.NotFound, "NOT_FOUND", "x"), 404, "NOT_FOUND", false},
		{"forbidden", apperr.New(apperr.Forbidden, "SAME_APPROVER", "x"), 403, "SAME_APPROVER", false},
		{"conflict", apperr.New(apperr.Conflict, "ALREADY_DECIDED", "x"), 409, "ALREADY_DECIDED", false},
		{"busy", apperr.NewBusy(errors.New("lock timeout")), 503, "SERVICE_BUSY", true},
		{"unavailable", apperr.New(apperr.Unavailable, "CASH_OUT_PAUSED", "x"), 503, "CASH_OUT_PAUSED", false},
		{"wrapped", errors.Join(errors.New("context"), apperr.New(apperr.Conflict, "ALREADY_DECIDED", "x")), 409, "ALREADY_DECIDED", false},
		{"plain", errors.New("pq: password authentication failed"), 500, "INTERNAL_SERVER_ERROR", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			w, body := serve(t, func(w http.ResponseWriter, r *http.Request) {
				httpx.Fail(w, r, slog.New(slog.DiscardHandler), tc.err)
			}, "")
			if got := body["error"].(map[string]any)["code"]; w.Code != tc.status || got != tc.code {
				t.Errorf("%d %v, want %d %s", w.Code, got, tc.status, tc.code)
			}
			if tc.retry != (w.Header().Get("Retry-After") != "") {
				t.Errorf("Retry-After = %q", w.Header().Get("Retry-After"))
			}
			if strings.Contains(w.Body.String(), "password") || strings.Contains(w.Body.String(), "lock timeout") {
				t.Errorf("internal text leaked: %s", w.Body)
			}
		})
	}
}

// A caller that hung up is not a server fault: 499, nothing written, whatever the error was.
func TestFailClientGone(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	r := httptest.NewRequest(http.MethodGet, "/x", nil).WithContext(ctx)
	w := httptest.NewRecorder()
	httpx.Fail(w, r, slog.New(slog.DiscardHandler), apperr.NewBusy(errors.New("canceling statement")))
	if w.Code != 499 || w.Body.Len() != 0 {
		t.Errorf("%d %q, want 499 with no body", w.Code, w.Body)
	}
}
