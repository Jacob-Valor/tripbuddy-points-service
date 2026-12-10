package ledger

import (
	"crypto/sha256"
	"fmt"
	"io"
	"strings"
	"time"

	"github.com/paperplanehq/tripbuddy-points-service/internal/earn"
)

// Vouchers (intent 0034, Spec §2.1–§2.2, §4.1, §4.3, §5.2, B.3): a user turns spendable points into
// a voucher, a vendor's staff redeem it once online, and points come back when it is cancelled,
// expires or the vendor closes. The tables are migrations 00014 and 00050.

// Voucher statuses and cancel reasons (the vouchers CHECKs).
const (
	VoucherIssued    = "issued"
	VoucherRedeemed  = "redeemed"
	VoucherCancelled = "cancelled"
	VoucherExpired   = "expired"
	VoucherRefused   = "refused"

	CancelByUser       = "user"
	CancelVendorClosed = "vendor_closed"
	CancelUserDeleted  = "user_deleted"

	SourceVoucher = "voucher"
	ReasonVoucher = "Voucher"
	// Refund reasons shown in history (Spec §2.2).
	ReasonVoucherCancelled    = "Voucher cancelled"
	ReasonVoucherExpired      = "Voucher expired unused"
	ReasonVoucherVendorClosed = "Voucher refunded: the shop closed"
	ReasonVoucherUserDeleted  = "Voucher refunded: account deleted"
)

// Scan results (the voucher_scans.result CHECK; Spec §2.1, B.3).
const (
	ScanRedeemed        = "redeemed"
	ScanAlreadyRedeemed = "already_redeemed"
	ScanUnknownCode     = "unknown_code"
	ScanWrongVendor     = "wrong_vendor"
	ScanNotStaff        = "not_staff"
	ScanVoucherClosed   = "voucher_closed"
	ScanBillTooLow      = "bill_too_low"
	ScanRedeemOff       = "redeem_off"
)

// Kill switches that stop redeems (Spec §6; stored keys since intent 0002, live from here).
const RedeemAllSwitch = "redeem.all"

// RedeemIssueSwitch stops voucher issue, the spend path (migration 00051, seeded on). It sits with
// the redeem keys because issue is the first half of a redemption: points out, voucher in.
const RedeemIssueSwitch = "redeem.issue"

func RedeemVendorSwitch(vendorID string) string { return "redeem.vendor." + vendorID }

// VoucherSettings are the Spec Appendix A "Spend" values.
type VoucherSettings struct {
	Valid        time.Duration // [30 days] from issue
	CancelWindow time.Duration // a user may cancel within [24 h] of issue
	RefundLock   time.Duration // refunds of cancelled or expired vouchers stay locked [24 h]
	VendorLimit  int           // [2] vouchers per user per vendor …
	VendorWindow time.Duration // … per [30 days]
}

var DefaultVoucherSettings = VoucherSettings{
	Valid:        30 * 24 * time.Hour,
	CancelWindow: 24 * time.Hour,
	RefundLock:   24 * time.Hour,
	VendorLimit:  2,
	VendorWindow: 30 * 24 * time.Hour,
}

// Reward is a reward snapshot the backend sent (reward.upserted); the backend owns the catalogue (T9).
type Reward struct {
	RewardID          string     `json:"reward_id"`
	VendorID          string     `json:"vendor_id"`
	CostPoints        int        `json:"cost_points"`
	FaceValueLAK      int64      `json:"face_value_lak"`
	TripbuddyShareLAK int64      `json:"tripbuddy_share_lak"`
	FundedBy          string     `json:"funded_by"`
	MinBillLAK        int64      `json:"min_bill_lak"`
	MinAge            int        `json:"min_age"`
	StockLimit        *int       `json:"stock_limit"`
	HiddenFrom        *time.Time `json:"hidden_from"`
}

// Voucher is one issued voucher. Code is the QR content and the backup code.
type Voucher struct {
	ID                int64      `json:"id"`
	UserID            string     `json:"user_id"`
	RewardID          string     `json:"reward_id"`
	VendorID          string     `json:"vendor_id"`
	Code              string     `json:"code"`
	CostPoints        int        `json:"cost_points"`
	FaceValueLAK      int64      `json:"face_value_lak"`
	TripbuddyShareLAK int64      `json:"tripbuddy_share_lak"`
	FundedBy          string     `json:"funded_by"`
	MinBillLAK        int64      `json:"min_bill_lak"`
	SpendEntryID      int64      `json:"spend_entry_id"`
	IssuedAt          time.Time  `json:"issued_at"`
	ExpiresAt         time.Time  `json:"expires_at"`
	Status            string     `json:"status"`
	ClosedAt          *time.Time `json:"closed_at"`
	CancelReason      string     `json:"cancel_reason,omitempty"`
	RefundEntryID     *int64     `json:"refund_entry_id"`
	BillAmountLAK     *int64     `json:"bill_amount_lak"`
	RedeemedAt        *time.Time `json:"redeemed_at"`
}

// VoucherRuleKey is the 00014 key of a voucher's spend or refund entry: voucher:{id}:{type}:{user}:1
// (seq is always 1, so a second spend or refund of one voucher is refused, Spec §4.3).
func VoucherRuleKey(voucherID int64, entryType, userID string) string {
	return fmt.Sprintf("%s:%d:%s:%s:1", SourceVoucher, voucherID, entryType, userID)
}

// Crockford base32 without I, L, O, U (the vouchers.code CHECK): 32 symbols, so a random byte's low
// five bits pick one uniformly.
const codeAlphabet = "0123456789ABCDEFGHJKMNPQRSTVWXYZ"

// CodeLen is the length of a voucher code.
const CodeLen = 10

// NewVoucherCode reads CodeLen random bytes from r (crypto/rand in production).
func NewVoucherCode(r io.Reader) (string, error) {
	var b [CodeLen]byte
	if _, err := io.ReadFull(r, b[:]); err != nil {
		return "", fmt.Errorf("voucher code: %w", err)
	}
	for i := range b {
		b[i] = codeAlphabet[b[i]&31]
	}
	return string(b[:]), nil
}

// NormalizeCode reads a typed backup code the Crockford way: case-insensitive, hyphens and spaces
// ignored, O read as 0 and I or L as 1, so a code read aloud or misread still matches.
func NormalizeCode(s string) string {
	var b strings.Builder
	for _, c := range strings.ToUpper(s) {
		switch c {
		case ' ', '-':
			continue
		case 'O':
			c = '0'
		case 'I', 'L':
			c = '1'
		}
		b.WriteRune(c)
	}
	return b.String()
}

// Issue refusals (Spec §2.1, §4.1), answered as errors; the order below is the order they are checked.
const (
	CodeIssuePaused         = "ISSUE_PAUSED" // redeem.issue is off; a replayed request_id still gets its voucher
	CodeRewardNotFound      = "REWARD_NOT_FOUND"
	CodeRewardUnavailable   = "REWARD_UNAVAILABLE"
	CodeUserBanned          = "USER_BANNED"
	CodeNotEligible         = "NOT_ELIGIBLE"
	CodeOwnVenue            = "OWN_VENUE"
	CodeOutOfStock          = "OUT_OF_STOCK"
	CodeVendorLimit         = "VENDOR_LIMIT_REACHED"
	CodeInsufficientPoints  = "INSUFFICIENT_POINTS"
	CodeRequestReused       = "REQUEST_ID_REUSED"
	CodeVoucherNotFound     = "VOUCHER_NOT_FOUND"
	CodeVoucherClosed       = "VOUCHER_CLOSED"
	CodeCancelWindowExpired = "CANCEL_WINDOW_EXPIRED"
	CodeScanReused          = "SCAN_ID_REUSED"
	CodeDeletionPending     = "DELETION_PENDING"
	CodeUnderAge            = "UNDER_AGE"
	CodeAgeUnknown          = "AGE_UNKNOWN"
)

// IssueState is what the issue transaction read under the wallet and reward locks.
type IssueState struct {
	// UserRefusal is Service.SpendRefusal's outcome: "" or user_banned, not_eligible,
	// deletion_pending, under_age, age_unknown (account lifecycle, intents 0052-0054).
	UserRefusal   string
	VendorStaff   bool // the user is active staff of the reward's vendor
	LiveOfReward  int  // issued or redeemed vouchers of the reward
	VendorRecent  int  // the user's issued or redeemed vouchers at the vendor inside VendorWindow
	Spendable     int  // balance − locked, never below 0 (Spec B.2)
	RewardMissing bool
}

// IssueRefusal is the code that refuses the issue, or "" when the voucher may be issued. The
// user's own state (ban first, T41) wins over the reward's limits.
func (s VoucherSettings) IssueRefusal(r Reward, st IssueState, now time.Time) string {
	switch {
	case st.RewardMissing:
		return CodeRewardNotFound
	case r.HiddenFrom != nil && !now.Before(*r.HiddenFrom):
		return CodeRewardUnavailable
	case st.UserRefusal != "":
		return userRefusalCodes[st.UserRefusal]
	case st.VendorStaff:
		return CodeOwnVenue
	case r.StockLimit != nil && st.LiveOfReward >= *r.StockLimit:
		return CodeOutOfStock
	case st.VendorRecent >= s.VendorLimit:
		return CodeVendorLimit
	case st.Spendable < r.CostPoints:
		return CodeInsufficientPoints
	}
	return ""
}

// userRefusalCodes maps SpendRefusal's outcomes to the issue's error codes.
var userRefusalCodes = map[string]string{
	earn.OutcomeUserBanned:      CodeUserBanned,
	earn.OutcomeNotEligible:     CodeNotEligible,
	earn.OutcomeDeletionPending: CodeDeletionPending,
	earn.OutcomeUnderAge:        CodeUnderAge,
	earn.OutcomeAgeUnknown:      CodeAgeUnknown,
}

// ScanState is what the redeem transaction read for one scan.
type ScanState struct {
	RedeemOff bool // redeem.all or redeem.vendor.<vendor> is off
	Staff     bool // the scanning user is active staff of the scan's vendor
	Found     bool // a voucher has the code
	Voucher   Voucher
}

// ScanResult decides one scan received at receivedAt (server time; the phone's clock is recorded
// only, Spec §2.3). Phase 1a is online only: a voucher past its expiry is closed even when the job
// has not marked it yet.
func ScanResult(st ScanState, vendorID string, bill int64, receivedAt time.Time) string {
	v := st.Voucher
	switch {
	case st.RedeemOff:
		return ScanRedeemOff
	case !st.Staff:
		return ScanNotStaff
	case !st.Found:
		return ScanUnknownCode
	case v.VendorID != vendorID:
		return ScanWrongVendor
	case v.Status == VoucherRedeemed:
		return ScanAlreadyRedeemed
	case v.Status != VoucherIssued || !receivedAt.Before(v.ExpiresAt):
		return ScanVoucherClosed
	case bill < v.MinBillLAK:
		return ScanBillTooLow
	}
	return ScanRedeemed
}

// requestHash is the SHA-256 of a request's fields joined by newlines, so a reused id with another
// body is told apart from a retry.
func requestHash(fields ...string) []byte {
	sum := sha256.Sum256([]byte(strings.Join(fields, "\n")))
	return sum[:]
}
