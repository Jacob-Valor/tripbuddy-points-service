package auth_test

import (
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/iotest"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/paperplanehq/tripbuddy-points-service/internal/auth"
	"github.com/paperplanehq/tripbuddy-points-service/internal/auth/authtest"
)

const guardSecret = "guard-secret-0123456789abcdef0123456789"

// guardRouter has one route with a verifier (/signed) and one added to the group without one (/forgotten).
func guardRouter(reached *string) http.Handler {
	now := time.Now()
	r := chi.NewRouter()
	r.Group(func(r chi.Router) {
		r.Use(auth.RequireSigned(map[string]*auth.Verifier{"POST /signed": verifier("relay", guardSecret, nonces{}, now)},
			slog.New(slog.DiscardHandler)))
		handler := func(w http.ResponseWriter, r *http.Request) { *reached = string(auth.SignedBody(r.Context())) }
		r.Post("/signed", handler)
		r.Post("/forgotten", handler)
	})
	return r
}

func guardCall(h http.Handler, req *http.Request) (int, string) {
	res := httptest.NewRecorder()
	h.ServeHTTP(res, req)
	var env struct {
		Error struct{ Code string } `json:"error"`
	}
	_ = json.Unmarshal(res.Body.Bytes(), &env)
	return res.Code, env.Error.Code
}

func signedRequest(path, body string) *http.Request {
	req := httptest.NewRequest(http.MethodPost, path, strings.NewReader(body))
	authtest.SignRequest(req, guardSecret, time.Now().Unix(), []byte(body))
	return req
}

func TestRequireSigned(t *testing.T) {
	var reached string
	h := guardRouter(&reached)
	if status, _ := guardCall(h, signedRequest("/signed", `{"a":1}`)); status != http.StatusOK || reached != `{"a":1}` {
		t.Fatalf("signed call: %d, handler got %q", status, reached)
	}

	// A route in the group with no verifier never runs, even with a signature made for it.
	reached = "-"
	if status, code := guardCall(h, signedRequest("/forgotten", `{}`)); status != http.StatusUnauthorized ||
		code != "INVALID_SIGNATURE" || reached != "-" {
		t.Errorf("route without verifier: %d %s, handler got %q", status, code, reached)
	}

	// A body that breaks mid-read (not over the cap) is a 422, and the handler does not run.
	req := signedRequest("/signed", `{}`)
	req.Body = io.NopCloser(iotest.ErrReader(iotest.ErrTimeout))
	if status, code := guardCall(h, req); status != http.StatusUnprocessableEntity || code != "VALIDATION_ERROR" || reached != "-" {
		t.Errorf("unreadable body: %d %s, handler got %q", status, code, reached)
	}
}
