package ledger

import (
	"bytes"
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"io"
	"strconv"
	"strings"
	"time"

	"github.com/paperplanehq/tripbuddy-points-service/internal/earn"

	"github.com/paperplanehq/tripbuddy-points-service/internal/platform/apperr"
)

// VoucherRepo is the vouchers' storage port; internal/ledger/pgrepo implements it.
type VoucherRepo interface {
	// InVoucherTx runs fn in one write transaction; fn's error rolls it back.
	InVoucherTx(ctx context.Context, fn func(VoucherTx) error) error
	// UserVouchers lists up to limit of a user's vouchers newest first, id < before when before > 0.
	UserVouchers(ctx context.Context, userID string, before int64, limit int) ([]Voucher, error)
	// ExpiredOpenVouchers lists up to limit issued vouchers with expires_at <= now and id > after, by id.
	ExpiredOpenVouchers(ctx context.Context, now time.Time, after int64, limit int) ([]int64, error)
}

// VoucherTx is one voucher write transaction: the ledger writes (PostEntry) plus the voucher rows.
type VoucherTx interface {
	Tx
	// LockReward reads the reward snapshot FOR UPDATE; ok is false when none has that id.
	LockReward(ctx context.Context, rewardID string) (r Reward, ok bool, err error)
	VendorStaffActive(ctx context.Context, vendorID, userID string) (bool, error)
	CountLiveVouchers(ctx context.Context, rewardID string) (int, error)
	CountUserVendorVouchers(ctx context.Context, userID, vendorID string, since time.Time) (int, error)
	// LockedPoints is the user's points still locked at now (as GET /wallet).
	LockedPoints(ctx context.Context, userID string, now time.Time) (int, error)
	NextVoucherID(ctx context.Context) (int64, error)
	InsertVoucher(ctx context.Context, v Voucher) (Voucher, error)
	// IssueRequest returns the voucher a request_id already issued and that request's body hash.
	IssueRequest(ctx context.Context, userID, requestID string) (v Voucher, sha []byte, ok bool, err error)
	InsertIssueRequest(ctx context.Context, userID, requestID string, sha []byte, voucherID int64, at time.Time) error
	// GetVoucher reads a voucher without a lock; LockVoucher reads it FOR UPDATE.
	GetVoucher(ctx context.Context, id int64) (Voucher, bool, error)
	LockVoucher(ctx context.Context, id int64) (Voucher, bool, error)
	LockVoucherByCode(ctx context.Context, code string) (Voucher, bool, error)
	CloseVoucher(ctx context.Context, c VoucherClose) (Voucher, error)
	RedeemVoucher(ctx context.Context, id int64, s Scan) (Voucher, error)
	VoucherScan(ctx context.Context, scanID string) (Scan, bool, error)
	// InsertVoucherScan returns false when the scan_id is already stored (a concurrent retry).
	InsertVoucherScan(ctx context.Context, s Scan) (bool, error)
	// OpenWriteOff is the user's fraud write-offs minus what refunds already recovered (Spec §2.2).
	OpenWriteOff(ctx context.Context, userID string) (int, error)
	RecoveryBySource(ctx context.Context, source string) (int, error)
	InsertRecovery(ctx context.Context, userID, source string, amount int, at time.Time) error
	ApplyRewardSnapshot(ctx context.Context, r RewardSnapshot) (bool, error)
	ApplyVendorStaff(ctx context.Context, s VendorStaff) (bool, error)
	OpenVouchersOfVendor(ctx context.Context, vendorID string) ([]int64, error)
	OpenVouchersOfUser(ctx context.Context, userID string) ([]int64, error)
}

// VoucherClose closes an issued voucher (cancel, expire, refuse), with its refund entry when one
// was written.
type VoucherClose struct {
	ID            int64
	Status        string
	ClosedAt      time.Time
	CancelReason  string
	RefundEntryID int64
}

// Scan is one voucher_scans row: one per scan_id, refused and duplicate ones too.
type Scan struct {
	ScanID        string     `json:"scan_id"`
	RequestSHA256 []byte     `json:"-"`
	Code          string     `json:"-"`
	VoucherID     *int64     `json:"voucher_id"`
	VendorID      string     `json:"vendor_id"`
	StaffUserID   string     `json:"-"`
	DeviceID      string     `json:"-"`
	BillAmountLAK *int64     `json:"bill_amount_lak"`
	ScannedAt     *time.Time `json:"scanned_at"`
	ReceivedAt    time.Time  `json:"received_at"`
	Result        string     `json:"result"`
}

// RewardSnapshot and VendorStaff are snapshots stored under a per-row version guard (T37).
type RewardSnapshot struct {
	Reward
	Version   int64     `json:"version"`
	UpdatedAt time.Time `json:"updated_at"`
}

type VendorStaff struct {
	VendorID  string    `json:"vendor_id"`
	UserID    string    `json:"user_id"`
	Active    bool      `json:"active"`
	Version   int64     `json:"version"`
	UpdatedAt time.Time `json:"updated_at"`
}

// IssueRequest is POST /vouchers. RequestID is one UUID per tap, so a retry returns the same voucher.
type IssueRequest struct {
	UserID    string
	RequestID string
	RewardID  string
	DeviceID  string // app install id (Spec §3.0)
}

// IssueResult is the issued voucher; Duplicate when the request_id had issued it before.
type IssueResult struct {
	Voucher   Voucher
	Duplicate bool
}

// RedeemRequest is one scan from vendor mode; StaffUserID is the token's user, never the body's.
type RedeemRequest struct {
	ScanID        string
	VendorID      string
	StaffUserID   string
	Code          string
	BillAmountLAK int64
	ScannedAt     *time.Time
	DeviceID      string
}

// RedeemResult is the stored answer of a scan; Duplicate when the scan_id was answered before.
type RedeemResult struct {
	Scan      Scan     `json:"scan"`
	Voucher   *Voucher `json:"voucher,omitempty"`
	Duplicate bool     `json:"duplicate"`
}

// Vouchers runs the voucher writes on top of the ledger's PostEntry.
type Vouchers struct {
	svc      *Service
	repo     VoucherRepo
	switches Switches
	settings VoucherSettings
	rand     io.Reader
	now      func() time.Time
}

// NewVouchers wires the voucher service; rnd nil = crypto/rand, now nil = time.Now.
func NewVouchers(svc *Service, repo VoucherRepo, switches Switches, s VoucherSettings, rnd io.Reader, now func() time.Time) *Vouchers {
	if rnd == nil {
		rnd = rand.Reader
	}
	if now == nil {
		now = time.Now
	}
	return &Vouchers{svc: svc, repo: repo, switches: switches, settings: s, rand: rnd, now: now}
}

// Issue spends cost_points from the user's spendable points and issues one voucher (Spec §2.1), all
// in one transaction under the wallet lock and the reward lock. With redeem.issue off a new request
// is refused with ISSUE_PAUSED; a replayed request_id still gets the voucher it already issued.
func (x *Vouchers) Issue(ctx context.Context, r IssueRequest) (IssueResult, error) {
	if r.UserID == "" {
		return IssueResult{}, apperr.Validation("user is required")
	}
	if !isUUID(r.RequestID) {
		return IssueResult{}, apperr.Validation("request_id must be a UUID")
	}
	if r.RewardID == "" || len(r.RewardID) > MaxIDLen {
		return IssueResult{}, apperr.Validation(fmt.Sprintf("reward_id is required, at most %d bytes", MaxIDLen))
	}
	if len(r.DeviceID) > MaxIDLen {
		return IssueResult{}, apperr.Validation(fmt.Sprintf("device_id must be at most %d bytes", MaxIDLen))
	}
	sha := requestHash(r.RewardID, r.DeviceID)
	// Read before the transaction, as the earn and redeem switches: a switch applies to requests
	// received after its change commits.
	off, err := x.switches.Off(ctx, RedeemIssueSwitch)
	if err != nil {
		return IssueResult{}, err
	}
	var res IssueResult
	err = x.repo.InVoucherTx(ctx, func(tx VoucherTx) error {
		w, err := tx.LockWallet(ctx, r.UserID)
		if err != nil {
			return err
		}
		prior, priorSHA, ok, err := tx.IssueRequest(ctx, r.UserID, r.RequestID)
		if err != nil {
			return err
		}
		if ok {
			if !bytes.Equal(priorSHA, sha) {
				return apperr.New(apperr.Invalid, CodeRequestReused, "request_id was used for another request")
			}
			res = IssueResult{Voucher: prior, Duplicate: true}
			return nil
		}
		if len(off) > 0 {
			return apperr.New(apperr.Conflict, CodeIssuePaused, "Getting new vouchers is paused; try again later")
		}
		now := x.now().UTC() // after the lock: see applyPost
		v, err := x.issue(ctx, tx, r, w, now)
		if err != nil {
			return err
		}
		res.Voucher = v
		return tx.InsertIssueRequest(ctx, r.UserID, r.RequestID, sha, v.ID, now)
	})
	return res, err
}

func (x *Vouchers) issue(ctx context.Context, tx VoucherTx, r IssueRequest, w Wallet, now time.Time) (Voucher, error) {
	reward, found, err := tx.LockReward(ctx, r.RewardID)
	if err != nil {
		return Voucher{}, err
	}
	st := IssueState{RewardMissing: !found}
	if found {
		if st, err = x.issueState(ctx, tx, r.UserID, reward, w, now); err != nil {
			return Voucher{}, err
		}
	}
	if code := x.settings.IssueRefusal(reward, st, now); code != "" {
		return Voucher{}, issueError(code)
	}
	id, err := tx.NextVoucherID(ctx)
	if err != nil {
		return Voucher{}, err
	}
	code, err := NewVoucherCode(x.rand)
	if err != nil {
		return Voucher{}, err
	}
	posted, err := x.svc.PostEntry(ctx, tx, NewEntry{
		UserID: r.UserID, Type: TypeSpend, Amount: -reward.CostPoints, RuleKey: VoucherRuleKey(id, TypeSpend, r.UserID),
		FundedBy: FundedTripbuddy, Reason: ReasonVoucher, SourceType: SourceVoucher, SourceID: strconv.FormatInt(id, 10),
		DeviceID: r.DeviceID,
	})
	if err != nil {
		return Voucher{}, err
	}
	if posted.Duplicate { // the id is fresh from the sequence, so its key cannot exist
		return Voucher{}, fmt.Errorf("voucher %d: spend entry already posted", id)
	}
	return tx.InsertVoucher(ctx, Voucher{
		ID: id, UserID: r.UserID, RewardID: reward.RewardID, VendorID: reward.VendorID, Code: code,
		CostPoints: reward.CostPoints, FaceValueLAK: reward.FaceValueLAK, TripbuddyShareLAK: reward.TripbuddyShareLAK,
		FundedBy: reward.FundedBy, MinBillLAK: reward.MinBillLAK, SpendEntryID: posted.Entry.ID,
		IssuedAt: now, ExpiresAt: now.Add(x.settings.Valid), Status: VoucherIssued,
	})
}

// issueState reads, under the wallet and reward locks, everything IssueRefusal decides on. The
// user's state (ban, eligibility, deletion, age on the Lao day) is read after the wallet lock, so a
// spend that starts after a ban commits is refused (docs/events.md §6).
func (x *Vouchers) issueState(ctx context.Context, tx VoucherTx, userID string, r Reward, w Wallet, now time.Time) (IssueState, error) {
	var st IssueState
	var err error
	if st.UserRefusal, err = x.svc.SpendRefusal(ctx, tx, userID, r.MinAge, earn.LaoDay(now)); err != nil {
		return st, err
	}
	if st.VendorStaff, err = tx.VendorStaffActive(ctx, r.VendorID, userID); err != nil {
		return st, err
	}
	if st.LiveOfReward, err = tx.CountLiveVouchers(ctx, r.RewardID); err != nil {
		return st, err
	}
	if st.VendorRecent, err = tx.CountUserVendorVouchers(ctx, userID, r.VendorID, now.Add(-x.settings.VendorWindow)); err != nil {
		return st, err
	}
	locked, err := tx.LockedPoints(ctx, userID, now)
	if err != nil {
		return st, err
	}
	st.Spendable = max(w.Balance-locked, 0)
	return st, nil
}

func issueError(code string) error {
	switch code {
	case CodeRewardNotFound:
		return apperr.New(apperr.NotFound, code, "No reward has this id")
	case CodeRewardUnavailable:
		return apperr.New(apperr.Conflict, code, "This reward is no longer available")
	case CodeUserBanned:
		return apperr.New(apperr.Forbidden, code, "A banned account cannot spend points")
	case CodeNotEligible:
		return apperr.New(apperr.Forbidden, code, "This account cannot use Buddy Points")
	case CodeDeletionPending:
		return apperr.New(apperr.Forbidden, code, "This account is being deleted")
	case CodeUnderAge:
		return apperr.New(apperr.Forbidden, code, "This reward is not available at your age")
	case CodeAgeUnknown:
		return apperr.New(apperr.Forbidden, code, "Add your date of birth to get this reward")
	case CodeOwnVenue:
		return apperr.New(apperr.Forbidden, code, "Staff cannot redeem rewards at their own venue")
	case CodeOutOfStock:
		return apperr.New(apperr.Conflict, code, "This reward is out of stock")
	case CodeVendorLimit:
		return apperr.New(apperr.Conflict, code, "Voucher limit for this vendor reached; try again later")
	case CodeInsufficientPoints:
		return apperr.New(apperr.Conflict, code, "Not enough spendable points")
	}
	return fmt.Errorf("unknown issue refusal %q", code)
}

// Cancel is the user's own cancel within the cancel window (Spec §2.2): the points come back
// locked for RefundLock. Cancelling an already cancelled voucher returns it unchanged.
func (x *Vouchers) Cancel(ctx context.Context, userID string, voucherID int64) (Voucher, error) {
	var out Voucher
	err := x.repo.InVoucherTx(ctx, func(tx VoucherTx) error {
		if _, err := tx.LockWallet(ctx, userID); err != nil {
			return err
		}
		v, ok, err := tx.LockVoucher(ctx, voucherID)
		if err != nil {
			return err
		}
		if !ok || v.UserID != userID {
			return apperr.New(apperr.NotFound, CodeVoucherNotFound, "No voucher of yours has this id")
		}
		if v.Status == VoucherCancelled && v.CancelReason == CancelByUser {
			out = v
			return nil
		}
		if v.Status != VoucherIssued {
			return apperr.New(apperr.Conflict, CodeVoucherClosed, "This voucher is "+v.Status)
		}
		now := x.now().UTC()
		if now.After(v.IssuedAt.Add(x.settings.CancelWindow)) {
			return apperr.New(apperr.Conflict, CodeCancelWindowExpired, "A voucher can be cancelled only within 24 hours of getting it")
		}
		out, err = x.svc.refundVoucher(ctx, tx, v, VoucherClose{Status: VoucherCancelled, CancelReason: CancelByUser, ClosedAt: now},
			ReasonVoucherCancelled, x.settings.RefundLock)
		return err
	})
	return out, err
}

// refund closes v and gives its points back in the caller's transaction, which holds v's wallet
// lock and v's row lock (Spec §2.2): first the open fraud write-off is paid down (recorded in
// write_off_recoveries), then the rest is one refund entry, locked for lock when lock > 0.
func (s *Service) refundVoucher(ctx context.Context, tx VoucherTx, v Voucher, c VoucherClose, reason string, lock time.Duration) (Voucher, error) {
	key := VoucherRuleKey(v.ID, TypeRefund, v.UserID)
	recovered, err := tx.RecoveryBySource(ctx, key)
	if err != nil {
		return Voucher{}, err
	}
	if recovered == 0 { // a retry finds its recovery and does not pay down twice
		open, err := tx.OpenWriteOff(ctx, v.UserID)
		if err != nil {
			return Voucher{}, err
		}
		if recovered = min(max(open, 0), v.CostPoints); recovered > 0 {
			if err := tx.InsertRecovery(ctx, v.UserID, key, recovered, c.ClosedAt); err != nil {
				return Voucher{}, err
			}
		}
	}
	if back := v.CostPoints - recovered; back > 0 {
		e := NewEntry{
			UserID: v.UserID, Type: TypeRefund, Amount: back, RuleKey: key, FundedBy: FundedTripbuddy,
			ReversesEntryID: v.SpendEntryID, Reason: reason, SourceType: SourceVoucher, SourceID: strconv.FormatInt(v.ID, 10),
		}
		if lock > 0 {
			until := c.ClosedAt.Add(lock)
			e.SpendableAfter = &until
		}
		posted, err := s.PostEntry(ctx, tx, e)
		if err != nil {
			return Voucher{}, err
		}
		c.RefundEntryID = posted.Entry.ID
	}
	c.ID = v.ID
	return tx.CloseVoucher(ctx, c)
}

// Redeem answers one scan (Spec §2.1, B.3): every scan_id is stored once with its result, and a
// repeated scan_id gets the stored answer. Only a "redeemed" result changes the voucher; a redeem
// writes no ledger entry (the points left at issue).
func (x *Vouchers) Redeem(ctx context.Context, r RedeemRequest) (RedeemResult, error) {
	if err := validateRedeem(&r); err != nil {
		return RedeemResult{}, err
	}
	scanned := ""
	if r.ScannedAt != nil {
		scanned = r.ScannedAt.UTC().Format(time.RFC3339Nano)
	}
	sha := requestHash(r.VendorID, r.StaffUserID, r.Code, strconv.FormatInt(r.BillAmountLAK, 10), scanned, r.DeviceID)
	// Read before the transaction, as the earn switches: a switch applies to scans received after
	// its change commits.
	off, err := x.switches.Off(ctx, RedeemAllSwitch, RedeemVendorSwitch(r.VendorID))
	if err != nil {
		return RedeemResult{}, err
	}
	var res RedeemResult
	err = x.repo.InVoucherTx(ctx, func(tx VoucherTx) error {
		stored, ok, err := x.storedScan(ctx, tx, r.ScanID, sha)
		if err != nil || ok {
			res = stored
			return err
		}
		st, err := scanState(ctx, tx, r, len(off) > 0)
		if err != nil {
			return err
		}
		res, err = x.answerScan(ctx, tx, r, sha, st)
		return err
	})
	return res, err
}

// scanState reads what ScanResult decides on; the voucher is locked only for a staff scan while
// redeeming is on.
func scanState(ctx context.Context, tx VoucherTx, r RedeemRequest, redeemOff bool) (ScanState, error) {
	st := ScanState{RedeemOff: redeemOff}
	if redeemOff {
		return st, nil
	}
	var err error
	if st.Staff, err = tx.VendorStaffActive(ctx, r.VendorID, r.StaffUserID); err != nil || !st.Staff {
		return st, err
	}
	st.Voucher, st.Found, err = tx.LockVoucherByCode(ctx, r.Code)
	return st, err
}

// answerScan stores the scan with its result and, on "redeemed", redeems the voucher. Only a
// redeemed scan carries the voucher: any other result is for staff who may not redeem it (another
// vendor's, or not redeemable now), so they get the result alone, never its owner or code.
func (x *Vouchers) answerScan(ctx context.Context, tx VoucherTx, r RedeemRequest, sha []byte, st ScanState) (RedeemResult, error) {
	now := x.now().UTC()
	s := Scan{
		ScanID: r.ScanID, RequestSHA256: sha, Code: r.Code, VendorID: r.VendorID, StaffUserID: r.StaffUserID,
		DeviceID: r.DeviceID, ScannedAt: r.ScannedAt, ReceivedAt: now, Result: ScanResult(st, r.VendorID, r.BillAmountLAK, now),
	}
	if st.Found {
		s.VoucherID = &st.Voucher.ID
	}
	if s.Result == ScanRedeemed {
		bill := r.BillAmountLAK
		s.BillAmountLAK = &bill
	}
	inserted, err := tx.InsertVoucherScan(ctx, s)
	if err != nil {
		return RedeemResult{}, err
	}
	if !inserted { // a concurrent retry stored it first
		res, _, err := x.storedScan(ctx, tx, r.ScanID, sha)
		return res, err
	}
	res := RedeemResult{Scan: answered(s)}
	if s.Result == ScanRedeemed {
		v, err := tx.RedeemVoucher(ctx, st.Voucher.ID, s)
		if err != nil {
			return RedeemResult{}, err
		}
		res.Voucher = &v
	}
	return res, nil
}

// storedScan returns the stored answer of scanID: the same body is a retry, another body is refused.
// As in answerScan, only a redeemed scan carries its voucher.
func (x *Vouchers) storedScan(ctx context.Context, tx VoucherTx, scanID string, sha []byte) (RedeemResult, bool, error) {
	s, ok, err := tx.VoucherScan(ctx, scanID)
	if err != nil || !ok {
		return RedeemResult{}, false, err
	}
	if !bytes.Equal(s.RequestSHA256, sha) {
		return RedeemResult{}, false, apperr.New(apperr.Invalid, CodeScanReused, "scan_id was used for another scan")
	}
	res := RedeemResult{Scan: answered(s), Duplicate: true}
	if s.Result == ScanRedeemed && s.VoucherID != nil {
		v, found, err := tx.LockVoucher(ctx, *s.VoucherID)
		if err != nil {
			return res, true, err
		}
		if found {
			res.Voucher = &v
		}
	}
	return res, true, nil
}

// answered is the scan as staff see it: the stored row keeps the voucher it matched, but only a
// redeemed scan names it (the others are for staff who may not redeem it).
func answered(s Scan) Scan {
	if s.Result != ScanRedeemed {
		s.VoucherID = nil
	}
	return s
}

// MaxBillLAK bounds a bill so it stays far inside bigint and a typo cannot pass as a real bill.
const MaxBillLAK int64 = 1_000_000_000

func validateRedeem(r *RedeemRequest) error {
	switch {
	case !isUUID(r.ScanID):
		return apperr.Validation("scan_id must be a UUID")
	case r.VendorID == "" || len(r.VendorID) > 64:
		return apperr.Validation("vendor_id is required, at most 64 bytes")
	case r.StaffUserID == "":
		return apperr.Validation("user is required")
	case r.BillAmountLAK <= 0 || r.BillAmountLAK > MaxBillLAK:
		return apperr.Validation("bill_amount_lak must be between 1 and 1000000000")
	case len(r.DeviceID) > MaxIDLen:
		return apperr.Validation(fmt.Sprintf("device_id must be at most %d bytes", MaxIDLen))
	}
	r.Code = NormalizeCode(r.Code)
	if r.Code == "" || len(r.Code) > 64 {
		return apperr.Validation("code is required, at most 64 characters")
	}
	return nil
}

// UserVouchers is the app's voucher list (GET /vouchers), newest first.
func (x *Vouchers) UserVouchers(ctx context.Context, userID string, before int64, limit int) ([]Voucher, error) {
	if before < 0 {
		return nil, apperr.Validation("before must be a voucher id")
	}
	if limit <= 0 || limit > MaxFeedLimit {
		limit = DefaultEntriesLimit
	}
	return x.repo.UserVouchers(ctx, userID, before, limit)
}

// ExpiryBatchSize is how many expired vouchers one read returns; each is its own transaction.
const ExpiryBatchSize = 200

// ExpireRun is the voucher expiry job's summary.
type ExpireRun struct {
	Expired       int
	VoucherPoints int64 // the expired vouchers' cost; a part may have paid down open write-offs instead of a refund
	Skipped       int   // already closed when locked (redeemed or cancelled in between)
	Failed        []ExpireFailure
}

// ExpireFailure is one voucher whose expiry transaction failed and rolled back; it stays open.
type ExpireFailure struct {
	VoucherID int64
	Err       error
}

// ExpireVouchers closes every issued voucher past its expiry (Spec §2.2): status expired, points
// back locked for RefundLock. One transaction per voucher (wallet lock, then voucher lock), so a
// stop part-way leaves every voucher either open or fully expired; a rerun continues. A voucher
// whose transaction fails is recorded in Failed and the run goes on, so one voucher that always
// fails cannot hold back every later one; the caller reports the failures.
func (x *Vouchers) ExpireVouchers(ctx context.Context, maxVouchers int) (ExpireRun, error) {
	var run ExpireRun
	if maxVouchers <= 0 {
		return run, errors.New("ledger: max vouchers must be > 0")
	}
	now := x.now().UTC()
	var after int64
	for left := maxVouchers; left > 0; left = maxVouchers - run.Expired - run.Skipped - len(run.Failed) {
		ids, err := x.repo.ExpiredOpenVouchers(ctx, now, after, min(ExpiryBatchSize, left))
		if err != nil || len(ids) == 0 {
			return run, err
		}
		for _, id := range ids {
			if err := ctx.Err(); err != nil { // stopped: the rest is not a voucher failure
				return run, err
			}
			after = id
			v, done, err := x.expireOne(ctx, id)
			switch {
			case err != nil:
				run.Failed = append(run.Failed, ExpireFailure{VoucherID: id, Err: err})
			case !done:
				run.Skipped++
			default:
				run.Expired++
				run.VoucherPoints += int64(v.CostPoints)
			}
		}
	}
	return run, nil
}

// expireOne expires voucher id and refunds it, locked for RefundLock, in one transaction; done is
// false when it was no longer issued once locked (redeemed or cancelled since the list).
func (x *Vouchers) expireOne(ctx context.Context, id int64) (Voucher, bool, error) {
	var out Voucher
	done := false
	err := x.repo.InVoucherTx(ctx, func(tx VoucherTx) error {
		v, ok, err := lockForClose(ctx, tx, id)
		if err != nil || !ok || v.Status != VoucherIssued {
			return err
		}
		// Listed as expired at the run's start, so now is past expires_at (the 00014 CHECK).
		c := VoucherClose{Status: VoucherExpired, ClosedAt: x.now().UTC()}
		if out, err = x.svc.refundVoucher(ctx, tx, v, c, ReasonVoucherExpired, x.settings.RefundLock); err != nil {
			return err
		}
		done = true
		return nil
	})
	return out, done, err
}

// lockForClose locks voucher id's wallet, then the voucher (the order every voucher write keeps, so
// a cancel and a close cannot deadlock). The owner is read first without a lock: it never changes.
func lockForClose(ctx context.Context, tx VoucherTx, id int64) (Voucher, bool, error) {
	v, ok, err := tx.GetVoucher(ctx, id)
	if err != nil || !ok {
		return v, ok, err
	}
	if _, err := tx.LockWallet(ctx, v.UserID); err != nil {
		return Voucher{}, false, err
	}
	return tx.LockVoucher(ctx, id)
}

func isUUID(s string) bool {
	if len(s) != 36 {
		return false
	}
	for i, c := range s {
		switch i {
		case 8, 13, 18, 23:
			if c != '-' {
				return false
			}
		default:
			if !strings.ContainsRune("0123456789abcdefABCDEF", c) {
				return false
			}
		}
	}
	return true
}
