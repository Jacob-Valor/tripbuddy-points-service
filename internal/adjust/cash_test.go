package adjust_test

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
	"testing"
	"time"

	"github.com/paperplanehq/tripbuddy-points-service/internal/adjust"
	"github.com/paperplanehq/tripbuddy-points-service/internal/creatorcash"
)

// cashWorld is the creator cash and dispute side of world: holds, disputes, creator_earnings rows,
// the rows reconcile lists as unapproved (id → user_id) and the lock log.
type cashWorld struct {
	holds      map[int64]adjust.Hold
	disputes   map[string]adjust.Dispute
	cash       []creatorcash.Correction
	amounts    []int64
	topups     map[string]int64
	pending    bool // a guarantee line is pending
	unapproved map[int64]string
	locks      []string
	dseq       int
}

func newCashWorld() cashWorld {
	return cashWorld{holds: map[int64]adjust.Hold{}, disputes: map[string]adjust.Dispute{}, topups: map[string]int64{}, unapproved: map[int64]string{}}
}

func (c cashWorld) clone() cashWorld {
	c.disputes, c.cash, c.amounts = maps.Clone(c.disputes), slices.Clone(c.cash), slices.Clone(c.amounts)
	return c
}

func (w *world) LockKey(_ context.Context, key string) error {
	w.locks = append(w.locks, key)
	return nil
}

func (w *world) Hold(_ context.Context, id int64) (adjust.Hold, bool, error) {
	h, ok := w.holds[id]
	return h, ok, nil
}

func (w *world) HoldRequest(_ context.Context, holdID int64) (string, error) {
	for _, r := range w.requests {
		if r.HoldID != nil && *r.HoldID == holdID && (r.Status == adjust.StatusPending || r.Status == adjust.StatusApproved) {
			return r.Status, nil
		}
	}
	return "", nil
}

func (w *world) Status(_ context.Context, id string) (string, error) {
	return w.requests[id].Status, nil
}

func (w *world) LockCreator(_ context.Context, userID string, _ time.Time) error {
	w.locks = append(w.locks, "creator:"+userID)
	return nil
}

func (w *world) WriteCash(ctx context.Context, c creatorcash.Correction) (*int64, error) {
	return creatorcash.ApplyCorrection(ctx, cashTx{w}, c)
}

// NeedsCorrection is v_creator_cash_unapproved: a row stays listed until an approved request corrects it.
func (w *world) NeedsCorrection(_ context.Context, entryID int64, userID string) (bool, error) {
	if w.unapproved[entryID] != userID {
		return false, nil
	}
	for _, r := range w.requests {
		if r.Status == adjust.StatusApproved && r.CorrectsEntryID != nil && *r.CorrectsEntryID == entryID {
			return false, nil
		}
	}
	return true, nil
}

type cashTx struct{ w *world }

func (t cashTx) GuaranteeTopup(_ context.Context, userID string, month time.Time) (int64, bool, error) {
	return t.w.topups[userID+month.Format("2006-01")], t.w.pending, nil
}

func (t cashTx) InsertCorrection(_ context.Context, c creatorcash.Correction, amount int64, key string) (int64, error) {
	for _, old := range t.w.cash {
		if creatorcash.CorrectionKey(old) == key {
			return 0, creatorcash.ErrKeyTaken
		}
	}
	t.w.cash, t.w.amounts = append(t.w.cash, c), append(t.w.amounts, amount)
	return int64(len(t.w.cash)), nil
}

func (w *world) InsertDispute(_ context.Context, d adjust.Dispute) (adjust.Dispute, error) {
	for _, o := range w.disputes {
		if o.Status == adjust.DisputeOpen && o.UserID == d.UserID && o.Month.Equal(d.Month) {
			return adjust.Dispute{}, adjust.ErrDisputeOpen
		}
	}
	w.dseq++
	d.ID = fmt.Sprintf("d-%d", w.dseq)
	w.disputes[d.ID] = d
	return d, nil
}

func (w *world) LockDispute(_ context.Context, id string) (adjust.Dispute, bool, error) {
	w.locks = append(w.locks, "dispute:"+id)
	d, ok := w.disputes[id]
	return d, ok, nil
}

func (w *world) LockDisputeByRequest(_ context.Context, requestID string) (adjust.Dispute, bool, error) {
	for _, d := range w.disputes {
		if d.RequestID == requestID {
			w.locks = append(w.locks, "dispute:"+d.ID)
			return d, true, nil
		}
	}
	return adjust.Dispute{}, false, nil
}

func (w *world) AnswerDispute(_ context.Context, d adjust.Dispute) (adjust.Dispute, error) {
	w.disputes[d.ID] = d
	return d, nil
}

func (w *world) LinkDispute(_ context.Context, disputeID, requestID string) error {
	d := w.disputes[disputeID]
	d.RequestID = requestID
	w.disputes[disputeID] = d
	return nil
}

func (w *world) CloseDispute(_ context.Context, d adjust.Dispute) (adjust.Dispute, error) {
	if w.disputes[d.ID].Status != adjust.DisputeOpen {
		return adjust.Dispute{}, fmt.Errorf("dispute %s was not open", d.ID)
	}
	w.disputes[d.ID] = d
	return d, nil
}

func (w *world) GetDispute(_ context.Context, id string) (adjust.Dispute, bool, error) {
	d, ok := w.disputes[id]
	if ok && d.RequestID != "" {
		d.RequestStatus = w.requests[d.RequestID].Status
	}
	return d, ok, nil
}

func (w *world) ListDisputes(_ context.Context, f adjust.DisputeFilter, month *time.Time) ([]adjust.Dispute, error) {
	var out []adjust.Dispute
	for _, id := range slices.Sorted(maps.Keys(w.disputes)) {
		d := w.disputes[id]
		if (f.Status == "" || d.Status == f.Status) && (month == nil || d.Month.Equal(*month)) && (f.UserID == "" || d.UserID == f.UserID) {
			out = append(out, d)
		}
	}
	return out, nil
}

func (w *world) Statement(context.Context, string, time.Time) (adjust.Statement, error) {
	return adjust.Statement{OwedLAK: 7}, nil
}

func (w *world) Trail(_ context.Context, _, id string) ([]adjust.AuditLine, error) {
	var out []adjust.AuditLine
	for _, a := range w.audits {
		if a.SubjectID == id {
			out = append(out, adjust.AuditLine{Actor: a.Actor, Action: a.Action, Reason: a.Reason, At: a.At})
		}
	}
	return out, nil
}

func cashReq(kind string, amount int) adjust.NewRequest {
	return adjust.NewRequest{UserID: "c1", Amount: amount, Reason: "views were miscounted", RequestedBy: "a",
		Target: adjust.TargetCreatorCash, CreatorKind: kind}
}

func TestCreatorCashRequestChecks(t *testing.T) {
	for name, c := range map[string]struct {
		n    adjust.NewRequest
		want string
	}{
		"unknown kind":           {cashReq("bonus", 10), "VALIDATION_ERROR"},
		"unknown target":         {adjust.NewRequest{UserID: "c1", Amount: 1, Reason: "views were miscounted", RequestedBy: "a", Target: "bank"}, "VALIDATION_ERROR"},
		"wallet with a kind":     {adjust.NewRequest{UserID: "c1", Amount: 1, Reason: "views were miscounted", RequestedBy: "a", CreatorKind: "adjustment"}, "VALIDATION_ERROR"},
		"zero":                   {cashReq(adjust.CashAdjustment, 0), "VALIDATION_ERROR"},
		"above the cap":          {cashReq(adjust.CashAdjustment, adjust.MaxCreatorAmount+1), "VALIDATION_ERROR"},
		"below the cap":          {cashReq(adjust.CashAdjustment, -adjust.MaxCreatorAmount-1), "VALIDATION_ERROR"},
		"positive fraud":         {cashReq(adjust.CashFraudDeduction, 10), "VALIDATION_ERROR"},
		"release without hold":   {cashReq(adjust.CashHoldRelease, 0), "VALIDATION_ERROR"},
		"adjustment with a hold": {func() adjust.NewRequest { n := cashReq(adjust.CashAdjustment, 5); n.HoldID = new(int64(1)); return n }(), "VALIDATION_ERROR"},
		"fraud with a dispute":   {func() adjust.NewRequest { n := cashReq(adjust.CashFraudDeduction, -5); n.DisputeID = "d-1"; return n }(), "VALIDATION_ERROR"},
		"cancel with a dispute": {func() adjust.NewRequest {
			n := cashReq(adjust.CashCancelHold, 0)
			n.HoldID, n.DisputeID = new(int64(1)), "d-1"
			return n
		}(), "VALIDATION_ERROR"},
		"wallet naming an entry": {adjust.NewRequest{UserID: "c1", Amount: 1, Reason: "views were miscounted", RequestedBy: "a", CorrectsEntryID: new(int64(7))}, "VALIDATION_ERROR"},
		"release naming an entry": {func() adjust.NewRequest {
			n := cashReq(adjust.CashHoldRelease, 0)
			n.HoldID, n.CorrectsEntryID = new(int64(1)), new(int64(7))
			return n
		}(), "VALIDATION_ERROR"},
		"entry reconcile does not list": {func() adjust.NewRequest {
			n := cashReq(adjust.CashAdjustment, 5)
			n.CorrectsEntryID = new(int64(8))
			return n
		}(), "VALIDATION_ERROR"},
		"another creator's entry": {func() adjust.NewRequest {
			n := cashReq(adjust.CashAdjustment, 5)
			n.CorrectsEntryID = new(int64(9))
			return n
		}(), "VALIDATION_ERROR"},
		"unknown dispute":         {func() adjust.NewRequest { n := cashReq(adjust.CashAdjustment, 5); n.DisputeID = "d-9"; return n }(), "NOT_FOUND"},
		"unknown hold":            {func() adjust.NewRequest { n := cashReq(adjust.CashHoldRelease, 0); n.HoldID = new(int64(9)); return n }(), "VALIDATION_ERROR"},
		"two million is allowed":  {cashReq(adjust.CashAdjustment, adjust.MaxCreatorAmount), ""},
		"fraud negative is fine":  {cashReq(adjust.CashFraudDeduction, -adjust.MaxCreatorAmount), ""},
		"one LAK still waits too": {cashReq(adjust.CashAdjustment, 1), ""},
		"fraud correcting a listed row": {func() adjust.NewRequest {
			n := cashReq(adjust.CashFraudDeduction, -5)
			n.CorrectsEntryID = new(int64(7))
			return n
		}(), ""},
	} {
		t.Run(name, func(t *testing.T) {
			w := newWorld()
			w.unapproved[7], w.unapproved[9] = "c1", "c2"
			w.holds[1] = adjust.Hold{ID: 1, UserID: "c1", AmountLAK: 10}
			r, err := newSvc(w).Request(context.Background(), c.n)
			if c.want != "" {
				if code(err) != c.want {
					t.Fatalf("got %v, want %s", err, c.want)
				}
				return
			}
			if err != nil || r.Status != adjust.StatusPending || !r.NeedsApproval || r.Target != adjust.TargetCreatorCash || len(w.cash) != 0 {
				t.Fatalf("request %+v err %v cash %v", r, err, w.cash)
			}
		})
	}
}

// TestApproveCreatorCash: the creators row is locked before the request, the row is written with
// the request's kind, amount, reason and approver, and a retry returns the request unchanged.
func TestApproveCreatorCash(t *testing.T) {
	ctx := context.Background()
	w := newWorld()
	svc := newSvc(w)
	r, err := svc.Request(ctx, cashReq(adjust.CashFraudDeduction, -300))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Approve(ctx, r.ID, "a", ""); code(err) != "SAME_APPROVER" {
		t.Fatalf("requester approved: %v", err)
	}
	if _, err := svc.Approve(ctx, r.ID, "c1", ""); code(err) != "SELF_ADJUSTMENT" {
		t.Fatalf("creator approved own cash: %v", err)
	}
	if _, err := svc.Approve(ctx, r.ID, "b", "c1"); code(err) != "SELF_ADJUSTMENT" {
		t.Fatalf("creator's staff pass approved own cash: %v", err)
	}
	w.locks = nil
	got, err := svc.Approve(ctx, r.ID, "b", "")
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"creator:c1", "request:" + r.ID}; !slices.Equal(w.locks[:2], want) {
		t.Errorf("lock order %v, want %v first", w.locks, want)
	}
	if got.Status != adjust.StatusApproved || got.CreatorEntryID == nil || got.EntryID != nil || len(w.entries) != 0 {
		t.Fatalf("approved %+v, ledger %v", got, w.entries)
	}
	c := w.cash[0]
	if c.Kind != adjust.CashFraudDeduction || w.amounts[0] != -300 || c.ApprovedBy != "b" || c.Reason != "views were miscounted" || c.RequestID != r.ID {
		t.Errorf("row %+v amount %d", c, w.amounts[0])
	}
	again, err := svc.Approve(ctx, r.ID, "b", "")
	if err != nil || again.Status != adjust.StatusApproved || len(w.cash) != 1 {
		t.Errorf("retry %+v %v, rows %d", again, err, len(w.cash))
	}
	if _, err := svc.Reject(ctx, r.ID, "b", "changed my mind"); code(err) != "ALREADY_DECIDED" {
		t.Errorf("reject after approve: %v", err)
	}
}

func TestApproveCreatorCashKeyTakenWritesNothing(t *testing.T) {
	ctx := context.Background()
	w := newWorld()
	svc := newSvc(w)
	r, _ := svc.Request(ctx, cashReq(adjust.CashAdjustment, 300))
	w.cash = append(w.cash, creatorcash.Correction{RequestID: r.ID, Kind: adjust.CashAdjustment})
	w.amounts = append(w.amounts, 1)
	if _, err := svc.Approve(ctx, r.ID, "b", ""); !errors.Is(err, creatorcash.ErrKeyTaken) {
		t.Fatalf("approve over a taken key: %v", err)
	}
	if got := w.requests[r.ID]; got.Status != adjust.StatusPending || len(w.cash) != 1 {
		t.Errorf("after the money bug: %+v rows %d", got, len(w.cash))
	}
}

func TestHoldRequests(t *testing.T) {
	ctx := context.Background()
	w := newWorld()
	month := time.Date(2026, 10, 1, 0, 0, 0, 0, time.UTC)
	w.holds[1] = adjust.Hold{ID: 1, Month: month, UserID: "c1", AmountLAK: 50_000}
	w.holds[2] = adjust.Hold{ID: 2, Month: month, UserID: "c1", AmountLAK: 80_000}
	svc := newSvc(w)
	release := func(kind string, hold int64, amount int) adjust.NewRequest {
		n := cashReq(kind, amount)
		n.HoldID = &hold
		return n
	}
	for name, c := range map[string]struct {
		n    adjust.NewRequest
		want string
	}{
		"another creator":    {func() adjust.NewRequest { n := release(adjust.CashHoldRelease, 1, 0); n.UserID = "c2"; return n }(), "VALIDATION_ERROR"},
		"part of the hold":   {release(adjust.CashHoldRelease, 1, 10_000), "VALIDATION_ERROR"},
		"negative hold body": {release(adjust.CashCancelHold, 1, -50_000), "VALIDATION_ERROR"},
	} {
		if _, err := svc.Request(ctx, c.n); code(err) != c.want {
			t.Errorf("%s: %v, want %s", name, err, c.want)
		}
	}
	r, err := svc.Request(ctx, release(adjust.CashHoldRelease, 1, 0))
	if err != nil || r.Amount != 50_000 || *r.HoldID != 1 {
		t.Fatalf("release %+v %v", r, err)
	}
	if _, err := svc.Request(ctx, release(adjust.CashCancelHold, 1, 50_000)); code(err) != "HOLD_PENDING" {
		t.Errorf("second request while pending: %v", err)
	}
	// 0044's top-up T = 20,000 for the month nets the release to 30,000.
	w.topups["c1"+"2026-10"] = 20_000
	got, err := svc.Approve(ctx, r.ID, "b", "")
	if err != nil || got.CreatorEntryID == nil || w.amounts[0] != 30_000 || creatorcash.CorrectionKey(w.cash[0]) != "hold_release:1" {
		t.Fatalf("approved %+v %v rows %v", got, err, w.amounts)
	}
	if _, err := svc.Request(ctx, release(adjust.CashCancelHold, 1, 0)); code(err) != "HOLD_DECIDED" {
		t.Errorf("request on a decided hold: %v", err)
	}
	// A cancel writes no row; a pending guarantee line refuses a release and writes nothing.
	c2, err := svc.Request(ctx, release(adjust.CashCancelHold, 2, 0))
	if err != nil {
		t.Fatal(err)
	}
	if got, err := svc.Approve(ctx, c2.ID, "b", ""); err != nil || got.CreatorEntryID != nil || len(w.cash) != 1 {
		t.Errorf("cancel %+v %v rows %d", got, err, len(w.cash))
	}
	w.holds[3] = adjust.Hold{ID: 3, Month: month, UserID: "c1", AmountLAK: 10_000}
	r3, _ := svc.Request(ctx, release(adjust.CashHoldRelease, 3, 0))
	w.pending = true
	if _, err := svc.Approve(ctx, r3.ID, "b", ""); code(err) != "GUARANTEE_PENDING" || w.requests[r3.ID].Status != adjust.StatusPending {
		t.Errorf("pending guarantee: %v %s", err, w.requests[r3.ID].Status)
	}
	// Netted to 0: approved, no row.
	w.pending, w.topups["c1"+"2026-10"] = false, 10_000
	if got, err := svc.Approve(ctx, r3.ID, "b", ""); err != nil || got.CreatorEntryID != nil || len(w.cash) != 1 {
		t.Errorf("netted to 0: %+v %v rows %d", got, err, len(w.cash))
	}
}

func newDispute(user string) adjust.NewDispute {
	return adjust.NewDispute{UserID: user, PeriodMonth: "2026-10", Channel: "whatsapp", ReceivedAt: "2026-11-18T09:00:00+07:00",
		Summary: "my views on 3 October are missing", OpenedBy: "a"}
}

func TestOpenDisputeChecks(t *testing.T) {
	for name, c := range map[string]struct {
		edit func(*adjust.NewDispute)
		want string
	}{
		"current month":        {func(n *adjust.NewDispute) { n.PeriodMonth = "2026-11" }, "VALIDATION_ERROR"},
		"bad month":            {func(n *adjust.NewDispute) { n.PeriodMonth = "2026-10-01" }, "VALIDATION_ERROR"},
		"bad channel":          {func(n *adjust.NewDispute) { n.Channel = "fax" }, "VALIDATION_ERROR"},
		"no offset":            {func(n *adjust.NewDispute) { n.ReceivedAt = "2026-11-18T09:00:00" }, "VALIDATION_ERROR"},
		"future":               {func(n *adjust.NewDispute) { n.ReceivedAt = "2026-11-24T10:00:00+07:00" }, "VALIDATION_ERROR"},
		"before the month end": {func(n *adjust.NewDispute) { n.ReceivedAt = "2026-10-31T23:59:00+07:00" }, "VALIDATION_ERROR"},
		"short summary":        {func(n *adjust.NewDispute) { n.Summary = "  abc  " }, "VALIDATION_ERROR"},
		"long summary":         {func(n *adjust.NewDispute) { n.Summary = string(make([]rune, 1001)) }, "VALIDATION_ERROR"},
		"negative claim":       {func(n *adjust.NewDispute) { n.ClaimedLAK = new(int64(-1)) }, "VALIDATION_ERROR"},
		"spaced user":          {func(n *adjust.NewDispute) { n.UserID = " c1" }, "VALIDATION_ERROR"},
		"first instant of M+1": {func(n *adjust.NewDispute) { n.ReceivedAt = "2026-11-01T00:00:00+07:00" }, ""},
		"zero claim":           {func(n *adjust.NewDispute) { n.ClaimedLAK = new(int64(0)) }, ""},
	} {
		t.Run(name, func(t *testing.T) {
			n := newDispute("c1")
			c.edit(&n)
			_, err := newSvc(newWorld()).OpenDispute(context.Background(), n)
			if (c.want == "" && err != nil) || (c.want != "" && code(err) != c.want) {
				t.Fatalf("got %v, want %q", err, c.want)
			}
		})
	}
}

// TestDisputeLifecycle: open, a second open refused, answered twice, a correction, no-change refused
// while it is pending, approval corrects the dispute with pay_by, closed is final.
func TestDisputeLifecycle(t *testing.T) {
	ctx := context.Background()
	w := newWorld()
	svc := newSvc(w)
	d, err := svc.OpenDispute(ctx, newDispute("c1"))
	if err != nil || d.Status != adjust.DisputeOpen || d.PeriodMonth != "2026-10" || d.Late || !d.Overdue {
		t.Fatalf("open %+v %v", d, err)
	}
	if _, err := svc.OpenDispute(ctx, newDispute("c1")); code(err) != "DISPUTE_OPEN" {
		t.Errorf("second open dispute: %v", err)
	}
	a1, err := svc.AnswerDispute(ctx, d.ID, "a")
	// Answered: the first answer was late (19 Nov), but the dispute is no longer overdue.
	if err != nil || a1.AnsweredAt == nil || a1.FirstAnswerAt == nil || a1.Overdue {
		t.Fatalf("answer %+v %v", a1, err)
	}
	audits := len(w.audits)
	if a2, err := svc.AnswerDispute(ctx, d.ID, "b"); err != nil || a2.AnsweredBy != "a" || len(w.audits) != audits {
		t.Errorf("second answer changed it: %+v %v", a2, err)
	}
	n := cashReq(adjust.CashAdjustment, 120_000)
	n.DisputeID = d.ID
	other := n
	other.UserID = "c2"
	if _, err := svc.Request(ctx, other); code(err) != "VALIDATION_ERROR" {
		t.Errorf("correction for another creator: %v", err)
	}
	r, err := svc.Request(ctx, n)
	if err != nil || r.DisputeID != d.ID || w.disputes[d.ID].RequestID != r.ID {
		t.Fatalf("correction %+v %v", r, err)
	}
	if _, err := svc.Request(ctx, n); code(err) != "CORRECTION_PENDING" {
		t.Errorf("second correction: %v", err)
	}
	if _, err := svc.NoChange(ctx, d.ID, "a", "statement is right"); code(err) != "CORRECTION_PENDING" {
		t.Errorf("no change while pending: %v", err)
	}
	if _, err := svc.Approve(ctx, r.ID, "b", ""); err != nil {
		t.Fatal(err)
	}
	det, err := svc.DisputeDetail(ctx, d.ID)
	if err != nil || det.Status != adjust.DisputeCorrected || det.ResolvedBy != "b" || det.DecisionReason != "views were miscounted" ||
		det.PayBy == nil || det.Request == nil || det.Request.Status != adjust.StatusApproved || det.Statement.OwedLAK != 7 {
		t.Fatalf("detail %+v %v", det, err)
	}
	if want := []string{"creator_dispute.opened", "creator_dispute.answered", "creator_dispute.corrected"}; !slices.Equal(trailActions(det.Audit), want) {
		t.Errorf("trail %v, want %v", trailActions(det.Audit), want)
	}
	// 2026-11-24 (Tue) + 2 working days = Thu 26th 18:00 Lao, later than the end of 25 November.
	if want := time.Date(2026, 11, 26, 11, 0, 0, 0, time.UTC); !det.PayBy.Equal(want) {
		t.Errorf("pay_by %v, want %v", det.PayBy, want)
	}
	if _, err := svc.AnswerDispute(ctx, d.ID, "a"); code(err) != "DISPUTE_CLOSED" {
		t.Errorf("answer closed: %v", err)
	}
	if _, err := svc.NoChange(ctx, d.ID, "a", "statement is right"); code(err) != "DISPUTE_CLOSED" {
		t.Errorf("no change on closed: %v", err)
	}
	if _, err := svc.Request(ctx, n); code(err) != "DISPUTE_CLOSED" {
		t.Errorf("correction on closed: %v", err)
	}
	if _, err := svc.DisputeDetail(ctx, "nope"); code(err) != "NOT_FOUND" {
		t.Errorf("unknown dispute: %v", err)
	}
}

// TestRejectedCorrectionReopensTheDispute: a rejected correction leaves the dispute open; it closes
// with no change.
func TestRejectedCorrectionReopensTheDispute(t *testing.T) {
	ctx := context.Background()
	w := newWorld()
	svc := newSvc(w)
	d, _ := svc.OpenDispute(ctx, newDispute("c1"))
	n := cashReq(adjust.CashAdjustment, -5_000)
	n.DisputeID = d.ID
	r, _ := svc.Request(ctx, n)
	if _, err := svc.Reject(ctx, r.ID, "b", "the statement is right"); err != nil {
		t.Fatal(err)
	}
	if got, _ := svc.DisputeDetail(ctx, d.ID); got.Status != adjust.DisputeOpen || got.RequestStatus != adjust.StatusRejected {
		t.Fatalf("after reject %+v", got.Dispute)
	}
	if _, err := svc.NoChange(ctx, d.ID, "a", "abc"); code(err) != "REASON_REQUIRED" {
		t.Errorf("short reason: %v", err)
	}
	got, err := svc.NoChange(ctx, d.ID, "a", "the statement is right")
	if err != nil || got.Status != adjust.DisputeNoChange || got.FirstAnswerAt == nil || got.PayBy != nil {
		t.Fatalf("no change %+v %v", got, err)
	}
	if _, err := svc.OpenDispute(ctx, newDispute("c1")); err != nil {
		t.Errorf("new dispute after the closed one: %v", err)
	}
}

func TestDisputeListFilters(t *testing.T) {
	ctx := context.Background()
	w := newWorld()
	svc := newSvc(w)
	old := newDispute("c1")
	old.PeriodMonth, old.ReceivedAt = "2026-09", "2026-10-02T09:00:00+07:00" // first answer due 5 Oct: overdue
	if _, err := svc.OpenDispute(ctx, old); err != nil {
		t.Fatal(err)
	}
	answered, err := svc.OpenDispute(ctx, newDispute("c2"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.AnswerDispute(ctx, answered.ID, "a"); err != nil {
		t.Fatal(err)
	}
	all, err := svc.Disputes(ctx, adjust.DisputeFilter{})
	if err != nil || len(all) != 2 {
		t.Fatalf("list %v %v", all, err)
	}
	over, err := svc.Disputes(ctx, adjust.DisputeFilter{Overdue: true})
	if err != nil || len(over) != 1 || over[0].UserID != "c1" {
		t.Errorf("overdue %v %v", over, err)
	}
	if got, _ := svc.Disputes(ctx, adjust.DisputeFilter{Overdue: true, Status: adjust.DisputeCorrected}); len(got) != 0 {
		t.Errorf("overdue corrected %v", got)
	}
	if got, _ := svc.Disputes(ctx, adjust.DisputeFilter{PeriodMonth: "2026-10"}); len(got) != 1 || got[0].UserID != "c2" {
		t.Errorf("by month %v", got)
	}
	if got, _ := svc.Disputes(ctx, adjust.DisputeFilter{Limit: 1}); len(got) != 1 {
		t.Errorf("limit %v", got)
	}
	for _, f := range []adjust.DisputeFilter{{Status: "closed"}, {PeriodMonth: "10/2026"}} {
		if _, err := svc.Disputes(ctx, f); code(err) != "VALIDATION_ERROR" {
			t.Errorf("%+v: %v", f, err)
		}
	}
	if _, err := svc.List(ctx, adjust.Filter{Target: "bank"}); code(err) != "VALIDATION_ERROR" {
		t.Errorf("bad target: %v", err)
	}
}

func trailActions(lines []adjust.AuditLine) []string {
	out := make([]string, 0, len(lines))
	for _, l := range lines {
		out = append(out, l.Action)
	}
	return out
}

func lao(s string) time.Time {
	t, err := time.Parse("2006-01-02 15:04", s)
	if err != nil {
		panic(err)
	}
	return time.Date(t.Year(), t.Month(), t.Day(), t.Hour(), t.Minute(), 0, 0, time.FixedZone("ICT", 7*3600)).UTC()
}

// TestDisputeClock: the Lao calendar of req. 3 (October 2026 dispute; 20 Nov is a Friday).
func TestDisputeClock(t *testing.T) {
	oct := time.Date(2026, 10, 1, 0, 0, 0, 0, time.UTC)
	for _, c := range []struct {
		received             string
		late                 bool
		firstAnswer, resolve string
	}{
		{"2026-11-18 09:00", false, "2026-11-19 18:00", "2026-11-25 00:00"},
		{"2026-11-20 23:59", false, "2026-11-23 18:00", "2026-11-25 00:00"}, // Friday → Monday
		{"2026-11-21 00:00", true, "2026-11-23 18:00", "2026-12-25 00:00"},  // Saturday, late
		{"2026-12-03 10:00", true, "2026-12-04 18:00", "2027-01-25 00:00"},
	} {
		r := lao(c.received)
		if got := adjust.Late(oct, r); got != c.late {
			t.Errorf("%s late %v", c.received, got)
		}
		if got := adjust.FirstAnswerDue(r); !got.Equal(lao(c.firstAnswer)) {
			t.Errorf("%s first answer due %v", c.received, got)
		}
		if got := adjust.ResolveDue(oct, r); !got.Equal(lao(c.resolve)) {
			t.Errorf("%s resolve due %v", c.received, got)
		}
	}
	for _, c := range []struct{ approved, want string }{
		{"2026-11-10 10:00", "2026-11-26 00:00"}, // the end of the 25th is later
		{"2026-11-24 10:00", "2026-11-26 18:00"}, // Tue + 2 working days
		{"2026-11-27 10:00", "2026-12-01 18:00"}, // Fri → Tue
	} {
		if got := adjust.PayBy(oct, lao(c.approved)); !got.Equal(lao(c.want)) {
			t.Errorf("approved %s: pay_by %v, want %s", c.approved, got, c.want)
		}
	}
}

func TestHoldRequestTTLIsTheAdjustmentTTL(t *testing.T) {
	if creatorcash.HoldRequestTTL != adjust.RequestTTL {
		t.Fatalf("creatorcash.HoldRequestTTL %v, adjust.RequestTTL %v", creatorcash.HoldRequestTTL, adjust.RequestTTL)
	}
}
