package ledger_test

import (
	"context"
	"maps"
	"slices"
	"time"

	"github.com/paperplanehq/tripbuddy-points-service/internal/ledger"
)

// memVouchers is the voucher half of memRepo: memRepo implements ledger.VoucherRepo and
// ledger.VoucherTx on top of it, and InTx rolls it back with the rest.
type memVouchers struct {
	rewards    map[string]ledger.RewardSnapshot
	staff      map[string]ledger.VendorStaff // vendor|user
	vouchers   map[int64]ledger.Voucher
	requests   map[string]memRequest // user|request
	scans      map[string]ledger.Scan
	recoveries map[string]int // source → amount
	recUsers   map[string]string
	nextID     int64
	lostRace   bool // InsertVoucherScan reports a concurrent retry stored the scan first
}

type memRequest struct {
	sha       []byte
	voucherID int64
}

func (v memVouchers) clone() memVouchers {
	v.rewards, v.staff, v.vouchers = maps.Clone(v.rewards), maps.Clone(v.staff), maps.Clone(v.vouchers)
	v.requests, v.scans = maps.Clone(v.requests), maps.Clone(v.scans)
	v.recoveries, v.recUsers = maps.Clone(v.recoveries), maps.Clone(v.recUsers)
	return v
}

func (m *memRepo) initVouchers() {
	if m.vs.vouchers == nil {
		m.vs = memVouchers{
			rewards: map[string]ledger.RewardSnapshot{}, staff: map[string]ledger.VendorStaff{},
			vouchers: map[int64]ledger.Voucher{}, requests: map[string]memRequest{}, scans: map[string]ledger.Scan{},
			recoveries: map[string]int{}, recUsers: map[string]string{},
		}
	}
}

func (m *memRepo) InVoucherTx(ctx context.Context, fn func(ledger.VoucherTx) error) error {
	m.initVouchers()
	return m.InTx(ctx, func(ledger.Tx) error { return fn(m) })
}

func (m *memRepo) UserVouchers(_ context.Context, userID string, before int64, limit int) ([]ledger.Voucher, error) {
	var out []ledger.Voucher
	for _, v := range m.vs.vouchers {
		if v.UserID == userID && (before == 0 || v.ID < before) {
			out = append(out, v)
		}
	}
	slices.SortFunc(out, func(a, b ledger.Voucher) int { return int(b.ID - a.ID) })
	return out[:min(limit, len(out))], m.fail("UserVouchers")
}

func (m *memRepo) ExpiredOpenVouchers(_ context.Context, now time.Time, after int64, limit int) ([]int64, error) {
	var ids []int64
	for id, v := range m.vs.vouchers {
		if v.Status == ledger.VoucherIssued && !v.ExpiresAt.After(now) && id > after {
			ids = append(ids, id)
		}
	}
	slices.Sort(ids)
	return ids[:min(limit, len(ids))], m.fail("ExpiredOpenVouchers")
}

func (m *memRepo) LockReward(_ context.Context, id string) (ledger.Reward, bool, error) {
	r, ok := m.vs.rewards[id]
	return r.Reward, ok, m.fail("LockReward")
}

func (m *memRepo) VendorStaffActive(_ context.Context, vendorID, userID string) (bool, error) {
	return m.vs.staff[vendorID+"|"+userID].Active, m.fail("VendorStaffActive")
}

func live(v ledger.Voucher) bool {
	return v.Status == ledger.VoucherIssued || v.Status == ledger.VoucherRedeemed
}

func (m *memRepo) CountLiveVouchers(_ context.Context, rewardID string) (int, error) {
	n := 0
	for _, v := range m.vs.vouchers {
		if v.RewardID == rewardID && live(v) {
			n++
		}
	}
	return n, m.fail("CountLiveVouchers")
}

func (m *memRepo) CountUserVendorVouchers(_ context.Context, userID, vendorID string, since time.Time) (int, error) {
	n := 0
	for _, v := range m.vs.vouchers {
		if v.UserID == userID && v.VendorID == vendorID && live(v) && !v.IssuedAt.Before(since) {
			n++
		}
	}
	return n, m.fail("CountUserVendorVouchers")
}

func (m *memRepo) NextVoucherID(context.Context) (int64, error) {
	m.vs.nextID++
	return m.vs.nextID, m.fail("NextVoucherID")
}

func (m *memRepo) InsertVoucher(_ context.Context, v ledger.Voucher) (ledger.Voucher, error) {
	m.vs.vouchers[v.ID] = v
	return v, m.fail("InsertVoucher")
}

func (m *memRepo) IssueRequest(_ context.Context, userID, requestID string) (ledger.Voucher, []byte, bool, error) {
	r, ok := m.vs.requests[userID+"|"+requestID]
	return m.vs.vouchers[r.voucherID], r.sha, ok, m.fail("IssueRequest")
}

func (m *memRepo) InsertIssueRequest(_ context.Context, userID, requestID string, sha []byte, voucherID int64, _ time.Time) error {
	m.vs.requests[userID+"|"+requestID] = memRequest{sha: sha, voucherID: voucherID}
	return m.fail("InsertIssueRequest")
}

func (m *memRepo) GetVoucher(_ context.Context, id int64) (ledger.Voucher, bool, error) {
	v, ok := m.vs.vouchers[id]
	return v, ok, m.fail("GetVoucher")
}

func (m *memRepo) LockVoucher(_ context.Context, id int64) (ledger.Voucher, bool, error) {
	v, ok := m.vs.vouchers[id]
	return v, ok, m.fail("LockVoucher")
}

func (m *memRepo) LockVoucherByCode(_ context.Context, code string) (ledger.Voucher, bool, error) {
	for _, v := range m.vs.vouchers {
		if v.Code == code {
			return v, true, m.fail("LockVoucherByCode")
		}
	}
	return ledger.Voucher{}, false, m.fail("LockVoucherByCode")
}

func (m *memRepo) CloseVoucher(_ context.Context, c ledger.VoucherClose) (ledger.Voucher, error) {
	v := m.vs.vouchers[c.ID]
	at := c.ClosedAt
	v.Status, v.ClosedAt, v.CancelReason = c.Status, &at, c.CancelReason
	if c.RefundEntryID != 0 {
		id := c.RefundEntryID
		v.RefundEntryID = &id
	}
	m.vs.vouchers[c.ID] = v
	return v, m.fail("CloseVoucher")
}

func (m *memRepo) RedeemVoucher(_ context.Context, id int64, s ledger.Scan) (ledger.Voucher, error) {
	v := m.vs.vouchers[id]
	at := s.ReceivedAt
	v.Status, v.RedeemedAt, v.BillAmountLAK = ledger.VoucherRedeemed, &at, s.BillAmountLAK
	m.vs.vouchers[id] = v
	return v, m.fail("RedeemVoucher")
}

func (m *memRepo) VoucherScan(_ context.Context, scanID string) (ledger.Scan, bool, error) {
	s, ok := m.vs.scans[scanID]
	return s, ok, m.fail("VoucherScan")
}

func (m *memRepo) InsertVoucherScan(_ context.Context, s ledger.Scan) (bool, error) {
	if m.vs.lostRace {
		m.vs.lostRace = false
		m.vs.scans[s.ScanID] = s
		return false, m.fail("InsertVoucherScan")
	}
	m.vs.scans[s.ScanID] = s
	return true, m.fail("InsertVoucherScan")
}

func (m *memRepo) OpenWriteOff(_ context.Context, userID string) (int, error) {
	n := 0
	for _, w := range m.writeOffs {
		if w.UserID == userID {
			n += w.Amount
		}
	}
	for src, amt := range m.vs.recoveries {
		if m.vs.recUsers[src] == userID {
			n -= amt
		}
	}
	return n, m.fail("OpenWriteOff")
}

func (m *memRepo) RecoveryBySource(_ context.Context, source string) (int, error) {
	return m.vs.recoveries[source], m.fail("RecoveryBySource")
}

func (m *memRepo) InsertRecovery(_ context.Context, userID, source string, amount int, _ time.Time) error {
	m.vs.recoveries[source], m.vs.recUsers[source] = amount, userID
	return m.fail("InsertRecovery")
}

func (m *memRepo) ApplyRewardSnapshot(_ context.Context, r ledger.RewardSnapshot) (bool, error) {
	if old, ok := m.vs.rewards[r.RewardID]; ok && old.Version >= r.Version {
		return false, m.fail("ApplyRewardSnapshot")
	}
	m.vs.rewards[r.RewardID] = r
	return true, m.fail("ApplyRewardSnapshot")
}

func (m *memRepo) ApplyVendorStaff(_ context.Context, s ledger.VendorStaff) (bool, error) {
	k := s.VendorID + "|" + s.UserID
	if old, ok := m.vs.staff[k]; ok && old.Version >= s.Version {
		return false, m.fail("ApplyVendorStaff")
	}
	m.vs.staff[k] = s
	return true, m.fail("ApplyVendorStaff")
}

func (m *memRepo) OpenVouchersOfVendor(_ context.Context, vendorID string) ([]int64, error) {
	var ids []int64
	for id, v := range m.vs.vouchers {
		if v.VendorID == vendorID && v.Status == ledger.VoucherIssued {
			ids = append(ids, id)
		}
	}
	slices.Sort(ids)
	return ids, m.fail("OpenVouchersOfVendor")
}

func (m *memRepo) OpenVouchersOfUser(_ context.Context, userID string) ([]int64, error) {
	var ids []int64
	for id, v := range m.vs.vouchers {
		if v.UserID == userID && v.Status == ledger.VoucherIssued {
			ids = append(ids, id)
		}
	}
	slices.Sort(ids)
	return ids, m.fail("OpenVouchersOfUser")
}
