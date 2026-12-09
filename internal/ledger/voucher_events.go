package ledger

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"time"

	"github.com/paperplanehq/tripbuddy-points-service/internal/platform/apperr"
)

// Snapshot events from tripbuddy-backend, which owns rewards, vendors and their staff lists (T9:
// backend owns the catalogue and vendors, points owns balances and vouchers; docs/events.md §10).
const (
	EventRewardUpserted     = "reward.upserted"
	EventVendorStaffChanged = "vendor.staff_changed"
	EventVendorClosed       = "vendor.closed"
	OutcomeVouchersRefunded = "vouchers_refunded"

	// The reward_snapshots CHECK allows 13-99, but points holds only the 13th and 18th birthdays
	// (intent 0041), so a higher age could not be checked at spend: refuse it at the snapshot.
	minRewardAge, maxRewardAge = 13, 18
	maxRewardCostPoints        = 1_000_000
	maxRewardFaceValueLAK      = int64(1_000_000_000)
)

// fundedByPattern is the reward_snapshots.funded_by CHECK.
var fundedByPattern = regexp.MustCompile(`^(tripbuddy|vendor_split|sponsor:[A-Za-z0-9_-]{1,64})$`)

// vendorIDPattern keeps a vendor id usable in its kill switch key (redeem.vendor.<id>).
var vendorIDPattern = regexp.MustCompile(`^[A-Za-z0-9_-]{1,64}$`)

// RewardEvent is the data of reward.upserted: the whole snapshot, never a patch. A reward the
// vendor withdraws, or of a vendor that gave notice, is sent again with hidden_from set (Spec §2.1,
// §5.2): no new vouchers from then, issued ones stay valid.
type RewardEvent struct {
	RewardID          string     `json:"reward_id"`
	VendorID          string     `json:"vendor_id"`
	CostPoints        int        `json:"cost_points"`
	FaceValueLAK      int64      `json:"face_value_lak"`
	TripbuddyShareLAK *int64     `json:"tripbuddy_share_lak"`
	FundedBy          string     `json:"funded_by"`
	MinBillLAK        *int64     `json:"min_bill_lak"`
	MinAge            int        `json:"min_age"`
	StockLimit        *int       `json:"stock_limit"`
	HiddenFrom        *time.Time `json:"hidden_from"`
	Version           int64      `json:"version"`
}

// VendorStaffEvent is the data of vendor.staff_changed: one person on or off one vendor's list.
type VendorStaffEvent struct {
	VendorID string `json:"vendor_id"`
	UserID   string `json:"user_id"`
	Active   *bool  `json:"active"`
	Version  int64  `json:"version"`
}

// VendorClosedEvent is the data of vendor.closed: the vendor closed suddenly (Spec §5.2).
type VendorClosedEvent struct {
	VendorID string `json:"vendor_id"`
}

func init() {
	eventTypes[EventRewardUpserted] = (*Service).prepareReward
	eventTypes[EventVendorStaffChanged] = (*Service).prepareVendorStaff
	eventTypes[EventVendorClosed] = (*Service).prepareVendorClosed
}

func voucherTx(tx Tx) (VoucherTx, error) {
	vt, ok := tx.(VoucherTx)
	if !ok {
		return nil, errors.New("ledger: this storage does not keep vouchers")
	}
	return vt, nil
}

// ValidateReward checks reward.upserted data against the reward_snapshots CHECKs, so a bad
// snapshot is a 422 to the relay instead of a database error.
func ValidateReward(r RewardEvent) error {
	switch {
	case r.RewardID == "" || len(r.RewardID) > MaxIDLen:
		return apperr.Validation(fmt.Sprintf("data.reward_id is required, at most %d bytes", MaxIDLen))
	case !vendorIDPattern.MatchString(r.VendorID):
		return apperr.Validation("data.vendor_id must be 1-64 of A-Z a-z 0-9 _ -")
	case r.CostPoints <= 0 || r.CostPoints > maxRewardCostPoints:
		return apperr.Validation("data.cost_points must be between 1 and 1000000")
	case r.FaceValueLAK <= 0 || r.FaceValueLAK > maxRewardFaceValueLAK:
		return apperr.Validation("data.face_value_lak must be between 1 and 1000000000")
	case !fundedByPattern.MatchString(r.FundedBy):
		return apperr.Validation("data.funded_by must be tripbuddy, vendor_split or sponsor:<id>")
	case r.TripbuddyShareLAK == nil || *r.TripbuddyShareLAK < 0 || *r.TripbuddyShareLAK > r.FaceValueLAK:
		return apperr.Validation("data.tripbuddy_share_lak is required, between 0 and face_value_lak")
	case r.FundedBy == FundedTripbuddy && *r.TripbuddyShareLAK != r.FaceValueLAK:
		return apperr.Validation("data.tripbuddy_share_lak must equal face_value_lak for a tripbuddy reward")
	case r.MinBillLAK == nil || *r.MinBillLAK < 0 || *r.MinBillLAK > MaxBillLAK:
		return apperr.Validation("data.min_bill_lak is required, between 0 and 1000000000")
	case r.MinAge < minRewardAge || r.MinAge > maxRewardAge:
		return apperr.Validation("data.min_age must be between 13 and 18")
	case r.StockLimit != nil && *r.StockLimit < 0:
		return apperr.Validation("data.stock_limit must be >= 0 or null")
	case r.Version <= 0:
		return apperr.Validation("data.version must be > 0")
	}
	return nil
}

func (s *Service) prepareReward(_ context.Context, ev Event) (applyFn, error) {
	var r RewardEvent
	if err := json.Unmarshal(ev.Data, &r); err != nil {
		return nil, apperr.Validation("data is not a valid reward.upserted payload")
	}
	if err := ValidateReward(r); err != nil {
		return nil, err
	}
	return func(ctx context.Context, tx Tx) (EventResult, error) {
		res := EventResult{EventID: ev.EventID, Type: ev.Type, Outcome: OutcomeApplied}
		vt, err := voucherTx(tx)
		if err != nil {
			return res, err
		}
		applied, err := vt.ApplyRewardSnapshot(ctx, RewardSnapshot{
			Reward: Reward{
				RewardID: r.RewardID, VendorID: r.VendorID, CostPoints: r.CostPoints, FaceValueLAK: r.FaceValueLAK,
				TripbuddyShareLAK: *r.TripbuddyShareLAK, FundedBy: r.FundedBy, MinBillLAK: *r.MinBillLAK, MinAge: r.MinAge,
				StockLimit: r.StockLimit, HiddenFrom: r.HiddenFrom,
			},
			Version: r.Version, UpdatedAt: ev.OccurredAt.UTC(),
		})
		if err != nil {
			return res, err
		}
		if !applied {
			res.Outcome = OutcomeStaleVersion
		}
		return res, s.complete(ctx, tx, res)
	}, nil
}

func (s *Service) prepareVendorStaff(_ context.Context, ev Event) (applyFn, error) {
	var v VendorStaffEvent
	if err := json.Unmarshal(ev.Data, &v); err != nil {
		return nil, apperr.Validation("data is not a valid vendor.staff_changed payload")
	}
	switch {
	case !vendorIDPattern.MatchString(v.VendorID):
		return nil, apperr.Validation("data.vendor_id must be 1-64 of A-Z a-z 0-9 _ -")
	case v.UserID == "" || len(v.UserID) > MaxIDLen:
		return nil, apperr.Validation(fmt.Sprintf("data.user_id is required, at most %d bytes", MaxIDLen))
	case v.Active == nil:
		return nil, apperr.Validation("data.active is required")
	case v.Version <= 0:
		return nil, apperr.Validation("data.version must be > 0")
	}
	return func(ctx context.Context, tx Tx) (EventResult, error) {
		res := EventResult{EventID: ev.EventID, Type: ev.Type, Outcome: OutcomeApplied}
		vt, err := voucherTx(tx)
		if err != nil {
			return res, err
		}
		applied, err := vt.ApplyVendorStaff(ctx, VendorStaff{
			VendorID: v.VendorID, UserID: v.UserID, Active: *v.Active, Version: v.Version, UpdatedAt: ev.OccurredAt.UTC(),
		})
		if err != nil {
			return res, err
		}
		if !applied {
			res.Outcome = OutcomeStaleVersion
		}
		return res, s.complete(ctx, tx, res)
	}, nil
}

func (s *Service) prepareVendorClosed(_ context.Context, ev Event) (applyFn, error) {
	var v VendorClosedEvent
	if err := json.Unmarshal(ev.Data, &v); err != nil {
		return nil, apperr.Validation("data is not a valid vendor.closed payload")
	}
	if !vendorIDPattern.MatchString(v.VendorID) {
		return nil, apperr.Validation("data.vendor_id must be 1-64 of A-Z a-z 0-9 _ -")
	}
	return func(ctx context.Context, tx Tx) (EventResult, error) { return s.applyVendorClosed(ctx, tx, ev, v) }, nil
}

// applyVendorClosed refunds every open voucher of the vendor at once and spendable at once (Spec
// §2.2 step 3, §5.2), in the event's transaction, so a redelivery finds nothing open.
func (s *Service) applyVendorClosed(ctx context.Context, tx Tx, ev Event, v VendorClosedEvent) (EventResult, error) {
	res := EventResult{EventID: ev.EventID, Type: ev.Type, Outcome: OutcomeVouchersRefunded}
	vt, err := voucherTx(tx)
	if err != nil {
		return res, err
	}
	ids, err := vt.OpenVouchersOfVendor(ctx, v.VendorID)
	if err != nil {
		return res, err
	}
	for _, id := range ids {
		vc, ok, err := lockForClose(ctx, vt, id)
		if err != nil {
			return res, err
		}
		if !ok || vc.Status != VoucherIssued { // redeemed or cancelled while we were listing
			continue
		}
		_, err = s.refundVoucher(ctx, vt, vc, VoucherClose{
			Status: VoucherCancelled, CancelReason: CancelVendorClosed, ClosedAt: s.now().UTC(),
		}, ReasonVoucherVendorClosed, 0)
		if err != nil {
			return res, err
		}
	}
	return res, s.complete(ctx, tx, res)
}
