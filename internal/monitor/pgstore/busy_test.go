package pgstore_test

import (
	"context"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/paperplanehq/tripbuddy-points-service/internal/monitor"
	"github.com/paperplanehq/tripbuddy-points-service/internal/monitor/notify"
	"github.com/paperplanehq/tripbuddy-points-service/internal/monitor/pgstore"
	"github.com/paperplanehq/tripbuddy-points-service/internal/platform/apperr"
	"github.com/paperplanehq/tripbuddy-points-service/internal/platform/pgutil"
)

// A lock timeout on any store method is apperr.Busy (a 503 at the staff edge), never a raw error.
func TestLockTimeoutIsBusy(t *testing.T) {
	d := setup(t, "pgstore_busy")
	ctx := context.Background()
	cfg, err := pgutil.Monitor.Config(d.appDSN)
	if err != nil {
		t.Fatal(err)
	}
	cfg.ConnConfig.RuntimeParams["lock_timeout"] = "200ms"
	fast, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer fast.Close()
	st := pgstore.New(fast)

	holder, err := d.owner.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = holder.Rollback(ctx) }()
	if _, err := holder.Exec(ctx, `LOCK TABLE monitor_alerts, monitor_state, point_entries, wallets, inbound_events IN ACCESS EXCLUSIVE MODE`); err != nil {
		t.Fatal(err)
	}

	now := time.Now()
	calls := map[string]func() error{
		"Metrics":      func() error { _, err := st.Metrics(ctx, monitor.Default, now); return err },
		"ActiveAlerts": func() error { _, err := st.ActiveAlerts(ctx); return err },
		"OpenAlert": func() error {
			_, err := st.OpenAlert(ctx, monitor.Breach{Fingerprint: "f", Rule: "r", Severity: monitor.P1, Summary: "s"}, now)
			return err
		},
		"TouchAlert":          func() error { return st.TouchAlert(ctx, monitor.Touch{ID: 1, Summary: "s"}, now) },
		"ResolveAlert":        func() error { return st.ResolveAlert(ctx, 1, now) },
		"MarkNotified":        func() error { return st.MarkNotified(ctx, 1, now, monitor.MessageRef{}) },
		"MarkResolveNotified": func() error { return st.MarkResolveNotified(ctx, 1, now) },
		"MarkEscalated":       func() error { return st.MarkEscalated(ctx, 1, now) },
		"AckAlert":            func() error { _, _, err := st.AckAlert(ctx, 1, "me", now); return err },
		"State":               func() error { _, _, err := st.State(ctx, notify.OffsetKey); return err },
		"SetState":            func() error { return st.SetState(ctx, notify.OffsetKey, "1") },
	}
	for name, call := range calls {
		if ae, ok := apperr.As(call()); !ok || ae.Kind != apperr.Busy {
			t.Errorf("%s: want apperr.Busy", name)
		}
	}
}
