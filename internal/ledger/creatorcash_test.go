package ledger_test

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/paperplanehq/tripbuddy-points-service/internal/earn"
	"github.com/paperplanehq/tripbuddy-points-service/internal/ledger"
	"github.com/paperplanehq/tripbuddy-points-service/internal/platform/apperr"
)

// cashPort stands in for internal/creatorcash's adapter: it records each call and answers with
// outcome, lak or err.
type cashPort struct {
	outcome string
	lak     int64
	err     error
	calls   []cashCall
}

type cashCall struct {
	eventID  string
	received time.Time
	paused   bool
	data     string
}

func (p *cashPort) ApplyViews(_ context.Context, eventID string, receivedAt time.Time, paused bool, data []byte) (string, int64, error) {
	p.calls = append(p.calls, cashCall{eventID: eventID, received: receivedAt, paused: paused, data: string(data)})
	return p.outcome, p.lak, p.err
}

const viewsData = `{"post_id":"p1","user_id":"u1","metric":"reel_views_40s","quantity":412,"earn_day":"2026-11-22","posted_at":"2026-11-20T04:10:00Z","revision":1}`

func viewsEvent(eventID string) (ledger.Event, []byte) {
	raw := fmt.Sprintf(`{"event_id":%q,"type":%q,"occurred_at":%q,"data":%s}`,
		eventID, ledger.EventCreatorViewsQualified, occurred.Format(time.RFC3339), viewsData)
	return ledger.Event{EventID: eventID, Type: ledger.EventCreatorViewsQualified, OccurredAt: occurred, Data: []byte(viewsData)}, []byte(raw)
}

func cashService(repo *memRepo, port *cashPort, sw offSwitches) *ledger.Service {
	repo.cash = port
	return ledger.NewService(repo, sw, earn.Default, func() time.Time { return written })
}

// TestCreatorViewsGoThroughPort: creator.views_qualified reaches the creator cash port inside the
// event transaction with its id, the receipt time, the raw data and creator.earn read before the
// transaction (only that key: the post switches never pause creator cash); the answer carries the
// port's outcome, amount 0 and amount_lak; a replay returns the stored result without the port; no
// point entry or wallet is written.
func TestCreatorViewsGoThroughPort(t *testing.T) {
	for name, tc := range map[string]struct {
		sw     offSwitches
		paused bool
	}{
		"switch on":                  {sw: offSwitches{}, paused: false},
		"creator.earn off":           {sw: offSwitches{ledger.CreatorEarnSwitch: true}, paused: true},
		"post switches do not apply": {sw: offSwitches{"earn.rule.post": true, "earn.category.create": true}, paused: false},
	} {
		t.Run(name, func(t *testing.T) {
			repo, port := newMemRepo(), &cashPort{outcome: "counted", lak: 2060}
			svc := cashService(repo, port, tc.sw)
			ev, raw := viewsEvent("v1")
			res, err := svc.HandleEvent(context.Background(), ev, raw)
			if err != nil {
				t.Fatal(err)
			}
			if res.Outcome != "counted" || res.Amount != 0 || res.AmountLAK == nil || *res.AmountLAK != 2060 || res.RuleKey != "" ||
				res.EntryID != nil || res.ActionDay != "" || res.Duplicate || res.Type != ledger.EventCreatorViewsQualified {
				t.Fatalf("result = %+v", res)
			}
			want := cashCall{eventID: "v1", received: written.UTC(), paused: tc.paused, data: viewsData}
			if len(port.calls) != 1 || port.calls[0] != want {
				t.Fatalf("port calls = %+v, want [%+v]", port.calls, want)
			}
			if len(repo.entries) != 0 || len(repo.wallets) != 0 {
				t.Errorf("entries %d, wallets %d", len(repo.entries), len(repo.wallets))
			}
			again, err := svc.HandleEvent(context.Background(), ev, raw)
			if err != nil || !again.Duplicate || *again.AmountLAK != 2060 || len(port.calls) != 1 {
				t.Errorf("replay = %+v, %v; port calls %d", again, err, len(port.calls))
			}
		})
	}
}

// TestCreatorViewsFailures: a switch read failure stops the event before the transaction; a
// payload the port refuses (422), a port storage failure or a completion failure rolls the event
// back, so a corrected re-send under the same event_id is accepted.
func TestCreatorViewsFailures(t *testing.T) {
	repo, port := newMemRepo(), &cashPort{outcome: "counted"}
	ev, raw := viewsEvent("v1")
	if _, err := cashService(repo, port, offSwitches{failing: true}).HandleEvent(context.Background(), ev, raw); err != errFail || len(port.calls) != 0 { //nolint:errorlint // the fake returns the sentinel itself
		t.Fatalf("switch failure: %v, port calls %d", err, len(port.calls))
	}
	invalid := apperr.Validation("data.metric must be reel_views_40s or photo_clicks_10s")
	for name, tc := range map[string]struct {
		portErr error
		failOn  string
		want    error
	}{
		"invalid payload":      {portErr: invalid, want: invalid},
		"port storage failure": {portErr: errFail, want: errFail},
		"completion failure":   {failOn: "CompleteInboundEvent", want: errFail},
	} {
		t.Run(name, func(t *testing.T) {
			repo, port := newMemRepo(), &cashPort{outcome: "revised", err: tc.portErr}
			repo.failOn = tc.failOn
			svc := cashService(repo, port, offSwitches{})
			if _, err := svc.HandleEvent(context.Background(), ev, raw); err != tc.want { //nolint:errorlint // the fakes return the sentinel itself
				t.Fatalf("err = %v, want %v", err, tc.want)
			}
			if len(repo.events) != 0 {
				t.Fatal("inbound event kept despite the failure")
			}
			port.err, repo.failOn = nil, ""
			if res, err := svc.HandleEvent(context.Background(), ev, raw); err != nil || res.Outcome != "revised" || res.Duplicate {
				t.Errorf("re-send after the failure = %+v, %v", res, err)
			}
		})
	}
}
