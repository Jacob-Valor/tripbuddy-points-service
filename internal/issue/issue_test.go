package issue_test

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"strings"
	"testing"
	"time"

	"github.com/paperplanehq/tripbuddy-points-service/internal/audit"
	"github.com/paperplanehq/tripbuddy-points-service/internal/issue"
	"github.com/paperplanehq/tripbuddy-points-service/internal/ledger"
	"github.com/paperplanehq/tripbuddy-points-service/internal/platform/apperr"
)

// mem is an in-memory issue.Repo. A transaction works on a copy that is kept only when fn succeeds,
// as Postgres would roll it back.
type mem struct {
	reqs     map[string]issue.Request
	balances map[string]int
	audits   []audit.Entry
	sponsors map[string]bool
	camps    map[string]issue.Campaign
	seq      int
}

func newMem() *mem {
	return &mem{reqs: map[string]issue.Request{}, balances: map[string]int{}, sponsors: map[string]bool{}, camps: map[string]issue.Campaign{}}
}

func (m *mem) Get(_ context.Context, id string) (issue.Request, bool, error) {
	r, ok := m.reqs[id]
	return r, ok, nil
}

func (m *mem) List(_ context.Context, f issue.Filter) ([]issue.Request, error) {
	var out []issue.Request
	for _, r := range m.reqs {
		if (f.Status == "" || r.Status == f.Status) && len(out) < f.Limit {
			out = append(out, r)
		}
	}
	return out, nil
}

func (m *mem) Accounts(context.Context) ([]issue.Account, error) {
	var out []issue.Account
	for id, b := range m.balances {
		out = append(out, issue.Account{ID: id, Balance: int64(b)})
	}
	return out, nil
}

func (m *mem) Account(_ context.Context, id string) (issue.AccountDetail, bool, error) {
	b, ok := m.balances[id]
	if !ok {
		return issue.AccountDetail{}, false, nil
	}
	slices := make([]int64, ledger.Slices)
	slices[0] = int64(b)
	return issue.AccountDetail{Account: issue.Account{ID: id, Balance: int64(b)}, Slices: slices}, true, nil
}

func (m *mem) Campaign(_ context.Context, id string) (issue.CampaignDetail, bool, error) {
	c, ok := m.camps[id]
	if !ok {
		return issue.CampaignDetail{}, false, nil
	}
	out := issue.CampaignDetail{Campaign: c, Summary: issue.CampaignSummary{Refused: map[string]int{}}, SponsorBalance: int64(m.balances[c.SponsorAccount])}
	for _, rid := range c.RefundIDs {
		out.Refunds = append(out.Refunds, m.reqs[rid])
	}
	return out, true, nil
}

func (m *mem) Campaigns(_ context.Context, status string, limit int) ([]issue.Campaign, error) {
	var out []issue.Campaign
	for _, c := range m.camps {
		if (status == "" || c.Status == status) && len(out) < limit {
			out = append(out, c)
		}
	}
	return out, nil
}

func (m *mem) InTx(_ context.Context, fn func(issue.Tx) error) error {
	t := &memTx{m: newMem()}
	t.m.audits, t.m.seq = append([]audit.Entry(nil), m.audits...), m.seq
	maps.Copy(t.m.camps, m.camps)
	for k, v := range m.reqs {
		t.m.reqs[k] = v
	}
	for k, v := range m.balances {
		t.m.balances[k] = v
	}
	for k, v := range m.sponsors {
		t.m.sponsors[k] = v
	}
	if err := fn(t); err != nil {
		return err
	}
	*m = *t.m
	return nil
}

type memTx struct{ m *mem }

func (t *memTx) EnsureSponsorAccount(_ context.Context, id string) error {
	t.m.sponsors[id] = true
	return nil
}

func (t *memTx) Insert(_ context.Context, r issue.Request) (issue.Request, error) {
	if strings.HasPrefix(r.AccountID, "sponsor:") && !t.m.sponsors[r.AccountID] { // the FK on point_accounts
		return issue.Request{}, issue.ErrUnknownAccount
	}
	t.m.seq++
	r.ID = fmt.Sprintf("r%d", t.m.seq)
	t.m.reqs[r.ID] = r
	return r, nil
}

func (t *memTx) Lock(_ context.Context, id string) (issue.Request, bool, error) {
	r, ok := t.m.reqs[id]
	return r, ok, nil
}

func (t *memTx) Decide(_ context.Context, r issue.Request) (issue.Request, error) {
	if t.m.reqs[r.ID].Status != issue.StatusPending {
		return issue.Request{}, errors.New("not pending")
	}
	t.m.reqs[r.ID] = r
	return r, nil
}

func (t *memTx) Expire(_ context.Context, now time.Time, ttl time.Duration, reason string) ([]issue.Request, error) {
	var out []issue.Request
	for id, r := range t.m.reqs {
		if r.Status == issue.StatusPending && !r.CreatedAt.After(now.Add(-ttl)) {
			at := r.CreatedAt.Add(ttl)
			r.Status, r.DecidedBy, r.DecidedAt, r.DecisionReason = issue.StatusExpired, issue.SystemActor, &at, reason
			t.m.reqs[id] = r
			out = append(out, r)
		}
	}
	return out, nil
}

func (t *memTx) Audit(_ context.Context, e audit.Entry) error {
	if err := e.Validate(); err != nil {
		return err
	}
	t.m.audits = append(t.m.audits, e)
	return nil
}

func (t *memTx) Credit(_ context.Context, account string, amount int) error {
	t.m.balances[account] += amount
	return nil
}

func (t *memTx) Debit(_ context.Context, account string, amount int) (bool, error) {
	if t.m.balances[account] < amount {
		return false, nil
	}
	t.m.balances[account] -= amount
	return true, nil
}

func (t *memTx) InsertCampaign(_ context.Context, c issue.Campaign) (issue.Campaign, error) {
	for _, x := range t.m.camps {
		if x.SponsorAccount == c.SponsorAccount && x.Status == issue.CampaignActive {
			return issue.Campaign{}, issue.ErrCampaignRunning
		}
	}
	t.m.seq++
	c.ID = fmt.Sprintf("c%d", t.m.seq)
	t.m.camps[c.ID] = c
	return c, nil
}

func (t *memTx) LockCampaign(_ context.Context, id string) (issue.Campaign, bool, error) {
	c, ok := t.m.camps[id]
	return c, ok, nil
}

func (t *memTx) EndCampaign(_ context.Context, c issue.Campaign) (issue.Campaign, error) {
	t.m.camps[c.ID] = c
	return c, nil
}

func (t *memTx) Balance(_ context.Context, account string) (int, error) {
	return t.m.balances[account], nil
}

func (t *memTx) AddCampaignRefund(_ context.Context, campaignID, issueID string) error {
	c := t.m.camps[campaignID]
	c.RefundIDs = append(c.RefundIDs, issueID)
	t.m.camps[campaignID] = c
	return nil
}

func (t *memTx) PendingRefund(_ context.Context, account string) (bool, error) {
	for _, r := range t.m.reqs {
		if r.AccountID == account && r.Kind == issue.KindRefund && r.Status == issue.StatusPending {
			return true, nil
		}
	}
	return false, nil
}

var at = time.Date(2026, 12, 8, 3, 0, 0, 0, time.UTC)

func svc(m *mem, now *time.Time) *issue.Service {
	return issue.NewService(m, func() time.Time { return *now })
}

func code(err error) string {
	if e, ok := apperr.As(err); ok {
		return e.Code
	}
	return ""
}

func TestPrepare(t *testing.T) {
	const why = "December budget"
	cases := []struct {
		name     string
		n        issue.NewRequest
		amount   int
		from     string
		lak      int64
		rejected bool
	}{
		{name: "budget issue", n: issue.NewRequest{Kind: issue.KindIssue, AccountID: "budget:content", Amount: 10_000}, amount: 10_000},
		{name: "reserve issue", n: issue.NewRequest{Kind: issue.KindIssue, AccountID: "budget:reserve", Amount: 5}, amount: 5},
		{name: "sponsor purchase pays 12 LAK a point", n: issue.NewRequest{Kind: issue.KindIssue, AccountID: "sponsor:s_cola", Amount: 1000}, amount: 1000, lak: 12_000},
		{name: "sponsor refund is negative", n: issue.NewRequest{Kind: issue.KindRefund, AccountID: "sponsor:s_cola", Amount: 960}, amount: -960, lak: 11_520},
		{name: "top-up takes from the reserve", n: issue.NewRequest{Kind: issue.KindReserveTopup, AccountID: "budget:habit", Amount: 50}, amount: 50, from: "budget:reserve"},
		{name: "top-up naming the reserve", n: issue.NewRequest{Kind: issue.KindReserveTopup, AccountID: "budget:habit", FromAccount: "budget:reserve", Amount: 50}, amount: 50, from: "budget:reserve"},
		{name: "reclass between budgets", n: issue.NewRequest{Kind: issue.KindReclass, AccountID: "budget:system", FromAccount: "budget:content", Amount: 70}, amount: 70, from: "budget:content"},
		{name: "reclass back to the reserve", n: issue.NewRequest{Kind: issue.KindReclass, AccountID: "budget:reserve", FromAccount: "budget:games", Amount: 7}, amount: 7, from: "budget:games"},
		{name: "unknown budget", n: issue.NewRequest{Kind: issue.KindIssue, AccountID: "budget:grow", Amount: 1}, rejected: true},
		{name: "issue to a user", n: issue.NewRequest{Kind: issue.KindIssue, AccountID: "user:noy:tripbuddy", Amount: 1}, rejected: true},
		{name: "issue to an end account", n: issue.NewRequest{Kind: issue.KindIssue, AccountID: "end:redeemed", Amount: 1}, rejected: true},
		{name: "issue with a source", n: issue.NewRequest{Kind: issue.KindIssue, AccountID: "budget:content", FromAccount: "budget:reserve", Amount: 1}, rejected: true},
		{name: "refund of a budget", n: issue.NewRequest{Kind: issue.KindRefund, AccountID: "budget:content", Amount: 1}, rejected: true},
		{name: "top-up of the reserve", n: issue.NewRequest{Kind: issue.KindReserveTopup, AccountID: "budget:reserve", Amount: 1}, rejected: true},
		{name: "top-up from a budget", n: issue.NewRequest{Kind: issue.KindReserveTopup, AccountID: "budget:habit", FromAccount: "budget:content", Amount: 1}, rejected: true},
		{name: "reclass from the reserve", n: issue.NewRequest{Kind: issue.KindReclass, AccountID: "budget:habit", FromAccount: "budget:reserve", Amount: 1}, rejected: true},
		{name: "reclass to itself", n: issue.NewRequest{Kind: issue.KindReclass, AccountID: "budget:habit", FromAccount: "budget:habit", Amount: 1}, rejected: true},
		{name: "reclass to a sponsor", n: issue.NewRequest{Kind: issue.KindReclass, AccountID: "sponsor:s_cola", FromAccount: "budget:habit", Amount: 1}, rejected: true},
		{name: "zero", n: issue.NewRequest{Kind: issue.KindIssue, AccountID: "budget:content"}, rejected: true},
		{name: "negative", n: issue.NewRequest{Kind: issue.KindRefund, AccountID: "sponsor:s_cola", Amount: -5}, rejected: true},
		{name: "too large", n: issue.NewRequest{Kind: issue.KindIssue, AccountID: "budget:content", Amount: issue.MaxAmount + 1}, rejected: true},
		{name: "unknown kind", n: issue.NewRequest{Kind: "mint", AccountID: "budget:content", Amount: 1}, rejected: true},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			c.n.Reason, c.n.RequestedBy = why, "finance_a"
			r, err := issue.Prepare(c.n)
			if c.rejected {
				if code(err) != "VALIDATION_ERROR" {
					t.Fatalf("err = %v, want VALIDATION_ERROR", err)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if r.Amount != c.amount || r.FromAccount != c.from || r.LAKPaid != c.lak || r.Status != issue.StatusPending {
				t.Errorf("got %+v", r)
			}
		})
	}
	if _, err := issue.Prepare(issue.NewRequest{Kind: issue.KindIssue, AccountID: "budget:content", Amount: 1, Reason: "x", RequestedBy: "a"}); code(err) != audit.CodeReasonRequired {
		t.Errorf("short reason: %v", err)
	}
	if _, err := issue.Prepare(issue.NewRequest{Kind: issue.KindIssue, AccountID: "budget:content", Amount: 1, Reason: why}); code(err) != "VALIDATION_ERROR" {
		t.Errorf("no requester: %v", err)
	}
}

func TestApprovalByTheRequesterIsRefused(t *testing.T) {
	m, now := newMem(), at
	s := svc(m, &now)
	ctx := context.Background()
	r, err := s.Request(ctx, issue.NewRequest{Kind: issue.KindIssue, AccountID: "budget:content", Amount: 10_000, Reason: "December budget", RequestedBy: "finance_a"})
	if err != nil {
		t.Fatal(err)
	}
	if m.balances["budget:content"] != 0 {
		t.Fatal("a request moved points before approval")
	}
	if _, err := s.Approve(ctx, r.ID, "finance_a"); code(err) != "SAME_APPROVER" {
		t.Fatalf("requester approval: %v", err)
	}
	if m.balances["budget:content"] != 0 || m.reqs[r.ID].Status != issue.StatusPending {
		t.Fatalf("refused approval changed state: %v %+v", m.balances, m.reqs[r.ID])
	}
	got, err := s.Approve(ctx, r.ID, "staff_b")
	if err != nil || got.Status != issue.StatusApproved || got.DecidedBy != "staff_b" {
		t.Fatalf("approve: %+v %v", got, err)
	}
	again, err := s.Approve(ctx, r.ID, "staff_c")
	if err != nil || again.DecidedBy != "staff_b" {
		t.Fatalf("retry: %+v %v", again, err)
	}
	if m.balances["budget:content"] != 10_000 {
		t.Errorf("balance = %d, want 10000 once", m.balances["budget:content"])
	}
	if len(m.audits) != 2 || m.audits[1].Action != "issue.approved" {
		t.Errorf("audits = %+v", m.audits)
	}
}

func TestMovesNeverGoBelowZero(t *testing.T) {
	m, now := newMem(), at
	s := svc(m, &now)
	ctx := context.Background()
	req := func(n issue.NewRequest) issue.Request {
		t.Helper()
		n.Reason, n.RequestedBy = "Finance plan", "finance_a"
		r, err := s.Request(ctx, n)
		if err != nil {
			t.Fatal(err)
		}
		return r
	}
	m.balances["budget:reserve"], m.balances["sponsor:s_cola"] = 100, 40
	m.sponsors["sponsor:s_cola"] = true
	topup := req(issue.NewRequest{Kind: issue.KindReserveTopup, AccountID: "budget:habit", Amount: 101})
	refund := req(issue.NewRequest{Kind: issue.KindRefund, AccountID: "sponsor:s_cola", Amount: 41})
	for _, id := range []string{topup.ID, refund.ID} {
		if _, err := s.Approve(ctx, id, "staff_b"); code(err) != "INSUFFICIENT_BALANCE" {
			t.Fatalf("approve %s: %v", id, err)
		}
		if m.reqs[id].Status != issue.StatusPending {
			t.Errorf("%s left %s", id, m.reqs[id].Status)
		}
	}
	if m.balances["budget:reserve"] != 100 || m.balances["sponsor:s_cola"] != 40 || m.balances["budget:habit"] != 0 {
		t.Fatalf("a refused move changed balances: %v", m.balances)
	}
	ok := req(issue.NewRequest{Kind: issue.KindReserveTopup, AccountID: "budget:habit", Amount: 100})
	if _, err := s.Approve(ctx, ok.ID, "staff_b"); err != nil {
		t.Fatal(err)
	}
	re := req(issue.NewRequest{Kind: issue.KindReclass, AccountID: "budget:content", FromAccount: "budget:habit", Amount: 30})
	if _, err := s.Approve(ctx, re.ID, "staff_b"); err != nil {
		t.Fatal(err)
	}
	if m.balances["budget:reserve"] != 0 || m.balances["budget:habit"] != 70 || m.balances["budget:content"] != 30 {
		t.Errorf("balances = %v", m.balances)
	}
}

func TestDeltasAreInAccountOrderAndAddUp(t *testing.T) {
	d := issue.Deltas(issue.Request{Kind: issue.KindReclass, AccountID: "budget:content", FromAccount: "budget:habit", Amount: 30})
	if len(d) != 2 || d[0] != (issue.Delta{Account: "budget:content", Amount: 30}) || d[1] != (issue.Delta{Account: "budget:habit", Amount: -30}) {
		t.Errorf("deltas = %+v", d)
	}
	if d := issue.Deltas(issue.Request{Kind: issue.KindRefund, AccountID: "sponsor:s", Amount: -9}); len(d) != 1 || d[0].Amount != -9 {
		t.Errorf("refund deltas = %+v", d)
	}
}

func TestRejectWithdrawAndExpire(t *testing.T) {
	m, now := newMem(), at
	s := svc(m, &now)
	ctx := context.Background()
	n := issue.NewRequest{Kind: issue.KindIssue, AccountID: "sponsor:s_air", Amount: 10, Reason: "S_air purchase", RequestedBy: "bd_a"}
	a, _ := s.Request(ctx, n)
	b, _ := s.Request(ctx, n)
	c, _ := s.Request(ctx, n)
	if !m.sponsors["sponsor:s_air"] {
		t.Error("sponsor account not added on its first request")
	}
	if r, err := s.Reject(ctx, a.ID, "finance_a", "wrong amount"); err != nil || r.Status != issue.StatusRejected {
		t.Fatalf("reject: %+v %v", r, err)
	}
	if r, err := s.Reject(ctx, b.ID, "bd_a", "duplicate request"); err != nil || r.Status != issue.StatusWithdrawn {
		t.Fatalf("withdraw: %+v %v", r, err)
	}
	if _, err := s.Approve(ctx, a.ID, "finance_a"); code(err) != "ALREADY_DECIDED" {
		t.Errorf("approve rejected: %v", err)
	}
	if _, err := s.Reject(ctx, a.ID, "finance_a", "again please"); code(err) != "ALREADY_DECIDED" {
		t.Errorf("reject rejected: %v", err)
	}
	if _, err := s.Reject(ctx, a.ID, "finance_a", "no"); code(err) != audit.CodeReasonRequired {
		t.Errorf("short reason: %v", err)
	}
	now = at.Add(issue.RequestTTL)
	if _, err := s.Approve(ctx, c.ID, "finance_a"); code(err) != "ISSUE_EXPIRED" {
		t.Fatalf("approve stale: %v", err)
	}
	if r := m.reqs[c.ID]; r.Status != issue.StatusExpired || r.DecidedBy != issue.SystemActor || !r.DecidedAt.Equal(at.Add(issue.RequestTTL)) {
		t.Errorf("stale request = %+v", r)
	}
	if _, err := s.Approve(ctx, c.ID, "finance_a"); code(err) != "ISSUE_EXPIRED" {
		t.Errorf("approve expired: %v", err)
	}
	if m.balances["sponsor:s_air"] != 0 {
		t.Error("a closed request moved points")
	}
	if _, err := s.Approve(ctx, "nope", "finance_a"); code(err) != "NOT_FOUND" {
		t.Errorf("unknown: %v", err)
	}
	if _, err := s.Approve(ctx, c.ID, ""); code(err) != "VALIDATION_ERROR" {
		t.Errorf("no approver: %v", err)
	}
}

func TestReadsExpireStaleRequests(t *testing.T) {
	m, now := newMem(), at
	s := svc(m, &now)
	ctx := context.Background()
	r, _ := s.Request(ctx, issue.NewRequest{Kind: issue.KindIssue, AccountID: "budget:habit", Amount: 10, Reason: "December budget", RequestedBy: "finance_a"})
	now = at.Add(issue.RequestTTL + time.Minute)
	list, err := s.List(ctx, issue.Filter{Status: issue.StatusPending, Limit: 1000})
	if err != nil || len(list) != 0 {
		t.Fatalf("pending after the TTL: %+v %v", list, err)
	}
	got, err := s.Get(ctx, r.ID)
	if err != nil || got.Status != issue.StatusExpired {
		t.Fatalf("get: %+v %v", got, err)
	}
	if last := m.audits[len(m.audits)-1]; last.Action != "issue.expired" || last.Actor != issue.SystemActor {
		t.Errorf("audit = %+v", last)
	}
	if _, err := s.Get(ctx, "nope"); code(err) != "NOT_FOUND" {
		t.Errorf("unknown: %v", err)
	}
}

// TestRefundOfAnUnknownSponsorIsRefused: only a purchase adds a sponsor account; a refund naming
// one that does not exist is refused and adds nothing.
func TestRefundOfAnUnknownSponsorIsRefused(t *testing.T) {
	m, now := newMem(), at
	s := svc(m, &now)
	_, err := s.Request(context.Background(), issue.NewRequest{Kind: issue.KindRefund, AccountID: "sponsor:nobody", Amount: 5,
		Reason: "refund unused", RequestedBy: "finance_a"})
	if code(err) != "VALIDATION_ERROR" || m.sponsors["sponsor:nobody"] || len(m.reqs) != 0 || len(m.audits) != 0 {
		t.Fatalf("err = %v, sponsors %v, requests %d", err, m.sponsors, len(m.reqs))
	}
}

// TestAccountReadChecksTheID: a malformed key is the caller's mistake (422), an account that is not
// a budget or sponsor account is not found.
func TestAccountReadChecksTheID(t *testing.T) {
	m, now := newMem(), at
	s := svc(m, &now)
	m.balances["sponsor:s_cola"] = 7
	if _, err := s.Account(context.Background(), "nonsense"); code(err) != "VALIDATION_ERROR" {
		t.Errorf("malformed: %v", err)
	}
	if _, err := s.Account(context.Background(), "sponsor:s_none"); code(err) != "NOT_FOUND" {
		t.Errorf("unknown: %v", err)
	}
	if a, err := s.Account(context.Background(), "sponsor:s_cola"); err != nil || a.Balance != 7 || len(a.Slices) != ledger.Slices {
		t.Errorf("known: %+v %v", a, err)
	}
}
