package pgrepo_test

import (
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/paperplanehq/tripbuddy-points-service/internal/auth"
	"github.com/paperplanehq/tripbuddy-points-service/internal/auth/authtest"
	"github.com/paperplanehq/tripbuddy-points-service/internal/auth/pgnonces"
	"github.com/paperplanehq/tripbuddy-points-service/internal/monitor"
	"github.com/paperplanehq/tripbuddy-points-service/internal/monitor/pgrepo"
	"github.com/paperplanehq/tripbuddy-points-service/internal/server/public"
)

// TestExternalAlertRows: the insert/touch/resolve queries behind POST /internal/v1/alerts and the
// stale resolve of cmd/monitor, as points_app.
func TestExternalAlertRows(t *testing.T) {
	d := setup(t, "pgrepo_external")
	ctx := context.Background()
	s := pgrepo.New(d.app)
	t0 := lao(2026, 12, 1, 10, 0)
	t1 := t0.Add(10 * time.Minute)
	b := monitor.Breach{Fingerprint: "dead_letter", Rule: monitor.RuleDeadLetter, Severity: monitor.P1, Summary: "1 item"}

	id, opened, err := s.FireExternal(ctx, b, t0)
	if err != nil || !opened || id == 0 {
		t.Fatalf("first fire: id %d, opened %v, err %v", id, opened, err)
	}
	b.Summary = "2 items"
	again, opened, err := s.FireExternal(ctx, b, t1)
	if err != nil || opened || again != id {
		t.Fatalf("second fire: id %d, opened %v, err %v; want id %d not opened", again, opened, err, id)
	}
	b.Summary = "late"
	if _, _, err := s.FireExternal(ctx, b, t0); err != nil { // a report signed earlier, arriving late
		t.Fatal(err)
	}
	rows := activeByFingerprint(t, s, b.Fingerprint)
	if len(rows) != 1 {
		t.Fatalf("%d alerts for one fingerprint", len(rows))
	}
	a := rows[0]
	if a.Rule != monitor.RuleDeadLetter || a.Severity != monitor.P1 || a.Summary != "late" || !a.OpenedAt.Equal(t0) || !a.LastSeenAt.Equal(t1) {
		t.Fatalf("touched alert %+v (last_seen_at must not move back)", a)
	}

	// Stale resolve only when last seen strictly before the cutoff.
	if ok, err := s.ResolveStaleAlert(ctx, id, t1, t1.Add(time.Hour)); err != nil || ok {
		t.Fatalf("stale resolve at the cutoff: %v %v", ok, err)
	}
	stale := t1.Add(time.Hour)
	if ok, err := s.ResolveStaleAlert(ctx, id, t1.Add(time.Second), stale); err != nil || !ok {
		t.Fatalf("stale resolve: %v %v", ok, err)
	}
	if ok, err := s.ResolveStaleAlert(ctx, id, stale, stale); err != nil || ok {
		t.Fatalf("stale resolve twice: %v %v", ok, err)
	}
	var resolvedAt, lastSeen time.Time
	if err := d.owner.QueryRow(ctx, `SELECT resolved_at, last_seen_at FROM monitor_alerts WHERE id = $1`, id).Scan(&resolvedAt, &lastSeen); err != nil {
		t.Fatal(err)
	}
	if !resolvedAt.Equal(stale) || !lastSeen.Equal(t1) {
		t.Fatalf("stale alert resolved_at %v last_seen_at %v", resolvedAt, lastSeen)
	}

	// Firing after a resolve opens a new alert; the reported resolve closes it and moves last_seen_at.
	id2, opened, err := s.FireExternal(ctx, b, stale)
	if err != nil || !opened || id2 == id {
		t.Fatalf("fire after resolve: id %d, opened %v, err %v", id2, opened, err)
	}
	if _, ok, err := s.ResolveExternal(ctx, "other_rule", b.Fingerprint, stale); err != nil || ok {
		t.Fatalf("resolve with another rule: %v %v", ok, err)
	}
	end := stale.Add(5 * time.Minute)
	if got, ok, err := s.ResolveExternal(ctx, b.Rule, b.Fingerprint, end); err != nil || !ok || got != id2 {
		t.Fatalf("resolve: id %d, ok %v, err %v", got, ok, err)
	}
	if _, ok, err := s.ResolveExternal(ctx, b.Rule, b.Fingerprint, end); err != nil || ok {
		t.Fatalf("resolve with nothing open: %v %v", ok, err)
	}
	if err := d.owner.QueryRow(ctx, `SELECT resolved_at, last_seen_at FROM monitor_alerts WHERE id = $1`, id2).Scan(&resolvedAt, &lastSeen); err != nil {
		t.Fatal(err)
	}
	if !resolvedAt.Equal(end) || !lastSeen.Equal(end) {
		t.Fatalf("reported resolve: resolved_at %v last_seen_at %v", resolvedAt, lastSeen)
	}

	// A built-in alert is never closed through the external path.
	mustOpen(t, s, monitor.Breach{Fingerprint: monitor.RuleWalletLedgerMismatch, Rule: monitor.RuleWalletLedgerMismatch, Severity: monitor.P1, Summary: "1 wallet"}, t0)
	if _, ok, err := s.ResolveExternal(ctx, monitor.RuleDeadLetter, monitor.RuleWalletLedgerMismatch, end); err != nil || ok {
		t.Fatalf("external resolve closed a built-in alert: %v %v", ok, err)
	}
}

const (
	alertsSecret = "alerts-admin-secret-0123456789abcdef"  //nolint:gosec // test fixture
	eventsSecret = "alerts-events-secret-0123456789abcdef" //nolint:gosec // test fixture
	jwtSecret    = "alerts-jwt-secret-0123456789abcdef01"  //nolint:gosec // test fixture
)

type sentAlerts struct{ opened, resolved []monitor.Alert }

func (s *sentAlerts) Opened(_ context.Context, a monitor.Alert) (monitor.MessageRef, error) {
	s.opened = append(s.opened, a)
	return monitor.MessageRef{}, nil
}

func (s *sentAlerts) Resolved(_ context.Context, a monitor.Alert) error {
	s.resolved = append(s.resolved, a)
	return nil
}

func (s *sentAlerts) Escalate(context.Context, monitor.Alert) error { return nil }

// TestReportedAlertEndToEnd: signed POST /internal/v1/alerts as cmd/api wires it (points_app,
// Postgres nonces), then cmd/monitor's tick on the same rows: one alert, one opening message, kept
// open by the tick, closed by the report, one resolved message.
func TestReportedAlertEndToEnd(t *testing.T) {
	d := setup(t, "pgrepo_external_e2e")
	ctx := context.Background()
	store := pgrepo.New(d.app)
	h := public.NewRouter(public.Deps{
		Alerts: monitor.Ingest{Store: store, Now: time.Now}, Ping: d.app.Ping, Log: slog.New(slog.DiscardHandler),
		Tokens: auth.HS256(jwtSecret), EventsSecret: eventsSecret, AdminSecret: alertsSecret,
		Nonces: pgnonces.New(d.app),
	})
	post := func(body string) (int, map[string]any) {
		t.Helper()
		r := httptest.NewRequest(http.MethodPost, "/internal/v1/alerts", strings.NewReader(body))
		authtest.SignRequest(r, alertsSecret, time.Now().Unix(), []byte(body))
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		var env struct {
			Data  map[string]any `json:"data"`
			Error map[string]any `json:"error"`
		}
		if err := json.Unmarshal(w.Body.Bytes(), &env); err != nil {
			t.Fatal(err)
		}
		if env.Error != nil {
			return w.Code, env.Error
		}
		return w.Code, env.Data
	}
	openRows := func() int {
		t.Helper()
		var n int
		if err := d.owner.QueryRow(ctx, `SELECT count(*) FROM monitor_alerts WHERE rule = 'dead_letter' AND resolved_at IS NULL`).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	sink := &sentAlerts{}
	m := &monitor.Monitor{Settings: monitor.Default, Store: store, Sink: sink, Now: time.Now, Log: slog.New(slog.DiscardHandler)}
	tick := func() {
		t.Helper()
		if err := m.Tick(ctx); err != nil {
			t.Fatal(err)
		}
	}

	firing := `{"rule":"dead_letter","state":"firing","summary":"2 dead-letter items, oldest 1 h 20 min"}`
	if code, data := post(firing); code != 200 || data["outcome"] != "opened" {
		t.Fatalf("first firing: %d %v", code, data)
	}
	tick()
	if code, data := post(firing); code != 200 || data["outcome"] != "updated" {
		t.Fatalf("repeated firing: %d %v", code, data)
	}
	tick()
	if n := openRows(); n != 1 || len(sink.opened) != 1 || sink.opened[0].Severity != monitor.P1 {
		t.Fatalf("after two firings and two ticks: %d open, opened messages %+v", n, sink.opened)
	}
	if code, data := post(`{"rule":"unknown_rule","state":"firing","summary":"s"}`); code != 422 || data["code"] != "UNKNOWN_ALERT_RULE" {
		t.Fatalf("unknown rule: %d %v", code, data)
	}

	if code, data := post(`{"rule":"dead_letter","state":"resolved"}`); code != 200 || data["outcome"] != "resolved" {
		t.Fatalf("resolved: %d %v", code, data)
	}
	tick()
	if n := openRows(); n != 0 || len(sink.resolved) != 1 || strings.Contains(monitor.ResolvedText(sink.resolved[0]), "Not re-sent") {
		t.Fatalf("after resolve: %d open, resolved messages %+v", n, sink.resolved)
	}
	if code, data := post(`{"rule":"dead_letter","state":"resolved"}`); code != 200 || data["outcome"] != "not_open" || data["alert_id"] != nil {
		t.Fatalf("resolved with nothing open: %d %v", code, data)
	}
}
