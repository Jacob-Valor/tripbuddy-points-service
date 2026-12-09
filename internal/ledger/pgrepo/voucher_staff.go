package pgrepo

import (
	"context"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/paperplanehq/tripbuddy-points-service/internal/ledger"
	"github.com/paperplanehq/tripbuddy-points-service/internal/ledger/pgrepo/ledgerdb"
	"github.com/paperplanehq/tripbuddy-points-service/internal/platform/pgutil"
)

var _ ledger.VoucherReads = (*Repo)(nil)

// WithVoucherTx runs the voucher writes inside t, a transaction another adapter opened (adjust's
// refusal refund: request row, audit row, voucher close and refund entry commit together).
func WithVoucherTx(t pgx.Tx) ledger.VoucherTx { return txRepo{q: ledgerdb.New(t), tx: t} }

func (r *Repo) VoucherByID(ctx context.Context, id int64) (ledger.Voucher, bool, error) {
	v, ok, err := oneVoucher(r.q.GetVoucher(ctx, id))
	return v, ok, pgutil.Busy(ctx, err)
}

func (r *Repo) VoucherByCode(ctx context.Context, code string) (ledger.Voucher, bool, error) {
	v, ok, err := oneVoucher(r.q.GetVoucherByCode(ctx, code))
	return v, ok, pgutil.Busy(ctx, err)
}

func (r *Repo) VoucherScans(ctx context.Context, voucherID int64) ([]ledger.StaffScan, error) {
	rows, err := r.q.VoucherScansOf(ctx, pgtype.Int8{Int64: voucherID, Valid: true})
	if err != nil {
		return nil, pgutil.Busy(ctx, err)
	}
	out := make([]ledger.StaffScan, 0, len(rows))
	for _, s := range rows {
		v := ledger.StaffScan{
			ScanID: s.ScanID.String(), Code: s.Code, VendorID: s.VendorID, StaffUserID: s.StaffUserID,
			DeviceID: s.DeviceID.String, ScannedAt: optTime(s.ScannedAt), ReceivedAt: s.ReceivedAt.Time.UTC(), Result: s.Result,
		}
		if s.VoucherID.Valid {
			id := s.VoucherID.Int64
			v.VoucherID = &id
		}
		if s.BillAmountLak.Valid {
			b := s.BillAmountLak.Int64
			v.BillAmountLAK = &b
		}
		out = append(out, v)
	}
	return out, nil
}

func (r *Repo) RewardSnapshots(ctx context.Context, vendorID, after string, limit int) ([]ledger.RewardSnapshot, error) {
	n, err := int4(limit)
	if err != nil {
		return nil, err
	}
	rows, err := r.q.ListRewardSnapshots(ctx, ledgerdb.ListRewardSnapshotsParams{
		VendorID: pgtype.Text{String: vendorID, Valid: vendorID != ""}, After: after, RowLimit: n,
	})
	if err != nil {
		return nil, pgutil.Busy(ctx, err)
	}
	out := make([]ledger.RewardSnapshot, 0, len(rows))
	for _, row := range rows {
		rw := ledger.Reward{
			RewardID: row.RewardID, VendorID: row.VendorID, CostPoints: int(row.CostPoints), FaceValueLAK: row.FaceValueLak,
			TripbuddyShareLAK: row.TripbuddyShareLak, FundedBy: row.FundedBy, MinBillLAK: row.MinBillLak,
			MinAge: int(row.MinAge), HiddenFrom: optTime(row.HiddenFrom),
		}
		if row.StockLimit.Valid {
			s := int(row.StockLimit.Int32)
			rw.StockLimit = &s
		}
		out = append(out, ledger.RewardSnapshot{Reward: rw, Version: row.Version, UpdatedAt: row.UpdatedAt.Time.UTC()})
	}
	return out, nil
}

func (r *Repo) VendorStaffOf(ctx context.Context, vendorID string) ([]ledger.VendorStaff, error) {
	rows, err := r.q.ListVendorStaff(ctx, vendorID)
	if err != nil {
		return nil, pgutil.Busy(ctx, err)
	}
	out := make([]ledger.VendorStaff, 0, len(rows))
	for _, s := range rows {
		out = append(out, ledger.VendorStaff{
			VendorID: s.VendorID, UserID: s.UserID, Active: s.Active, Version: s.Version, UpdatedAt: s.UpdatedAt.Time.UTC(),
		})
	}
	return out, nil
}
