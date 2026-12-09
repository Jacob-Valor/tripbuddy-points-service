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

// creatorPort stands in for internal/creator's adapter: it records each call and answers with
// applied or err.
type creatorPort struct {
	applied bool
	err     error
	calls   []creatorCall
}

type creatorCall struct {
	eventID              string
	occurredAt, received time.Time
	data                 string
}

func (p *creatorPort) ApplyEligibility(_ context.Context, eventID string, occurredAt, receivedAt time.Time, data []byte) (bool, error) {
	p.calls = append(p.calls, creatorCall{eventID: eventID, occurredAt: occurredAt, received: receivedAt, data: string(data)})
	return p.applied, p.err
}

const creatorData = `{"user_id":"u1","version":3,"payout_ready":true,"founding_from":null,"founding_until":null,"target":null}`

func creatorEvent(eventID string, at time.Time) (ledger.Event, []byte) {
	raw := fmt.Sprintf(`{"event_id":%q,"type":%q,"occurred_at":%q,"data":%s}`,
		eventID, ledger.EventCreatorEligibilityChanged, at.Format(time.RFC3339), creatorData)
	return ledger.Event{EventID: eventID, Type: ledger.EventCreatorEligibilityChanged, OccurredAt: at, Data: []byte(creatorData)}, []byte(raw)
}

func creatorService(repo *memRepo, port *creatorPort) *ledger.Service {
	repo.creators = port
	return ledger.NewService(repo, offSwitches{}, earn.Default, func() time.Time { return written })
}

// TestCreatorEventGoesThroughPort: creator.eligibility_changed is handed to the creator port inside
// the event transaction with its id, UTC occurred_at, the receipt time and the raw data; the answer
// is applied or stale_version with amount 0 and no rule key, entry or action day; a replay returns
// the stored result without calling the port again; no point entry or wallet is written.
func TestCreatorEventGoesThroughPort(t *testing.T) {
	inLao := occurred.In(time.FixedZone("ICT", 7*3600))
	for _, tc := range []struct {
		applied bool
		want    string
	}{{true, ledger.OutcomeApplied}, {false, ledger.OutcomeStaleVersion}} {
		t.Run(tc.want, func(t *testing.T) {
			repo, port := newMemRepo(), &creatorPort{applied: tc.applied}
			svc := creatorService(repo, port)
			ev, raw := creatorEvent("c1", inLao)
			res, err := svc.HandleEvent(context.Background(), ev, raw)
			if err != nil {
				t.Fatal(err)
			}
			if res.Outcome != tc.want || res.Amount != 0 || res.RuleKey != "" || res.EntryID != nil || res.ActionDay != "" || res.Duplicate ||
				res.Type != ledger.EventCreatorEligibilityChanged || res.EventID != "c1" {
				t.Fatalf("result = %+v", res)
			}
			want := creatorCall{eventID: "c1", occurredAt: occurred.UTC(), received: written.UTC(), data: creatorData}
			if len(port.calls) != 1 || port.calls[0] != want || port.calls[0].occurredAt.Location() != time.UTC {
				t.Fatalf("port calls = %+v, want [%+v]", port.calls, want)
			}
			if _, ok := repo.events["c1"]; !ok || len(repo.entries) != 0 || len(repo.wallets) != 0 {
				t.Errorf("stored: event %v, entries %d, wallets %d", ok, len(repo.entries), len(repo.wallets))
			}

			again, err := svc.HandleEvent(context.Background(), ev, raw)
			if err != nil || !again.Duplicate || again.Outcome != tc.want || len(port.calls) != 1 {
				t.Errorf("replay = %+v, %v; port calls %d", again, err, len(port.calls))
			}
		})
	}
}

// TestCreatorEventPortFailureRollsBack: a payload the port refuses (422) or a storage failure in
// the port or at completion rolls the event transaction back, so a corrected re-send under the same
// event_id is accepted.
func TestCreatorEventPortFailureRollsBack(t *testing.T) {
	invalid := apperr.Validation("data.target.met must equal followers >= followers_target and views_30d >= views_target")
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
			repo, port := newMemRepo(), &creatorPort{applied: true, err: tc.portErr}
			repo.failOn = tc.failOn
			svc := creatorService(repo, port)
			ev, raw := creatorEvent("c1", occurred)
			if _, err := svc.HandleEvent(context.Background(), ev, raw); err != tc.want { //nolint:errorlint // the fakes return the sentinel itself
				t.Fatalf("err = %v, want %v", err, tc.want)
			}
			if len(repo.events) != 0 {
				t.Fatalf("inbound event kept despite the failure")
			}
			port.err, repo.failOn = nil, ""
			if res, err := svc.HandleEvent(context.Background(), ev, raw); err != nil || res.Outcome != ledger.OutcomeApplied || res.Duplicate {
				t.Errorf("re-send after the failure = %+v, %v", res, err)
			}
		})
	}
}

// TestCreatorEventWindowCheckedBeforePort: an occurred_at outside the [5 min] / [7 days] window is
// refused before the transaction, so the port never sees it.
func TestCreatorEventWindowCheckedBeforePort(t *testing.T) {
	for name, at := range map[string]time.Time{
		"too old":   written.Add(-earn.Default.MaxEventAge - time.Minute),
		"in future": written.Add(earn.Default.MaxFutureSkew + time.Minute),
	} {
		t.Run(name, func(t *testing.T) {
			repo, port := newMemRepo(), &creatorPort{applied: true}
			ev, raw := creatorEvent("c1", at)
			_, err := creatorService(repo, port).HandleEvent(context.Background(), ev, raw)
			if be, ok := apperr.As(err); !ok || be.Code != "VALIDATION_ERROR" || len(port.calls) != 0 || len(repo.events) != 0 {
				t.Errorf("err = %v, port calls %d, events %d", err, len(port.calls), len(repo.events))
			}
		})
	}
}
