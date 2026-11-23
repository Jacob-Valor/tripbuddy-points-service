package httpx_test

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/paperplanehq/tripbuddy-points-service/internal/platform/httpx"
)

func keys(m map[string]any) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	slices.Sort(out)
	return out
}

// serve runs h behind WithRequestID and decodes the JSON body.
func serve(t *testing.T, h http.HandlerFunc, reqID string) (*httptest.ResponseRecorder, map[string]any) {
	t.Helper()
	r := httptest.NewRequest(http.MethodPost, "/some/path?x=1", nil)
	if reqID != "" {
		r.Header.Set(httpx.HeaderRequestID, reqID)
	}
	w := httptest.NewRecorder()
	httpx.WithRequestID(h).ServeHTTP(w, r)
	var body map[string]any
	if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
		t.Fatalf("body %q: %v", w.Body, err)
	}
	if ct := w.Header().Get("Content-Type"); ct != "application/json" {
		t.Errorf("Content-Type = %q", ct)
	}
	return w, body
}

func TestWriteSuccess(t *testing.T) {
	w, body := serve(t, func(w http.ResponseWriter, r *http.Request) {
		httpx.WriteSuccess(w, r, http.StatusCreated, map[string]int{"n": 1}, "")
	}, "req-1")
	if w.Code != http.StatusCreated {
		t.Errorf("status = %d", w.Code)
	}
	if got := keys(body); !slices.Equal(got, []string{"data", "message", "request_id", "success", "timestamp"}) {
		t.Fatalf("keys = %v", got)
	}
	if body["success"] != true || body["message"] != "Operation successful" || body["request_id"] != "req-1" {
		t.Errorf("body = %v", body)
	}
	if _, err := time.Parse("2006-01-02T15:04:05.000000", body["timestamp"].(string)); err != nil {
		t.Errorf("timestamp is not Python's naive isoformat: %v", err)
	}
}

func TestWriteError(t *testing.T) {
	e := httpx.NewError(http.StatusConflict, "CONFLICT", "Already there")
	e.Fields = []httpx.FieldError{{Field: "event_id", Message: "taken"}}
	e.Details = map[string]string{"hint": "retry"}
	w, body := serve(t, func(w http.ResponseWriter, r *http.Request) {
		httpx.WriteError(w, r, e)
	}, "req-2")
	if w.Code != http.StatusConflict {
		t.Errorf("status = %d", w.Code)
	}
	if got := keys(body); !slices.Equal(got, []string{"error", "meta", "success"}) {
		t.Fatalf("keys = %v", got)
	}
	errBody := body["error"].(map[string]any)
	if errBody["code"] != "CONFLICT" || errBody["message"] != "Already there" || errBody["status_code"] != float64(409) {
		t.Errorf("error = %v", errBody)
	}
	if f := errBody["fields"].([]any); len(f) != 1 {
		t.Errorf("fields = %v", f)
	}
	meta := body["meta"].(map[string]any)
	if got := keys(meta); !slices.Equal(got, []string{"method", "path", "request_id", "timestamp"}) {
		t.Errorf("meta keys = %v", got)
	}
	if meta["path"] != "/some/path" || meta["method"] != http.MethodPost || meta["request_id"] != "req-2" {
		t.Errorf("meta = %v", meta)
	}
	if !strings.HasSuffix(meta["timestamp"].(string), "Z") {
		t.Errorf("meta.timestamp = %v", meta["timestamp"])
	}
}

func TestWriteErrorHidesUnknownErrors(t *testing.T) {
	for name, err := range map[string]error{
		"plain":   errors.New("pq: password authentication failed for user secret"),
		"wrapped": errors.Join(errors.New("ctx"), errors.New("db down")),
		"nil":     nil,
	} {
		t.Run(name, func(t *testing.T) {
			w, body := serve(t, func(w http.ResponseWriter, r *http.Request) { httpx.WriteError(w, r, err) }, "")
			errBody := body["error"].(map[string]any)
			if w.Code != 500 || errBody["code"] != "INTERNAL_SERVER_ERROR" || strings.Contains(w.Body.String(), "password") {
				t.Errorf("%d %s", w.Code, w.Body)
			}
			if f, ok := errBody["fields"].([]any); !ok || len(f) != 0 {
				t.Errorf("fields = %v, want []", errBody["fields"])
			}
		})
	}
	// A wrapped *Error keeps its status and code.
	wrapped := errors.Join(errors.New("context"), httpx.NewError(http.StatusTeapot, "TEAPOT", "short and stout"))
	w, body := serve(t, func(w http.ResponseWriter, r *http.Request) { httpx.WriteError(w, r, wrapped) }, "")
	if w.Code != http.StatusTeapot || body["error"].(map[string]any)["code"] != "TEAPOT" {
		t.Errorf("wrapped *Error = %d %v", w.Code, body)
	}
}

func TestRequestID(t *testing.T) {
	tests := []struct {
		name, in string
		keep     bool
	}{
		{"caller id kept", "abc-123", true},
		{"missing → generated", "", false},
		{"too long → replaced", strings.Repeat("a", 129), false},
		{"control chars → replaced", "abc\x01def", false},
		{"spaces → replaced", "abc def", false},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			var seen string
			w, _ := serve(t, func(w http.ResponseWriter, r *http.Request) {
				seen = httpx.RequestID(r.Context())
				httpx.WriteSuccess(w, r, http.StatusOK, nil, "ok")
			}, tc.in)
			echoed := w.Header().Get(httpx.HeaderRequestID)
			if seen == "" || echoed != seen {
				t.Fatalf("context id %q, header %q", seen, echoed)
			}
			if tc.keep != (seen == tc.in) {
				t.Errorf("id = %q for input %q", seen, tc.in)
			}
			if !tc.keep && len(seen) != 36 {
				t.Errorf("generated id %q is not a uuid", seen)
			}
		})
	}
	if id := httpx.RequestID(httptest.NewRequest(http.MethodGet, "/", nil).Context()); id != "" {
		t.Errorf("outside middleware = %q", id)
	}
}
