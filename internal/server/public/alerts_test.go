package public_test

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/paperplanehq/tripbuddy-points-service/internal/monitor"
	"github.com/paperplanehq/tripbuddy-points-service/internal/platform/apperr"
)

// alertStore is an in-memory monitor.ReportStore (the real one is monitor/pgrepo, tested on
// Postgres there); err makes every call fail.
type alertStore struct {
	open  map[string]int64
	next  int64
	calls int
	err   error
}

func (s *alertStore) FireExternal(_ context.Context, b monitor.Breach, _ time.Time) (int64, bool, error) {
	s.calls++
	if s.err != nil {
		return 0, false, s.err
	}
	if id, ok := s.open[b.Fingerprint]; ok {
		return id, false, nil
	}
	if s.open == nil {
		s.open = map[string]int64{}
	}
	s.next++
	s.open[b.Fingerprint] = s.next
	return s.next, true, nil
}

func (s *alertStore) ResolveExternal(_ context.Context, _, fp string, _ time.Time) (int64, bool, error) {
	s.calls++
	if s.err != nil {
		return 0, false, s.err
	}
	id, ok := s.open[fp]
	delete(s.open, fp)
	return id, ok, nil
}

func (f *fakeLedger) Report(ctx context.Context, r monitor.Report) (monitor.ReportResult, error) {
	return monitor.Ingest{Store: &f.alerts, Now: func() time.Time { return now }}.Report(ctx, r)
}

func alertRequest(body, secret string) *http.Request {
	return adminRequest(http.MethodPost, "/internal/v1/alerts", body, secret, now)
}

func TestPostAlertLifecycle(t *testing.T) {
	h := newServer(&fakeLedger{})
	steps := []struct {
		body, outcome string
		alertID       any
	}{
		{`{"rule":"dead_letter","state":"firing","summary":"2 dead-letter items, oldest 1 h 20 min"}`, "opened", float64(1)},
		{`{"rule":"dead_letter","state":"firing","summary":"3 dead-letter items, oldest 1 h 30 min"}`, "updated", float64(1)},
		{`{"rule":"dead_letter","state":"resolved"}`, "resolved", float64(1)},
		{`{"rule":"dead_letter","state":"resolved"}`, "not_open", nil},
	}
	for i, s := range steps {
		res, env := serve(h, alertRequest(s.body, adminSecret))
		if res.Code != http.StatusOK || env["success"] != true {
			t.Fatalf("step %d: %d %v", i+1, res.Code, env)
		}
		data := env["data"].(map[string]any)
		if data["outcome"] != s.outcome || data["alert_id"] != s.alertID || data["severity"] != "P1" ||
			data["playbook"] != "§4.6 dead_letter" || data["fingerprint"] != "dead_letter" || data["rule"] != "dead_letter" {
			t.Errorf("step %d: data = %v, want outcome %s, alert_id %v", i+1, data, s.outcome, s.alertID)
		}
	}
}

func TestPostAlertRejects(t *testing.T) {
	const firing = `{"rule":"dead_letter","state":"firing","summary":"1 item"}`
	tests := []struct {
		name, body, secret string
		storeErr           error
		status             int
		code               string
	}{
		{"signed with events secret", firing, eventsSecret, nil, 401, "INVALID_SIGNATURE"},
		{"unknown rule", `{"rule":"disk_full","state":"firing","summary":"s"}`, adminSecret, nil, 422, "UNKNOWN_ALERT_RULE"},
		{"built-in rule", `{"rule":"points_spike","state":"resolved"}`, adminSecret, nil, 422, "UNKNOWN_ALERT_RULE"},
		{"caller sets severity", `{"rule":"dead_letter","state":"firing","summary":"s","severity":"P2"}`, adminSecret, nil, 422, "VALIDATION_ERROR"},
		{"not JSON", `rule=dead_letter`, adminSecret, nil, 422, "VALIDATION_ERROR"},
		{"bad state", `{"rule":"dead_letter","state":"open","summary":"s"}`, adminSecret, nil, 422, "VALIDATION_ERROR"},
		{"firing without summary", `{"rule":"dead_letter","state":"firing"}`, adminSecret, nil, 422, "VALIDATION_ERROR"},
		{"summary too long", `{"rule":"dead_letter","state":"firing","summary":"` + strings.Repeat("x", monitor.MaxSummaryLen+1) + `"}`, adminSecret, nil, 422, "VALIDATION_ERROR"},
		{"store busy", firing, adminSecret, apperr.NewBusy(errors.New("lock timeout")), 503, "SERVICE_BUSY"},
		{"store failure", firing, adminSecret, errors.New("db down"), 500, "INTERNAL_SERVER_ERROR"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			f := &fakeLedger{alerts: alertStore{err: tc.storeErr}}
			res, body := serve(newServer(f), alertRequest(tc.body, tc.secret))
			assertError(t, res, body, tc.status, tc.code)
			if tc.status == 401 || tc.status == 422 {
				if f.alerts.calls != 0 {
					t.Error("store called for a refused request")
				}
			}
		})
	}
}
