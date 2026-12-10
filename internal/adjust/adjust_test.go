package adjust_test

import (
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/paperplanehq/tripbuddy-points-service/internal/adjust"
	"github.com/paperplanehq/tripbuddy-points-service/internal/audit"
	"github.com/paperplanehq/tripbuddy-points-service/internal/ledger"
	"github.com/paperplanehq/tripbuddy-points-service/internal/platform/apperr"
)

var at = time.Date(2026, 11, 24, 2, 0, 0, 0, time.UTC)

// world is an in-memory ledger + request store; a failing transaction restores it, like Postgres.
type world struct {
	listed   adjust.Filter // the Filter the last List call got
	requests map[string]adjust.Request
	entries  []ledger.Adjustment
	audits   []audit.Entry
	balance  map[string]int
	seq      int
	cashWorld
}

func newWorld() *world {
	return &world{requests: map[string]adjust.Request{}, balance: map[string]int{}, cashWorld: newCashWorld()}
}

func (w *world) InTx(_ context.Context, fn func(adjust.Tx) error) error {
	reqs, entries, audits, bal := maps.Clone(w.requests), slices.Clone(w.entries), slices.Clone(w.audits), maps.Clone(w.balance)
	cash := w.clone()
	err := fn(w)
	if err != nil {
		w.requests, w.entries, w.audits, w.balance = reqs, entries, audits, bal
		w.cashWorld = cash
	}
	return err
}

func (w *world) Post(_ context.Context, a ledger.Adjustment) (ledger.Entry, error) {
	for _, e := range w.entries {
		if e.ID == a.ID {
			return ledger.Entry{}, ledger.ErrAlreadyApplied
		}
	}
	if w.balance[a.UserID]+a.Amount < 0 {
		return ledger.Entry{}, apperr.New(apperr.Invalid, "INSUFFICIENT_BALANCE", "below 0")
	}
	w.entries = append(w.entries, a)
	w.balance[a.UserID] += a.Amount
	return ledger.Entry{ID: int64(len(w.entries))}, nil
}

func (w *world) Insert(_ context.Context, r adjust.Request) (adjust.Request, error) {
	w.seq++
	r.ID = fmt.Sprintf("adj-%d", w.seq)
	w.requests[r.ID] = r
	return r, nil
}

func (w *world) Lock(_ context.Context, id string) (adjust.Request, bool, error) {
	w.locks = append(w.locks, "request:"+id)
	r, ok := w.requests[id]
	return r, ok, nil
}

func (w *world) Decide(_ context.Context, r adjust.Request) (adjust.Request, error) {
	w.requests[r.ID] = r
	return r, nil
}

func (w *world) Expire(_ context.Context, now time.Time, ttl time.Duration, reason string) ([]adjust.Request, error) {
	var out []adjust.Request
	for id, r := range w.requests {
		if r.Status != adjust.StatusPending || r.RequestedAt.After(now.Add(-ttl)) {
			continue
		}
		at := r.RequestedAt.Add(ttl)
		r.Status, r.DecidedBy, r.DecidedAt, r.DecisionReason = adjust.StatusExpired, adjust.SystemActor, &at, reason
		w.requests[id] = r
		out = append(out, r)
	}
	return out, nil
}

func (w *world) Audit(_ context.Context, e audit.Entry) error {
	w.audits = append(w.audits, e)
	return nil
}

func (w *world) Totals(_ context.Context, userID, requester string, userSince, requesterSince time.Time) (int, int, error) {
	var user, mine int
	for _, r := range w.requests {
		if r.Status != adjust.StatusPending && r.Status != adjust.StatusApproved {
			continue
		}
		if r.UserID == userID && !r.RequestedAt.Before(userSince) {
			user += max(r.Amount, -r.Amount)
		}
		if r.RequestedBy == requester && !r.RequestedAt.Before(requesterSince) {
			mine += max(r.Amount, -r.Amount)
		}
	}
	return user, mine, nil
}

func (w *world) Get(_ context.Context, id string) (adjust.Request, bool, error) {
	r, ok := w.requests[id]
	return r, ok, nil
}

func (w *world) List(_ context.Context, f adjust.Filter) ([]adjust.Request, error) {
	w.listed = f
	var out []adjust.Request
	for _, r := range w.requests {
		if (f.Status == "" || r.Status == f.Status) && (f.Target == "" || r.Target == f.Target) {
			out = append(out, r)
		}
	}
	return out, nil
}

func newSvc(w *world) *adjust.Service {
	return adjust.NewService(w, adjust.Settings{ApprovalThreshold: 1000}, func() time.Time { return at })
}

func code(err error) string {
	if e, ok := apperr.As(err); ok {
		return e.Code
	}
	return fmt.Sprint(err)
}

func TestRequestNeedsReason(t *testing.T) {
	w := newWorld()
	for _, reason := range []string{"   ", "abc"} {
		_, err := newSvc(w).Request(context.Background(), adjust.NewRequest{UserID: "u1", Amount: 10, Reason: reason, RequestedBy: "a"})
		if code(err) != "REASON_REQUIRED" {
			t.Errorf("reason %q: %v", reason, err)
		}
	}
	if len(w.requests) != 0 || len(w.audits) != 0 {
		t.Errorf("rows written: %v %v", w.requests, w.audits)
	}
}

func TestRequestRejectsBadAmount(t *testing.T) {
	_, err := newSvc(newWorld()).Request(context.Background(), adjust.NewRequest{UserID: "u1", Amount: 0, Reason: "event prize", RequestedBy: "a"})
	if code(err) != "VALIDATION_ERROR" {
		t.Errorf("err = %v", err)
	}
}

// Every adjustment names the user it moves points for and the staff member who asked: the audit log
// and the second-person rule both need them.
func TestRequestNeedsUserAndRequester(t *testing.T) {
	w := newWorld()
	for _, n := range []adjust.NewRequest{
		{UserID: "", Amount: 10, Reason: "event prize", RequestedBy: "a"},
		{UserID: "u1", Amount: 10, Reason: "event prize", RequestedBy: ""},
		{UserID: " u1", Amount: 10, Reason: "event prize", RequestedBy: "a"},  // pasted with a space
		{UserID: "u1\n", Amount: 10, Reason: "event prize", RequestedBy: "a"}, // or a newline
		{UserID: strings.Repeat("u", ledger.MaxIDLen+1), Amount: 10, Reason: "event prize", RequestedBy: "a"},
	} {
		if _, err := newSvc(w).Request(context.Background(), n); code(err) != "VALIDATION_ERROR" {
			t.Errorf("%+v: err = %v", n, err)
		}
	}
	if len(w.requests) != 0 || len(w.audits) != 0 || len(w.entries) != 0 {
		t.Errorf("rows written: %v %v %v", w.requests, w.audits, w.entries)
	}
	// The longest id still allowed is accepted.
	if _, err := newSvc(w).Request(context.Background(), adjust.NewRequest{UserID: strings.Repeat("u", ledger.MaxIDLen), Amount: 10, Reason: "event prize", RequestedBy: "a"}); err != nil {
		t.Errorf("%d-byte user_id: %v", ledger.MaxIDLen, err)
	}
}

// Spec §6: one admin is enough up to [1,000] points; only a request that goes above it waits.
func TestSmallAdjustmentAppliesAtOnce(t *testing.T) {
	w := newWorld()
	r, err := newSvc(w).Request(context.Background(), adjust.NewRequest{UserID: "u1", Amount: 1000, Reason: "event prize", RequestedBy: "a"})
	if err != nil {
		t.Fatal(err)
	}
	if r.Status != adjust.StatusApproved || r.NeedsApproval || r.DecidedBy != "a" || r.EntryID == nil {
		t.Errorf("request = %+v", r)
	}
	if w.balance["u1"] != 1000 || len(w.entries) != 1 || w.entries[0].ApprovalID != "" {
		t.Errorf("ledger = %v %+v", w.balance, w.entries)
	}
	if got := actions(w.audits); got != "adjustment.requested,adjustment.approved" {
		t.Errorf("audit = %s", got)
	}
}

func TestLargeAdjustmentWaitsForApprover(t *testing.T) {
	for _, amount := range []int{1001, -1001} {
		w := newWorld()
		w.balance["u1"] = 5000
		r, err := newSvc(w).Request(context.Background(), adjust.NewRequest{UserID: "u1", Amount: amount, Reason: "event prize", RequestedBy: "a"})
		if err != nil {
			t.Fatal(err)
		}
		if r.Status != adjust.StatusPending || !r.NeedsApproval || r.EntryID != nil {
			t.Errorf("amount %d: request = %+v", amount, r)
		}
		if len(w.entries) != 0 || w.balance["u1"] != 5000 {
			t.Errorf("ledger moved: %v", w.entries)
		}
	}
}

// The threshold also applies to the sum per user over a rolling 24 h, by any admins.
func TestUserSumOver24hNeedsApprover(t *testing.T) {
	w := newWorld()
	first, _ := newSvc(w).Request(context.Background(), adjust.NewRequest{UserID: "u1", Amount: 600, Reason: "event prize", RequestedBy: "a"})
	second, err := newSvc(w).Request(context.Background(), adjust.NewRequest{UserID: "u1", Amount: -500, Reason: "duplicate post", RequestedBy: "c"})
	if err != nil {
		t.Fatal(err)
	}
	if first.Status != adjust.StatusApproved || second.Status != adjust.StatusPending {
		t.Errorf("first %s, second %s", first.Status, second.Status)
	}
}

// ...and to the sum per requesting admin per Lao day, across users.
func TestRequesterDailySumNeedsApprover(t *testing.T) {
	w := newWorld()
	_, _ = newSvc(w).Request(context.Background(), adjust.NewRequest{UserID: "u1", Amount: 600, Reason: "event prize", RequestedBy: "a"})
	second, err := newSvc(w).Request(context.Background(), adjust.NewRequest{UserID: "u2", Amount: 600, Reason: "event prize", RequestedBy: "a"})
	if err != nil {
		t.Fatal(err)
	}
	if second.Status != adjust.StatusPending {
		t.Errorf("second = %s", second.Status)
	}
	other, _ := newSvc(w).Request(context.Background(), adjust.NewRequest{UserID: "u3", Amount: 600, Reason: "event prize", RequestedBy: "c"})
	if other.Status != adjust.StatusApproved {
		t.Errorf("another admin's request = %s", other.Status)
	}
}

func TestRejectedRequestsDoNotCount(t *testing.T) {
	w := newWorld()
	big, _ := newSvc(w).Request(context.Background(), adjust.NewRequest{UserID: "u1", Amount: 1500, Reason: "event prize", RequestedBy: "a"})
	if _, err := newSvc(w).Reject(context.Background(), big.ID, "b", "not eligible"); err != nil {
		t.Fatal(err)
	}
	small, _ := newSvc(w).Request(context.Background(), adjust.NewRequest{UserID: "u1", Amount: 500, Reason: "event prize", RequestedBy: "c"})
	if small.Status != adjust.StatusApproved {
		t.Errorf("small after rejected = %s", small.Status)
	}
}

func pending(t *testing.T, w *world) adjust.Request {
	t.Helper()
	r, err := newSvc(w).Request(context.Background(), adjust.NewRequest{UserID: "u1", Amount: 2000, Reason: "event prize", RequestedBy: "staff-a"})
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func TestApproveBySecondPerson(t *testing.T) {
	w := newWorld()
	r := pending(t, w)
	got, err := newSvc(w).Approve(context.Background(), r.ID, "staff-b", "")
	if err != nil {
		t.Fatal(err)
	}
	if got.Status != adjust.StatusApproved || got.DecidedBy != "staff-b" || got.DecidedAt == nil || !got.DecidedAt.Equal(at) || got.EntryID == nil {
		t.Errorf("request = %+v", got)
	}
	if w.balance["u1"] != 2000 || w.entries[0].Reason != "event prize" || w.entries[0].ApprovalID != r.ID {
		t.Errorf("ledger = %v %+v", w.balance, w.entries)
	}
	last := w.audits[len(w.audits)-1]
	if last.Action != "adjustment.approved" || last.Actor != "staff-b" || last.SubjectID != r.ID {
		t.Errorf("audit = %+v", last)
	}
}

func TestApproveBySameStaffRejected(t *testing.T) {
	w := newWorld()
	r := pending(t, w)
	_, err := newSvc(w).Approve(context.Background(), r.ID, "staff-a", "")
	if code(err) != "SAME_APPROVER" {
		t.Fatalf("err = %v", err)
	}
	if len(w.entries) != 0 || w.requests[r.ID].Status != adjust.StatusPending {
		t.Errorf("state changed: %v %+v", w.entries, w.requests[r.ID])
	}
}

// A staff member's own app wallet (claim app_sub) never moves on one person's word, however small.
func TestOwnWalletNeedsASecondPerson(t *testing.T) {
	w := newWorld()
	own := adjust.NewRequest{UserID: "u-self", Amount: 5, Reason: "fix my streak", RequestedBy: "staff-a", RequesterAppUser: "u-self"}
	r, err := newSvc(w).Request(context.Background(), own)
	if err != nil {
		t.Fatal(err)
	}
	if !r.NeedsApproval || r.Status != adjust.StatusPending || len(w.entries) != 0 {
		t.Fatalf("own 5 points applied at once: %+v %v", r, w.entries)
	}
	if row, err := json.Marshal(w.audits[len(w.audits)-1].After); err != nil || !strings.Contains(string(row), `"actor_app_user":"u-self"`) {
		t.Errorf("request audit row = %s %v", row, err)
	}
	if _, err := newSvc(w).Approve(context.Background(), r.ID, "staff-a", "u-self"); code(err) != "SAME_APPROVER" {
		t.Errorf("requester approves own: %v", err)
	}
	if _, err := newSvc(w).Approve(context.Background(), r.ID, "staff-b", "u-self"); code(err) != "SELF_ADJUSTMENT" {
		t.Errorf("wallet owner signed in as another staff account approves: %v", err)
	}
	if len(w.entries) != 0 || w.requests[r.ID].Status != adjust.StatusPending {
		t.Errorf("refused approvals changed state: %v %+v", w.entries, w.requests[r.ID])
	}
	got, err := newSvc(w).Approve(context.Background(), r.ID, "staff-b", "u-other")
	if err != nil || got.Status != adjust.StatusApproved || w.balance["u-self"] != 5 {
		t.Errorf("second person: %+v %v balance %d", got, err, w.balance["u-self"])
	}
	row, err := json.Marshal(w.audits[len(w.audits)-1].After)
	if err != nil || !strings.Contains(string(row), `"actor_app_user":"u-other"`) || !strings.Contains(string(row), `"user_id":"u-self"`) {
		t.Errorf("approval audit row = %s %v", row, err)
	}

	other, err := newSvc(w).Request(context.Background(), adjust.NewRequest{UserID: "u1", Amount: 5, Reason: "fix a streak",
		RequestedBy: "staff-a", RequesterAppUser: "u-self"})
	if err != nil || other.NeedsApproval || other.Status != adjust.StatusApproved {
		t.Errorf("someone else's wallet under the threshold: %+v %v", other, err)
	}

	// Intent 0029's case: the staff sub is itself the wallet's user id (no app_sub needed).
	bySub, err := newSvc(w).Request(context.Background(), adjust.NewRequest{UserID: "staff-c", Amount: 3, Reason: "own credit",
		RequestedBy: "staff-c"})
	if err != nil || !bySub.NeedsApproval || bySub.Status != adjust.StatusPending {
		t.Errorf("own wallet by sub applied at once: %+v %v", bySub, err)
	}
	forC, err := newSvc(w).Request(context.Background(), adjust.NewRequest{UserID: "staff-c", Amount: 2000, Reason: "prize for c",
		RequestedBy: "staff-a"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := newSvc(w).Approve(context.Background(), forC.ID, "staff-c", ""); code(err) != "SELF_ADJUSTMENT" {
		t.Errorf("wallet owner by sub approves: %v", err)
	}
}

func TestApproveIsIdempotent(t *testing.T) {
	w := newWorld()
	r := pending(t, w)
	first, err := newSvc(w).Approve(context.Background(), r.ID, "staff-b", "")
	if err != nil {
		t.Fatal(err)
	}
	again, err := newSvc(w).Approve(context.Background(), r.ID, "staff-b", "")
	if err != nil {
		t.Fatal(err)
	}
	if *again.EntryID != *first.EntryID || len(w.entries) != 1 || w.balance["u1"] != 2000 {
		t.Errorf("second approval moved money: %+v %v", again, w.entries)
	}
}

func TestApproveUnknownOrRejected(t *testing.T) {
	w := newWorld()
	if _, err := newSvc(w).Approve(context.Background(), "nope", "staff-b", ""); code(err) != "NOT_FOUND" {
		t.Errorf("unknown: %v", err)
	}
	r := pending(t, w)
	if _, err := newSvc(w).Reject(context.Background(), r.ID, "staff-b", "not eligible"); err != nil {
		t.Fatal(err)
	}
	if _, err := newSvc(w).Approve(context.Background(), r.ID, "staff-c", ""); code(err) != "ALREADY_DECIDED" {
		t.Errorf("approve after reject: %v", err)
	}
}

func TestRejectNeedsReasonAndPending(t *testing.T) {
	w := newWorld()
	r := pending(t, w)
	if _, err := newSvc(w).Reject(context.Background(), r.ID, "staff-b", "no"); code(err) != "REASON_REQUIRED" {
		t.Errorf("short reason: %v", err)
	}
	got, err := newSvc(w).Reject(context.Background(), r.ID, "staff-b", "not eligible")
	if err != nil || got.Status != adjust.StatusRejected || got.DecisionReason != "not eligible" || got.EntryID != nil {
		t.Fatalf("reject: %+v %v", got, err)
	}
	if _, err := newSvc(w).Reject(context.Background(), r.ID, "staff-b", "not eligible"); code(err) != "ALREADY_DECIDED" {
		t.Errorf("second reject: %v", err)
	}
	if last := w.audits[len(w.audits)-1]; last.Action != "adjustment.rejected" || last.Reason != "not eligible" {
		t.Errorf("audit = %+v", last)
	}
}

// An approved request has moved points; rejecting it afterwards must be refused, not reported as a
// rejection the ledger never reverses.
func TestRejectAfterApproveRefused(t *testing.T) {
	w := newWorld()
	r := pending(t, w)
	if _, err := newSvc(w).Approve(context.Background(), r.ID, "staff-b", ""); err != nil {
		t.Fatal(err)
	}
	audits := len(w.audits)
	if _, err := newSvc(w).Reject(context.Background(), r.ID, "staff-c", "not eligible"); code(err) != "ALREADY_DECIDED" {
		t.Fatalf("reject after approve: %v", err)
	}
	if got := w.requests[r.ID]; got.Status != adjust.StatusApproved || got.DecidedBy != "staff-b" {
		t.Errorf("request changed: %+v", got)
	}
	if len(w.audits) != audits || w.balance["u1"] != 2000 {
		t.Errorf("audit rows %d → %d, balance %d", audits, len(w.audits), w.balance["u1"])
	}
}

func TestApproveDebitBelowZeroKeepsRequestPending(t *testing.T) {
	w := newWorld()
	w.balance["u1"] = 1500
	r, err := newSvc(w).Request(context.Background(), adjust.NewRequest{UserID: "u1", Amount: -1500, Reason: "fraud found", RequestedBy: "staff-a"})
	if err != nil {
		t.Fatal(err)
	}
	w.balance["u1"] = 100 // spent meanwhile
	if _, err := newSvc(w).Approve(context.Background(), r.ID, "staff-b", ""); code(err) != "INSUFFICIENT_BALANCE" {
		t.Fatalf("err = %v", err)
	}
	if w.requests[r.ID].Status != adjust.StatusPending {
		t.Errorf("status = %s", w.requests[r.ID].Status)
	}
}

func actions(es []audit.Entry) string {
	var s []string
	for _, e := range es {
		s = append(s, e.Action)
	}
	return strings.Join(s, ",")
}

// The requester's day is the Lao day: a request at 23:30 and one at 00:30 Vientiane time are on
// different days (the per-user 24 h sum is checked separately, so different users here).
func TestRequesterDayIsLaoDay(t *testing.T) {
	w := newWorld()
	clock := time.Date(2026, 11, 24, 16, 30, 0, 0, time.UTC) // 23:30 in Vientiane
	svc := adjust.NewService(w, adjust.Settings{ApprovalThreshold: 1000}, func() time.Time { return clock })
	_, _ = svc.Request(context.Background(), adjust.NewRequest{UserID: "u1", Amount: 600, Reason: "event prize", RequestedBy: "a"})
	clock = clock.Add(time.Hour) // 00:30 the next Lao day
	r, err := svc.Request(context.Background(), adjust.NewRequest{UserID: "u2", Amount: 600, Reason: "event prize", RequestedBy: "a"})
	if err != nil || r.Status != adjust.StatusApproved {
		t.Fatalf("next Lao day: %+v %v", r, err)
	}
}

// JSON gives 64-bit amounts; the column is int4. Past ±1,000,000 an amount is refused, so it can
// never wrap in int4 or overflow abs() in the threshold sums.
func TestRequestRejectsOutOfRangeAmount(t *testing.T) {
	w := newWorld()
	for _, amount := range []int{1_000_001, -1_000_001} {
		_, err := newSvc(w).Request(context.Background(), adjust.NewRequest{UserID: "u1", Amount: amount, Reason: "event prize", RequestedBy: "a"})
		if code(err) != "VALIDATION_ERROR" {
			t.Errorf("amount %d: err = %v", amount, err)
		}
	}
	if len(w.requests) != 0 {
		t.Errorf("rows written: %v", w.requests)
	}
	if _, err := newSvc(w).Request(context.Background(), adjust.NewRequest{UserID: "u1", Amount: -1_000_000, Reason: "fraud found", RequestedBy: "a"}); code(err) == "VALIDATION_ERROR" {
		t.Errorf("the cap itself refused: %v", err)
	}
}

// svcAt is the service on a clock d after the requests were made.
func svcAt(w *world, d time.Duration) *adjust.Service {
	return adjust.NewService(w, adjust.Settings{ApprovalThreshold: 1000}, func() time.Time { return at.Add(d) })
}

// Spec Appendix A: a request still pending 72 h after requested_at expires at that instant. Any
// decision from then on is refused with ADJUSTMENT_EXPIRED, and the expiry is stored, not rolled
// back with the refusal: status expired, decided by system at requested_at + 72 h, no ledger entry.
func TestDecisionAfterRequestTTLExpiresIt(t *testing.T) {
	decisions := map[string]func(*adjust.Service, string) error{
		"approve by a second person": func(s *adjust.Service, id string) error {
			_, err := s.Approve(context.Background(), id, "staff-b", "")
			return err
		},
		"approve by the requester": func(s *adjust.Service, id string) error {
			_, err := s.Approve(context.Background(), id, "staff-a", "")
			return err
		},
		"reject": func(s *adjust.Service, id string) error {
			_, err := s.Reject(context.Background(), id, "staff-b", "not eligible")
			return err
		},
		"withdraw": func(s *adjust.Service, id string) error {
			_, err := s.Reject(context.Background(), id, "staff-a", "typo in amount")
			return err
		},
	}
	for name, decide := range decisions {
		for _, age := range []time.Duration{adjust.RequestTTL, adjust.RequestTTL + time.Hour, 30 * 24 * time.Hour} {
			w := newWorld()
			r := pending(t, w)
			if err := decide(svcAt(w, age), r.ID); code(err) != "ADJUSTMENT_EXPIRED" {
				t.Fatalf("%s after %s: err = %v", name, age, err)
			}
			got := w.requests[r.ID]
			wantAt := at.Add(adjust.RequestTTL)
			if got.Status != adjust.StatusExpired || got.DecidedBy != adjust.SystemActor || got.DecidedAt == nil || !got.DecidedAt.Equal(wantAt) ||
				got.EntryID != nil || got.DecisionReason != adjust.ExpiredReason {
				t.Errorf("%s after %s: stored %+v", name, age, got)
			}
			last := w.audits[len(w.audits)-1]
			if last.Action != "adjustment.expired" || last.Actor != adjust.SystemActor || !last.At.Equal(at.Add(age)) ||
				last.Before.(adjust.Request).Status != adjust.StatusPending || last.Validate() != nil {
				t.Errorf("%s after %s: audit %+v", name, age, last)
			}
			if len(w.entries) != 0 || w.balance["u1"] != 0 {
				t.Errorf("%s after %s: ledger moved %+v", name, age, w.entries)
			}
			audits := len(w.audits)
			if err := decide(svcAt(w, age), r.ID); code(err) != "ADJUSTMENT_EXPIRED" || len(w.audits) != audits {
				t.Errorf("%s again: err = %v, audit rows %d → %d", name, err, audits, len(w.audits))
			}
		}
	}
}

// One microsecond before the 72 h boundary the request is still open.
func TestDecisionJustBeforeRequestTTL(t *testing.T) {
	w := newWorld()
	r := pending(t, w)
	got, err := svcAt(w, adjust.RequestTTL-time.Microsecond).Approve(context.Background(), r.ID, "staff-b", "")
	if err != nil || got.Status != adjust.StatusApproved || w.balance["u1"] != 2000 {
		t.Fatalf("approve at 72 h - 1 µs: %+v %v", got, err)
	}
}

// List and Get never show a stale request as pending: each read first expires every request past
// 72 h (one audit row each, once), and leaves younger ones alone.
func TestReadsExpireStaleRequests(t *testing.T) {
	reads := map[string]func(*adjust.Service, string) (adjust.Request, error){
		"get": func(s *adjust.Service, id string) (adjust.Request, error) { return s.Get(context.Background(), id) },
		"list": func(s *adjust.Service, id string) (adjust.Request, error) {
			list, err := s.List(context.Background(), adjust.Filter{})
			for _, r := range list {
				if r.ID == id {
					return r, err
				}
			}
			return adjust.Request{}, err
		},
	}
	for name, read := range reads {
		w := newWorld()
		old := pending(t, w)
		young, err := svcAt(w, time.Hour).Request(context.Background(), adjust.NewRequest{UserID: "u2", Amount: 2000, Reason: "event prize", RequestedBy: "staff-a"})
		if err != nil {
			t.Fatal(err)
		}
		svc := svcAt(w, adjust.RequestTTL)
		got, err := read(svc, old.ID)
		if err != nil || got.Status != adjust.StatusExpired || !got.DecidedAt.Equal(at.Add(adjust.RequestTTL)) {
			t.Errorf("%s: old request %+v %v", name, got, err)
		}
		if got, err := read(svc, young.ID); err != nil || got.Status != adjust.StatusPending {
			t.Errorf("%s: request 71 h old %+v %v", name, got, err)
		}
		if got := actions(w.audits); got != "adjustment.requested,adjustment.requested,adjustment.expired" {
			t.Errorf("%s: audit = %s", name, got)
		}
	}
}

// T23 option (a): the requester's Reject of their own request is a withdrawal. It needs a reason,
// writes no ledger entry and is audited as adjustment.withdrawn; it is not SAME_APPROVER.
func TestRequesterRejectIsWithdrawal(t *testing.T) {
	w := newWorld()
	r := pending(t, w)
	got, err := newSvc(w).Reject(context.Background(), r.ID, "staff-a", " typo in amount ")
	if err != nil {
		t.Fatal(err)
	}
	if got.Status != adjust.StatusWithdrawn || got.DecidedBy != "staff-a" || got.DecisionReason != "typo in amount" || got.EntryID != nil ||
		!got.DecidedAt.Equal(at) {
		t.Errorf("withdrawn = %+v", got)
	}
	if last := w.audits[len(w.audits)-1]; last.Action != "adjustment.withdrawn" || last.Actor != "staff-a" || last.Reason != "typo in amount" {
		t.Errorf("audit = %+v", last)
	}
	if len(w.entries) != 0 {
		t.Errorf("ledger moved: %+v", w.entries)
	}
	for _, actor := range []string{"staff-a", "staff-b"} {
		if _, err := newSvc(w).Approve(context.Background(), r.ID, actor, ""); code(err) != "ALREADY_DECIDED" {
			t.Errorf("approve by %s after withdrawal: %v", actor, err)
		}
		if _, err := newSvc(w).Reject(context.Background(), r.ID, actor, "not eligible"); code(err) != "ALREADY_DECIDED" {
			t.Errorf("reject by %s after withdrawal: %v", actor, err)
		}
	}
}

// A request decided by someone else can no longer be withdrawn.
func TestDecidedRequestCannotBeWithdrawn(t *testing.T) {
	for name, decide := range map[string]func(*adjust.Service, string) error{
		"approved": func(s *adjust.Service, id string) error {
			_, err := s.Approve(context.Background(), id, "staff-b", "")
			return err
		},
		"rejected": func(s *adjust.Service, id string) error {
			_, err := s.Reject(context.Background(), id, "staff-b", "not eligible")
			return err
		},
	} {
		w := newWorld()
		r := pending(t, w)
		if err := decide(newSvc(w), r.ID); err != nil {
			t.Fatal(err)
		}
		before := w.requests[r.ID]
		if _, err := newSvc(w).Reject(context.Background(), r.ID, "staff-a", "typo in amount"); code(err) != "ALREADY_DECIDED" {
			t.Errorf("withdraw a %s request: %v", name, err)
		}
		if got := w.requests[r.ID]; got.Status != before.Status || got.DecidedBy != "staff-b" {
			t.Errorf("%s request changed: %+v", name, got)
		}
	}
}

// Rejected, withdrawn and expired requests moved no points, so they leave the threshold sums.
func TestClosedRequestsDoNotCount(t *testing.T) {
	for _, status := range []string{adjust.StatusRejected, adjust.StatusWithdrawn, adjust.StatusExpired} {
		w := newWorld()
		w.requests["closed"] = adjust.Request{ID: "closed", UserID: "u1", Amount: 1500, RequestedBy: "staff-a", RequestedAt: at, NeedsApproval: true, Status: status}
		small, err := newSvc(w).Request(context.Background(), adjust.NewRequest{UserID: "u1", Amount: 500, Reason: "event prize", RequestedBy: "staff-a"})
		if err != nil || small.Status != adjust.StatusApproved {
			t.Errorf("after a %s request: %+v %v", status, small, err)
		}
	}
}

func TestDecisionNeedsApprover(t *testing.T) {
	w := newWorld()
	r := pending(t, w)
	if _, err := newSvc(w).Approve(context.Background(), r.ID, "", ""); code(err) != "VALIDATION_ERROR" {
		t.Errorf("approve: %v", err)
	}
	if _, err := newSvc(w).Reject(context.Background(), r.ID, "", "not eligible"); code(err) != "VALIDATION_ERROR" {
		t.Errorf("reject: %v", err)
	}
}

func TestListLimitDefaultsAndClamps(t *testing.T) {
	for _, c := range []struct{ ask, want int }{
		{0, adjust.DefaultListLimit}, {-1, adjust.DefaultListLimit}, {5, 5},
		{adjust.MaxListLimit, adjust.MaxListLimit}, {adjust.MaxListLimit + 1, adjust.MaxListLimit}, {10_000, adjust.MaxListLimit},
	} {
		w := newWorld()
		if _, err := newSvc(w).List(context.Background(), adjust.Filter{Limit: c.ask}); err != nil {
			t.Fatal(err)
		}
		if w.listed.Limit != c.want {
			t.Errorf("limit %d reached the repo as %d, want %d", c.ask, w.listed.Limit, c.want)
		}
	}
}
