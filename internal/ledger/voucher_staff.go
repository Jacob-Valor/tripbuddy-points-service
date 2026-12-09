package ledger

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/paperplanehq/tripbuddy-points-service/internal/platform/apperr"
)

// Staff side of vouchers (intent 0056): the manual refusal refund that internal/adjust runs inside
// its staff transaction (Spec §4.3, §6), and the dashboard's read-only lookups.

// ReasonVoucherRefused is the refund's history reason when a vendor refused the voucher (Spec §2.2).
const ReasonVoucherRefused = "Voucher refunded: the shop refused it"

// CodeRefundRequested: the voucher already has a pending or approved refusal refund request.
const CodeRefundRequested = "REFUND_ALREADY_REQUESTED"

func errVoucherNotFound() error {
	return apperr.New(apperr.NotFound, CodeVoucherNotFound, "No voucher has this id")
}

func errVoucherClosed(v Voucher) error {
	return apperr.New(apperr.Conflict, CodeVoucherClosed, "This voucher is "+v.Status+", only an issued voucher can be refunded")
}

// RefusableVoucher reads voucher id without a lock and refuses it unless it is still issued: the
// check a refusal refund request makes before it is stored. Approval checks again under the locks.
func RefusableVoucher(ctx context.Context, tx VoucherTx, id int64) (Voucher, error) {
	v, ok, err := tx.GetVoucher(ctx, id)
	switch {
	case err != nil:
		return Voucher{}, err
	case !ok:
		return Voucher{}, errVoucherNotFound()
	case v.Status != VoucherIssued:
		return Voucher{}, errVoucherClosed(v)
	}
	return v, nil
}

// RefuseVoucher marks issued voucher id refused and refunds it, inside tx, which the caller (the
// approved refusal refund) opened and commits with its own rows. Locks wallet, then voucher (as
// every voucher write). The refund pays down an open write-off first and is spendable at once:
// Spec §2.2 step 2 locks only cancelled and expired vouchers' points.
func (s *Service) RefuseVoucher(ctx context.Context, tx VoucherTx, id int64) (Voucher, error) {
	v, ok, err := lockForClose(ctx, tx, id)
	switch {
	case err != nil:
		return Voucher{}, err
	case !ok:
		return Voucher{}, errVoucherNotFound()
	case v.Status != VoucherIssued:
		return Voucher{}, errVoucherClosed(v)
	}
	return s.refundVoucher(ctx, tx, v, VoucherClose{Status: VoucherRefused, ClosedAt: s.now().UTC()}, ReasonVoucherRefused, 0)
}

// VoucherReads is the staff lookups' storage port; internal/ledger/pgrepo implements it.
type VoucherReads interface {
	VoucherByID(ctx context.Context, id int64) (Voucher, bool, error)
	VoucherByCode(ctx context.Context, code string) (Voucher, bool, error)
	// VoucherScans lists every scan stored for the voucher, oldest first.
	VoucherScans(ctx context.Context, voucherID int64) ([]StaffScan, error)
	UserVouchers(ctx context.Context, userID string, before int64, limit int) ([]Voucher, error)
	// RewardSnapshots lists up to limit rewards with reward_id > after, by reward_id; vendorID ""
	// lists every vendor.
	RewardSnapshots(ctx context.Context, vendorID, after string, limit int) ([]RewardSnapshot, error)
	VendorStaffOf(ctx context.Context, vendorID string) ([]VendorStaff, error)
}

// StaffScan is a voucher_scans row as staff see it: who scanned, on which device, the code typed.
type StaffScan struct {
	ScanID        string     `json:"scan_id"`
	Code          string     `json:"code"`
	VoucherID     *int64     `json:"voucher_id"`
	VendorID      string     `json:"vendor_id"`
	StaffUserID   string     `json:"staff_user_id"`
	DeviceID      string     `json:"device_id,omitempty"`
	BillAmountLAK *int64     `json:"bill_amount_lak"`
	ScannedAt     *time.Time `json:"scanned_at"`
	ReceivedAt    time.Time  `json:"received_at"`
	Result        string     `json:"result"`
}

// VoucherDetail is one voucher and its scans, for the dashboard's voucher lookup.
type VoucherDetail struct {
	Voucher
	Scans []StaffScan `json:"scans"`
}

// codeTail is how many trailing characters of a masked code stay readable.
const codeTail = 4

// MaskCode hides all but the last codeTail characters of a voucher or scanned code: a live code
// works like cash at the shop, so staff who cannot adjust points see only enough to match it.
func MaskCode(code string) string {
	r := []rune(code)
	if len(r) <= codeTail {
		return code
	}
	return strings.Repeat("*", len(r)-codeTail) + string(r[len(r)-codeTail:])
}

// Masked is v with its code masked (MaskCode).
func (v Voucher) Masked() Voucher {
	v.Code = MaskCode(v.Code)
	return v
}

// Masked is d with the voucher's and every scan's code masked; d's scans are not changed.
func (d VoucherDetail) Masked() VoucherDetail {
	scans := make([]StaffScan, len(d.Scans))
	for i, s := range d.Scans {
		s.Code = MaskCode(s.Code)
		scans[i] = s
	}
	return VoucherDetail{Voucher: d.Voucher.Masked(), Scans: scans}
}

// VoucherDesk answers the staff read routes; it writes nothing.
type VoucherDesk struct{ repo VoucherReads }

func NewVoucherDesk(repo VoucherReads) *VoucherDesk { return &VoucherDesk{repo: repo} }

// ByID returns voucher id with its scans.
func (d *VoucherDesk) ByID(ctx context.Context, id int64) (VoucherDetail, error) {
	if id <= 0 {
		return VoucherDetail{}, errVoucherNotFound()
	}
	v, ok, err := d.repo.VoucherByID(ctx, id)
	return d.detail(ctx, v, ok, err)
}

// ByCode returns the voucher with this code (typed as a vendor would: NormalizeCode) and its scans.
func (d *VoucherDesk) ByCode(ctx context.Context, code string) (VoucherDetail, error) {
	code = NormalizeCode(code)
	if len(code) != CodeLen {
		return VoucherDetail{}, apperr.Validation(fmt.Sprintf("code must be %d characters", CodeLen))
	}
	v, ok, err := d.repo.VoucherByCode(ctx, code)
	return d.detail(ctx, v, ok, err)
}

func (d *VoucherDesk) detail(ctx context.Context, v Voucher, ok bool, err error) (VoucherDetail, error) {
	if err != nil {
		return VoucherDetail{}, err
	}
	if !ok {
		return VoucherDetail{}, errVoucherNotFound()
	}
	scans, err := d.repo.VoucherScans(ctx, v.ID)
	if err != nil {
		return VoucherDetail{}, err
	}
	if scans == nil {
		scans = []StaffScan{}
	}
	return VoucherDetail{Voucher: v, Scans: scans}, nil
}

// UserVouchers lists a user's vouchers newest first, as the app's list (limit clamped the same way).
func (d *VoucherDesk) UserVouchers(ctx context.Context, userID string, before int64, limit int) ([]Voucher, error) {
	switch {
	case userID == "" || len(userID) > MaxIDLen:
		return nil, apperr.Validation(fmt.Sprintf("user_id is required, at most %d bytes", MaxIDLen))
	case before < 0:
		return nil, apperr.Validation("before must be a voucher id")
	}
	if limit <= 0 || limit > MaxFeedLimit {
		limit = DefaultEntriesLimit
	}
	return d.repo.UserVouchers(ctx, userID, before, limit)
}

// Rewards lists the reward snapshots the backend sent, by reward_id after after; vendorID "" is all.
func (d *VoucherDesk) Rewards(ctx context.Context, vendorID, after string, limit int) ([]RewardSnapshot, error) {
	if vendorID != "" && !vendorIDPattern.MatchString(vendorID) {
		return nil, apperr.Validation("vendor_id must be 1-64 of A-Z a-z 0-9 _ -")
	}
	if len(after) > MaxIDLen {
		return nil, apperr.Validation(fmt.Sprintf("after must be at most %d bytes", MaxIDLen))
	}
	if limit <= 0 || limit > MaxFeedLimit {
		limit = DefaultEntriesLimit
	}
	return d.repo.RewardSnapshots(ctx, vendorID, after, limit)
}

// VendorStaff lists a vendor's staff list as the backend last sent it, active first.
func (d *VoucherDesk) VendorStaff(ctx context.Context, vendorID string) ([]VendorStaff, error) {
	if !vendorIDPattern.MatchString(vendorID) {
		return nil, apperr.Validation("vendor_id must be 1-64 of A-Z a-z 0-9 _ -")
	}
	return d.repo.VendorStaffOf(ctx, vendorID)
}

// ParseVoucherID reads a voucher id from a path; anything else is a voucher that does not exist.
func ParseVoucherID(s string) (int64, error) {
	id, err := strconv.ParseInt(s, 10, 64)
	if err != nil || id <= 0 {
		return 0, errVoucherNotFound()
	}
	return id, nil
}
