package pgrepo_test

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"

	"github.com/paperplanehq/tripbuddy-points-service/internal/auth"
	"github.com/paperplanehq/tripbuddy-points-service/internal/earn"
	"github.com/paperplanehq/tripbuddy-points-service/internal/ledger"
	"github.com/paperplanehq/tripbuddy-points-service/internal/ledger/pgrepo"
	"github.com/paperplanehq/tripbuddy-points-service/internal/platform/apperr"
)

// Vouchers end to end on Postgres (intent 0034): snapshots arrive as signed events, the app and
// vendor mode call the user routes, and the 00014 triggers and CHECKs hold every write.

type shop struct{ vendor, reward string }

// newShop sends a 500-point / 5,000 LAK Tripbuddy reward (bill >= 15,000) and one active staff
// member, both as signed events.
func newShop(t *testing.T, h http.Handler, staff string, stock *int) shop {
	t.Helper()
	n := runs.Add(1)
	s := shop{vendor: fmt.Sprintf("v-%d", n), reward: fmt.Sprintf("r-%d", n)}
	sendReward(t, h, s, 1, stock, nil)
	sendStaff(t, h, s.vendor, staff, true, 1)
	return s
}

func sendReward(t *testing.T, h http.Handler, s shop, version int64, stock *int, hidden *time.Time) ledger.EventResult {
	t.Helper()
	data, _ := json.Marshal(map[string]any{
		"reward_id": s.reward, "vendor_id": s.vendor, "cost_points": 500, "face_value_lak": 5000,
		"tripbuddy_share_lak": 5000, "funded_by": "tripbuddy", "min_bill_lak": 15000, "min_age": 13,
		"stock_limit": stock, "hidden_from": hidden, "version": version,
	})
	return sendEvent(t, h, ledger.EventRewardUpserted, string(data))
}

func sendStaff(t *testing.T, h http.Handler, vendor, user string, active bool, version int64) ledger.EventResult {
	t.Helper()
	return sendEvent(t, h, ledger.EventVendorStaffChanged,
		fmt.Sprintf(`{"vendor_id":%q,"user_id":%q,"active":%t,"version":%d}`, vendor, user, active, version))
}

func sendEvent(t *testing.T, h http.Handler, typ, data string) ledger.EventResult {
	t.Helper()
	id := fmt.Sprintf("%s-%d", typ, runs.Add(1))
	body := fmt.Sprintf(`{"event_id":%q,"type":%q,"occurred_at":%q,"data":%s}`, id, typ, time.Now().UTC().Format(time.RFC3339), data)
	return eventResult(t, h, signedBody(id, body))
}

// giveSpendable gives the user spendable points (a staff credit has no lock).
func giveSpendable(t *testing.T, userID string, points int) {
	t.Helper()
	postEntry(t, service(time.Now()), ledger.NewEntry{UserID: userID, Type: ledger.TypeAdmin, Category: ledger.CategoryAdmin,
		Amount: points, RuleKey: fmt.Sprintf("%s:credit:%d", userID, runs.Add(1)), FundedBy: ledger.FundedTripbuddy,
		Reason: "Test credit", SourceType: ledger.SourceAdjustment, SourceID: "test"})
}

func userCall(t *testing.T, userID, method, path, body string) *http.Request {
	t.Helper()
	tok, err := jwt.NewWithClaims(jwt.SigningMethodHS256, jwt.MapClaims{
		"sub": userID, "type": auth.TypeAccess, "exp": time.Now().Add(time.Hour).Unix(),
	}).SignedString([]byte(e2eJWTSecret))
	if err != nil {
		t.Fatal(err)
	}
	r := httptest.NewRequest(method, path, strings.NewReader(body))
	r.Header.Set("Authorization", "Bearer "+tok)
	return r
}

func newUUID(t *testing.T) string {
	t.Helper()
	var id string
	if err := pool.QueryRow(context.Background(), `SELECT gen_random_uuid()::text`).Scan(&id); err != nil {
		t.Fatal(err)
	}
	return id
}

// issue asks for a voucher; it returns the HTTP status, the voucher (on success) and the error code.
func issue(t *testing.T, h http.Handler, userID, requestID, rewardID string) (int, ledger.Voucher, string) {
	t.Helper()
	w, env := do(t, h, userCall(t, userID, http.MethodPost, "/api/v1/buddy-points/vouchers",
		fmt.Sprintf(`{"request_id":%q,"reward_id":%q,"device_id":"dev-%s"}`, requestID, rewardID, userID)))
	var v ledger.Voucher
	if env.Success {
		if err := json.Unmarshal(env.Data, &v); err != nil {
			t.Fatal(err)
		}
	}
	return w.Code, v, env.Error.Code
}

func scan(t *testing.T, h http.Handler, staff, scanID, vendor, code string, bill int64) ledger.RedeemResult {
	t.Helper()
	w, env := do(t, h, userCall(t, staff, http.MethodPost, "/api/v1/buddy-points/vouchers/redeem",
		fmt.Sprintf(`{"scan_id":%q,"vendor_id":%q,"code":%q,"bill_amount_lak":%d}`, scanID, vendor, code, bill)))
	var res ledger.RedeemResult
	if err := json.Unmarshal(env.Data, &res); err != nil || w.Code != http.StatusOK {
		t.Fatalf("redeem: %d %s", w.Code, w.Body)
	}
	return res
}

func vouchers(now time.Time) *ledger.Vouchers {
	clock := func() time.Time { return now }
	repo := pgrepo.New(pool)
	return ledger.NewVouchers(ledger.NewService(repo, switches(pool), earn.Default, clock), repo, switches(pool),
		ledger.DefaultVoucherSettings, nil, clock)
}

func wantWallet(t *testing.T, userID string, balance, locked int) {
	t.Helper()
	if v := wallet(t, service(time.Now()), userID); v.Balance != balance || v.Locked != locked {
		t.Errorf("wallet = %+v, want balance %d locked %d", v, balance, locked)
	}
	assertWalletMatchesLedger(t, userID)
}

// TestHTTPVoucherIssueAndRedeem is the 1a core loop: 600 spendable points buy one 500-point
// voucher once per request_id, a second one is refused, staff redeem it once, and every other
// scan gets its own stored answer.
func TestHTTPVoucherIssueAndRedeem(t *testing.T) {
	requireDB(t)
	shadowOn(t)
	h := router(pool)
	u, staff := user(t), user(t)
	s := newShop(t, h, staff, nil)
	giveSpendable(t, u, 600)

	req := newUUID(t)
	code, v, _ := issue(t, h, u, req, s.reward)
	if code != http.StatusCreated || v.Status != ledger.VoucherIssued || v.CostPoints != 500 || v.FaceValueLAK != 5000 ||
		v.TripbuddyShareLAK != 5000 || v.MinBillLAK != 15000 || len(v.Code) != ledger.CodeLen ||
		!v.ExpiresAt.Equal(v.IssuedAt.Add(30*24*time.Hour)) {
		t.Fatalf("issue = %d %+v", code, v)
	}
	if code, again, _ := issue(t, h, u, req, s.reward); code != http.StatusOK || again.ID != v.ID || again.Code != v.Code {
		t.Errorf("retry = %d %+v, want the same voucher", code, again)
	}
	if code, _, err := issue(t, h, u, newUUID(t), s.reward); code != http.StatusConflict || err != ledger.CodeInsufficientPoints {
		t.Errorf("second voucher = %d %s, want 409 INSUFFICIENT_POINTS", code, err)
	}
	wantWallet(t, u, 100, 0)
	if n := countRows(t, `SELECT count(*) FROM point_entries WHERE rule_key = $1 AND amount = -500 AND device_id = $2`,
		ledger.VoucherRuleKey(v.ID, ledger.TypeSpend, u), "dev-"+u); n != 1 {
		t.Errorf("spend entries = %d", n)
	}

	scanID := newUUID(t)
	if res := scan(t, h, u, newUUID(t), s.vendor, v.Code, 20000); res.Scan.Result != ledger.ScanNotStaff {
		t.Errorf("customer scanning = %s", res.Scan.Result)
	}
	if res := scan(t, h, staff, newUUID(t), s.vendor, v.Code, 14999); res.Scan.Result != ledger.ScanBillTooLow {
		t.Errorf("small bill = %s", res.Scan.Result)
	}
	typed := strings.ToLower(v.Code[:5] + "-" + v.Code[5:])
	res := scan(t, h, staff, scanID, s.vendor, typed, 20000)
	if res.Scan.Result != ledger.ScanRedeemed || res.Voucher == nil || res.Voucher.Status != ledger.VoucherRedeemed ||
		*res.Voucher.BillAmountLAK != 20000 || res.Duplicate {
		t.Fatalf("redeem = %+v", res)
	}
	if again := scan(t, h, staff, scanID, s.vendor, typed, 20000); !again.Duplicate || again.Scan.Result != ledger.ScanRedeemed {
		t.Errorf("same scan_id = %+v", again)
	}
	if second := scan(t, h, staff, newUUID(t), s.vendor, v.Code, 20000); second.Scan.Result != ledger.ScanAlreadyRedeemed {
		t.Errorf("second scan = %s", second.Scan.Result)
	}
	w, env := do(t, h, userCall(t, staff, http.MethodPost, "/api/v1/buddy-points/vouchers/redeem",
		fmt.Sprintf(`{"scan_id":%q,"vendor_id":%q,"code":%q,"bill_amount_lak":99999}`, scanID, s.vendor, v.Code)))
	if w.Code != http.StatusUnprocessableEntity || env.Error.Code != ledger.CodeScanReused {
		t.Errorf("scan_id reused with another bill = %d %s", w.Code, env.Error.Code)
	}
	if n := countRows(t, `SELECT count(*) FROM voucher_scans WHERE vendor_id = $1`, s.vendor); n != 4 {
		t.Errorf("scan rows = %d, want 4 (one per scan_id)", n)
	}
	wantWallet(t, u, 100, 0) // a redeem moves no points
	if m := funderMismatch(t, u); m != nil {
		t.Errorf("funder accounts differ from the wallet: %+v", m)
	}

	w, env = do(t, h, userCall(t, u, http.MethodGet, "/api/v1/buddy-points/vouchers", ""))
	var page struct {
		Vouchers []ledger.Voucher `json:"vouchers"`
	}
	if err := json.Unmarshal(env.Data, &page); err != nil || w.Code != http.StatusOK || len(page.Vouchers) != 1 || page.Vouchers[0].ID != v.ID {
		t.Errorf("list = %d %s", w.Code, w.Body)
	}
	w, env = do(t, h, userCall(t, u, http.MethodGet, "/api/v1/buddy-points/history", ""))
	var hist struct {
		Entries []ledger.FeedEntry `json:"entries"`
	}
	if err := json.Unmarshal(env.Data, &hist); err != nil || w.Code != http.StatusOK || len(hist.Entries) != 2 || hist.Entries[0].Type != ledger.TypeSpend {
		t.Errorf("history = %d %s", w.Code, w.Body)
	}
}

// TestHTTPVoucherIssueRefusals: each Spec §2.1 / §4.1 refusal moves no points and issues nothing.
func TestHTTPVoucherIssueRefusals(t *testing.T) {
	requireDB(t)
	h := router(pool)
	staff := user(t)
	one := 1
	cases := []struct {
		name   string
		setup  func(t *testing.T, u string, s shop)
		reward func(s shop) string
		status int
		code   string
	}{
		{"unknown reward", nil, func(shop) string { return "no-such-reward" }, http.StatusNotFound, ledger.CodeRewardNotFound},
		{"banned", func(t *testing.T, u string, _ shop) {
			sendEvent(t, h, ledger.EventUserBanned, fmt.Sprintf(`{"user_id":%q,"version":1}`, u))
		}, nil, http.StatusForbidden, ledger.CodeUserBanned},
		{"not eligible", func(t *testing.T, u string, _ shop) {
			sendEvent(t, h, ledger.EventUserEarningChanged, fmt.Sprintf(`{"user_id":%q,"can_earn":false,"reason":"vendor_member","version":1}`, u))
		}, nil, http.StatusForbidden, ledger.CodeNotEligible},
		{"deletion pending", func(t *testing.T, u string, _ shop) {
			sendEvent(t, h, ledger.EventUserDeletionRequested, fmt.Sprintf(`{"user_id":%q,"version":1}`, u))
		}, nil, http.StatusForbidden, ledger.CodeDeletionPending},
		{"under 13 on the Lao day", func(t *testing.T, u string, _ shop) {
			tomorrow := earn.LaoDay(time.Now()).AddDate(0, 0, 1).Format("2006-01-02")
			sendEvent(t, h, ledger.EventUserAgeChanged, fmt.Sprintf(`{"user_id":%q,"turns_13_on":%q,"turns_18_on":"2040-01-01","version":1}`, u, tomorrow))
		}, nil, http.StatusForbidden, ledger.CodeUnderAge},
		{"own venue", func(t *testing.T, u string, s shop) { sendStaff(t, h, s.vendor, u, true, 1) }, nil, http.StatusForbidden, ledger.CodeOwnVenue},
		{"hidden reward", func(t *testing.T, _ string, s shop) {
			past := time.Now().Add(-time.Minute)
			sendReward(t, h, s, 2, nil, &past)
		}, nil, http.StatusConflict, ledger.CodeRewardUnavailable},
		{"out of stock", func(t *testing.T, _ string, s shop) {
			sendReward(t, h, s, 2, &one, nil)
			other := user(t)
			giveSpendable(t, other, 500)
			if code, _, err := issue(t, h, other, newUUID(t), s.reward); code != http.StatusCreated {
				t.Fatalf("first voucher: %d %s", code, err)
			}
		}, nil, http.StatusConflict, ledger.CodeOutOfStock},
		{"two vouchers at the vendor in 30 days", func(t *testing.T, u string, s shop) {
			giveSpendable(t, u, 1000)
			for range 2 {
				if code, _, err := issue(t, h, u, newUUID(t), s.reward); code != http.StatusCreated {
					t.Fatalf("voucher: %d %s", code, err)
				}
			}
		}, nil, http.StatusConflict, ledger.CodeVendorLimit},
		{"locked points do not count", func(t *testing.T, u string, _ shop) {
			eventResult(t, h, signedPost(u, u+":p", "p1", time.Now().Add(-time.Minute))) // +10 locked 7 days
		}, nil, http.StatusConflict, ledger.CodeInsufficientPoints},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			u := user(t)
			s := newShop(t, h, staff, nil)
			giveSpendable(t, u, 499) // one short, so only the "locked" case is short by its own rule
			if c.name != "locked points do not count" {
				giveSpendable(t, u, 1)
			}
			if c.setup != nil {
				c.setup(t, u, s)
			}
			before := wallet(t, service(time.Now()), u)
			reward := s.reward
			if c.reward != nil {
				reward = c.reward(s)
			}
			code, _, errCode := issue(t, h, u, newUUID(t), reward)
			if code != c.status || errCode != c.code {
				t.Fatalf("issue = %d %s, want %d %s", code, errCode, c.status, c.code)
			}
			if after := wallet(t, service(time.Now()), u); after.Balance != before.Balance || after.Locked != before.Locked ||
				!after.LastActivityAt.Equal(*before.LastActivityAt) {
				t.Errorf("wallet moved: %+v → %+v", before, after)
			}
			assertWalletMatchesLedger(t, u)
		})
	}
}

// TestHTTPVoucherConcurrentIssue: two taps with different request_ids race for one voucher's worth
// of points; the wallet lock lets exactly one through.
func TestHTTPVoucherConcurrentIssue(t *testing.T) {
	requireDB(t)
	h := router(pool)
	u := user(t)
	s := newShop(t, h, user(t), nil)
	giveSpendable(t, u, 500)
	codes := make([]int, 4)
	var wg sync.WaitGroup
	for i := range codes {
		wg.Go(func() {
			w := httptest.NewRecorder()
			h.ServeHTTP(w, userCall(t, u, http.MethodPost, "/api/v1/buddy-points/vouchers",
				fmt.Sprintf(`{"request_id":%q,"reward_id":%q}`, newUUID(t), s.reward)))
			codes[i] = w.Code
		})
	}
	wg.Wait()
	created := 0
	for _, c := range codes {
		if c == http.StatusCreated {
			created++
		}
	}
	if created != 1 {
		t.Errorf("statuses %v, want exactly one 201", codes)
	}
	wantWallet(t, u, 0, 0)
}

// TestVoucherCancel: within 24 h the points come back locked 24 h; a second cancel returns the
// voucher; after 24 h the cancel is refused; a cancelled voucher cannot be redeemed.
func TestVoucherCancel(t *testing.T) {
	requireDB(t)
	shadowOn(t)
	h := router(pool)
	u, staff := user(t), user(t)
	s := newShop(t, h, staff, nil)
	giveSpendable(t, u, 1000)
	ctx := context.Background()
	now := time.Now().UTC()

	a, err := vouchers(now).Issue(ctx, ledger.IssueRequest{UserID: u, RequestID: newUUID(t), RewardID: s.reward})
	if err != nil {
		t.Fatal(err)
	}
	b, err := vouchers(now).Issue(ctx, ledger.IssueRequest{UserID: u, RequestID: newUUID(t), RewardID: s.reward})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := vouchers(now).Cancel(ctx, "someone-else", a.Voucher.ID); errCode(err) != ledger.CodeVoucherNotFound {
		t.Errorf("cancel by another user = %v", err)
	}
	c, err := vouchers(now.Add(23*time.Hour)).Cancel(ctx, u, a.Voucher.ID)
	if err != nil || c.Status != ledger.VoucherCancelled || c.CancelReason != ledger.CancelByUser || c.RefundEntryID == nil {
		t.Fatalf("cancel = %+v, %v", c, err)
	}
	if again, err := vouchers(now.Add(23*time.Hour)).Cancel(ctx, u, a.Voucher.ID); err != nil || again.ID != c.ID {
		t.Errorf("second cancel = %+v, %v", again, err)
	}
	if _, err := vouchers(now.Add(24*time.Hour+time.Second)).Cancel(ctx, u, b.Voucher.ID); errCode(err) != ledger.CodeCancelWindowExpired {
		t.Errorf("cancel after 24 h = %v", err)
	}
	// 500 back, locked until 24 h after the cancel (the wallet reads at the real now, before that).
	wantWallet(t, u, 500, 500)
	if res := scan(t, h, staff, newUUID(t), s.vendor, a.Voucher.Code, 20000); res.Scan.Result != ledger.ScanVoucherClosed {
		t.Errorf("scan of a cancelled voucher = %s", res.Scan.Result)
	}
	if m := funderMismatch(t, u); m != nil {
		t.Errorf("funder accounts differ from the wallet: %+v", m)
	}
}

// TestVoucherRefundPaysDownWriteOff: an open fraud write-off takes the refund first (Spec §2.2
// step 1), once; the rest comes back.
func TestVoucherRefundPaysDownWriteOff(t *testing.T) {
	requireDB(t)
	h := router(pool)
	u := user(t)
	s := newShop(t, h, user(t), nil)
	giveSpendable(t, u, 500)
	if _, err := pool.Exec(context.Background(),
		`INSERT INTO fraud_write_offs (user_id, source, amount, reason) VALUES ($1, 'post:x:take_back:'||$1||':1', 200, 'test')`, u); err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	is, err := vouchers(now).Issue(context.Background(), ledger.IssueRequest{UserID: u, RequestID: newUUID(t), RewardID: s.reward})
	if err != nil {
		t.Fatal(err)
	}
	c, err := vouchers(now).Cancel(context.Background(), u, is.Voucher.ID)
	if err != nil || c.RefundEntryID == nil {
		t.Fatalf("cancel = %+v, %v", c, err)
	}
	if n := countRows(t, `SELECT amount FROM point_entries WHERE id = $1`, *c.RefundEntryID); n != 300 {
		t.Errorf("refund = %d, want 300", n)
	}
	if n := countRows(t, `SELECT COALESCE(sum(amount), 0) FROM write_off_recoveries WHERE user_id = $1`, u); n != 200 {
		t.Errorf("recovered = %d, want 200", n)
	}
	wantWallet(t, u, 300, 300)
}

// TestVoucherExpiry: the job closes vouchers past their 30 days with a locked refund, once; a
// redeemed one is left alone; a scan at expiry is refused even before the job ran.
func TestVoucherExpiry(t *testing.T) {
	requireDB(t)
	h := router(pool)
	u, staff := user(t), user(t)
	s := newShop(t, h, staff, nil)
	giveSpendable(t, u, 1000)
	ctx := context.Background()
	issued := time.Now().UTC().Add(-31 * 24 * time.Hour)
	old, err := vouchers(issued).Issue(ctx, ledger.IssueRequest{UserID: u, RequestID: newUUID(t), RewardID: s.reward})
	if err != nil {
		t.Fatal(err)
	}
	if res := scan(t, h, staff, newUUID(t), s.vendor, old.Voucher.Code, 20000); res.Scan.Result != ledger.ScanVoucherClosed {
		t.Errorf("scan after expiry = %s", res.Scan.Result)
	}
	run, err := vouchers(time.Now().UTC()).ExpireVouchers(ctx, 10_000)
	if err != nil || run.Expired < 1 {
		t.Fatalf("expire = %+v, %v", run, err)
	}
	var status string
	if err := pool.QueryRow(ctx, `SELECT status FROM vouchers WHERE id = $1`, old.Voucher.ID).Scan(&status); err != nil || status != ledger.VoucherExpired {
		t.Errorf("status = %q, %v", status, err)
	}
	if again, err := vouchers(time.Now().UTC()).ExpireVouchers(ctx, 10_000); err != nil || again.Expired != 0 {
		t.Errorf("second run = %+v, %v", again, err)
	}
	wantWallet(t, u, 1000, 500)
}

// TestHTTPVendorClosedRefundsAtOnce: vendor.closed cancels every open voucher of the vendor with
// a refund spendable at once; a redeemed voucher stays; a redelivery changes nothing.
func TestHTTPVendorClosedRefundsAtOnce(t *testing.T) {
	requireDB(t)
	shadowOn(t)
	h := router(pool)
	u, staff := user(t), user(t)
	s := newShop(t, h, staff, nil)
	giveSpendable(t, u, 1000)
	_, used, _ := issue(t, h, u, newUUID(t), s.reward)
	_, open, _ := issue(t, h, u, newUUID(t), s.reward)
	if res := scan(t, h, staff, newUUID(t), s.vendor, used.Code, 20000); res.Scan.Result != ledger.ScanRedeemed {
		t.Fatalf("redeem = %s", res.Scan.Result)
	}
	id := "closed-" + s.vendor
	body := fmt.Sprintf(`{"event_id":%q,"type":"vendor.closed","occurred_at":%q,"data":{"vendor_id":%q}}`,
		id, time.Now().UTC().Format(time.RFC3339), s.vendor)
	if res := eventResult(t, h, signedBody(id, body)); res.Outcome != ledger.OutcomeVouchersRefunded {
		t.Fatalf("vendor.closed = %+v", res)
	}
	if res := eventResult(t, h, signedBody(id, body)); !res.Duplicate {
		t.Errorf("redelivery = %+v", res)
	}
	var status, reason string
	if err := pool.QueryRow(context.Background(), `SELECT status, cancel_reason FROM vouchers WHERE id = $1`, open.ID).Scan(&status, &reason); err != nil ||
		status != ledger.VoucherCancelled || reason != ledger.CancelVendorClosed {
		t.Errorf("open voucher = %s %s, %v", status, reason, err)
	}
	wantWallet(t, u, 500, 0)
	if m := funderMismatch(t, u); m != nil {
		t.Errorf("funder accounts differ from the wallet: %+v", m)
	}
}

// TestHTTPRedeemSwitchOff: redeem.vendor.<id> off answers redeem_off and leaves the voucher open.
func TestHTTPRedeemSwitchOff(t *testing.T) {
	requireDB(t)
	h := router(pool)
	u, staff := user(t), user(t)
	s := newShop(t, h, staff, nil)
	giveSpendable(t, u, 500)
	_, v, _ := issue(t, h, u, newUUID(t), s.reward)
	key := ledger.RedeemVendorSwitch(s.vendor)
	putSwitch(t, h, key, true)
	switchOnAfter(t, key)
	if res := scan(t, h, staff, newUUID(t), s.vendor, v.Code, 20000); res.Scan.Result != ledger.ScanRedeemOff {
		t.Errorf("scan = %s, want redeem_off", res.Scan.Result)
	}
	putSwitch(t, h, key, false)
	if res := scan(t, h, staff, newUUID(t), s.vendor, v.Code, 20000); res.Scan.Result != ledger.ScanRedeemed {
		t.Errorf("scan after switch on = %s", res.Scan.Result)
	}
}

// TestHTTPVoucherIssueSwitchOff: redeem.issue (seeded on by 00051) off answers 409 ISSUE_PAUSED with
// no points moved; a replayed request_id still returns its voucher; on again, issuing works.
func TestHTTPVoucherIssueSwitchOff(t *testing.T) {
	requireDB(t)
	h := router(pool)
	u, staff := user(t), user(t)
	s := newShop(t, h, staff, nil)
	giveSpendable(t, u, 1000)
	first := newUUID(t)
	if code, _, _ := issue(t, h, u, first, s.reward); code != http.StatusCreated {
		t.Fatalf("issue = %d", code)
	}
	var seededOff bool
	if err := pool.QueryRow(context.Background(), `SELECT off FROM kill_switch_changes WHERE key = $1 AND actor_id = 'migration'`,
		ledger.RedeemIssueSwitch).Scan(&seededOff); err != nil || seededOff {
		t.Errorf("00051 seed: off = %t, %v; want seeded on", seededOff, err)
	}
	putSwitch(t, h, ledger.RedeemIssueSwitch, true)
	switchOnAfter(t, ledger.RedeemIssueSwitch)
	if code, _, errCode := issue(t, h, u, newUUID(t), s.reward); code != http.StatusConflict || errCode != ledger.CodeIssuePaused {
		t.Errorf("issue while off = %d %s, want 409 %s", code, errCode, ledger.CodeIssuePaused)
	}
	if code, _, _ := issue(t, h, u, first, s.reward); code != http.StatusOK {
		t.Errorf("replay while off = %d, want 200", code)
	}
	wantWallet(t, u, 500, 0)
	putSwitch(t, h, ledger.RedeemIssueSwitch, false)
	if code, _, errCode := issue(t, h, u, newUUID(t), s.reward); code != http.StatusCreated {
		t.Errorf("issue after switch on = %d %s", code, errCode)
	}
}

// TestHTTPVoucherSnapshotVersions: an older snapshot never overwrites a newer one (T37); a staff
// member taken off the list can no longer redeem.
func TestHTTPVoucherSnapshotVersions(t *testing.T) {
	requireDB(t)
	h := router(pool)
	u, staff := user(t), user(t)
	s := newShop(t, h, staff, nil)
	if res := sendReward(t, h, s, 1, nil, nil); res.Outcome != ledger.OutcomeStaleVersion {
		t.Errorf("same version again = %s", res.Outcome)
	}
	giveSpendable(t, u, 500)
	_, v, _ := issue(t, h, u, newUUID(t), s.reward)
	if res := sendStaff(t, h, s.vendor, staff, false, 2); res.Outcome != ledger.OutcomeApplied {
		t.Fatalf("staff off = %s", res.Outcome)
	}
	if res := sendStaff(t, h, s.vendor, staff, true, 1); res.Outcome != ledger.OutcomeStaleVersion {
		t.Errorf("older staff event = %s", res.Outcome)
	}
	if res := scan(t, h, staff, newUUID(t), s.vendor, v.Code, 20000); res.Scan.Result != ledger.ScanNotStaff {
		t.Errorf("scan by removed staff = %s", res.Scan.Result)
	}
}

// TestVoucherEventVectors runs the accepted contract vectors through the signed intake on Postgres.
func TestVoucherEventVectors(t *testing.T) {
	requireDB(t)
	h := router(pool)
	for _, typ := range []string{"reward.upserted", "vendor.staff_changed", "vendor.closed"} {
		raw, err := os.ReadFile(filepath.Join("../../../contracts/events/vectors", typ+".valid.json")) //nolint:gosec // fixed repo path
		if err != nil {
			t.Fatal(err)
		}
		var v struct {
			Event json.RawMessage `json:"event"`
		}
		if err := json.Unmarshal(raw, &v); err != nil {
			t.Fatal(err)
		}
		var ev ledger.Event
		_ = json.Unmarshal(v.Event, &ev)
		// Fresh event id and time, so the vector replays on a shared database inside the event window.
		ev.EventID = fmt.Sprintf("%s-vector-%d", typ, runs.Add(1))
		ev.OccurredAt = time.Now().UTC()
		body, _ := json.Marshal(ev)
		if res := eventResult(t, h, signedBody(ev.EventID, string(body))); res.Duplicate {
			t.Errorf("%s: %+v", typ, res)
		}
	}
}

func errCode(err error) string {
	if be, ok := apperr.As(err); ok {
		return be.Code
	}
	if err != nil {
		return err.Error()
	}
	return ""
}

// TestVoucherDeletionForfeit: the deletion job cancels a deleted account's open vouchers
// (user_deleted) and refunds them before forfeiting the whole balance, also for a user whose points
// are all in vouchers; the funder accounts follow and reconcile stays clean.
func TestVoucherDeletionForfeit(t *testing.T) {
	requireDB(t)
	shadowOn(t)
	h := router(pool)
	ctx := context.Background()
	staff := user(t)
	s := newShop(t, h, staff, nil)
	some, all := user(t), user(t)
	giveSpendable(t, some, 700)
	giveSpendable(t, all, 500)
	_, v1, _ := issue(t, h, some, newUUID(t), s.reward)
	_, v2, _ := issue(t, h, all, newUUID(t), s.reward)
	asked := time.Now().Add(-31 * 24 * time.Hour)
	for _, u := range []string{some, all} {
		if _, err := pool.Exec(ctx, `INSERT INTO account_deletions (user_id, pending, requested_at, version, event_id, updated_at)
		      VALUES ($1, true, $2, 1, $1 || ':del', now())`, u, asked); err != nil {
			t.Fatal(err)
		}
	}
	// The candidate read carries the points in open vouchers (a dry run's due_points).
	due, err := pgrepo.New(pool).DeletionsDue(ctx, time.Now().Add(-30*24*time.Hour), "", 10_000)
	if err != nil {
		t.Fatal(err)
	}
	want := map[string][2]int{some: {700 - v1.CostPoints, v1.CostPoints}, all: {0, v2.CostPoints}}
	for _, c := range due {
		if w, ok := want[c.UserID]; ok {
			if c.Balance != w[0] || c.OpenVoucherPoints != w[1] {
				t.Errorf("due %+v, want balance %d, open voucher points %d", c, w[0], w[1])
			}
			delete(want, c.UserID)
		}
	}
	if len(want) > 0 {
		t.Errorf("not due: %v", want)
	}
	run, err := ledger.NewDeleter(pgrepo.New(pool), nil).Run(ctx, ledger.DeletionOptions{Grace: 30 * 24 * time.Hour, MaxUsers: 10_000, Apply: true})
	if err != nil || run.VouchersCancelled < 2 {
		t.Fatalf("run = %+v, %v", run, err)
	}
	for _, v := range []ledger.Voucher{v1, v2} {
		var status, reason string
		if err := pool.QueryRow(ctx, `SELECT status, cancel_reason FROM vouchers WHERE id = $1`, v.ID).Scan(&status, &reason); err != nil ||
			status != ledger.VoucherCancelled || reason != ledger.CancelUserDeleted {
			t.Errorf("voucher %d = %s %s, %v", v.ID, status, reason, err)
		}
		if res := scan(t, h, staff, newUUID(t), s.vendor, v.Code, 20000); res.Scan.Result != ledger.ScanVoucherClosed {
			t.Errorf("scan after deletion = %s", res.Scan.Result)
		}
	}
	for _, u := range []string{some, all} {
		wantWallet(t, u, 0, 0)
		if m := funderMismatch(t, u); m != nil {
			t.Errorf("%s funder accounts differ: %+v", u, m)
		}
	}
}
