package pgrepo

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/paperplanehq/tripbuddy-points-service/internal/ledger"
	"github.com/paperplanehq/tripbuddy-points-service/internal/ledger/pgrepo/ledgerdb"
	"github.com/paperplanehq/tripbuddy-points-service/internal/platform/pgutil"
)

var (
	_ ledger.VoucherRepo = (*Repo)(nil)
	_ ledger.VoucherTx   = txRepo{}
)

func (r *Repo) InVoucherTx(ctx context.Context, fn func(ledger.VoucherTx) error) error {
	return pgutil.Busy(ctx, pgx.BeginFunc(ctx, r.pool, func(t pgx.Tx) error {
		return fn(txRepo{q: ledgerdb.New(t), tx: t})
	}))
}

func (r *Repo) UserVouchers(ctx context.Context, userID string, before int64, limit int) ([]ledger.Voucher, error) {
	n, err := int4(limit)
	if err != nil {
		return nil, err
	}
	rows, err := r.q.UserVouchers(ctx, ledgerdb.UserVouchersParams{UserID: userID, Before: before, RowLimit: n})
	if err != nil {
		return nil, pgutil.Busy(ctx, err)
	}
	out := make([]ledger.Voucher, 0, len(rows))
	for _, v := range rows {
		out = append(out, toVoucher(v))
	}
	return out, nil
}

func (r *Repo) ExpiredOpenVouchers(ctx context.Context, now time.Time, after int64, limit int) ([]int64, error) {
	n, err := int4(limit)
	if err != nil {
		return nil, err
	}
	ids, err := r.q.ExpiredOpenVouchers(ctx, ledgerdb.ExpiredOpenVouchersParams{Now: ts(now), AfterID: after, RowLimit: n})
	return ids, pgutil.Busy(ctx, err)
}

func (t txRepo) LockReward(ctx context.Context, rewardID string) (ledger.Reward, bool, error) {
	row, err := t.q.LockRewardSnapshot(ctx, rewardID)
	if errors.Is(err, pgx.ErrNoRows) {
		return ledger.Reward{}, false, nil
	}
	if err != nil {
		return ledger.Reward{}, false, err
	}
	r := ledger.Reward{
		RewardID: row.RewardID, VendorID: row.VendorID, CostPoints: int(row.CostPoints), FaceValueLAK: row.FaceValueLak,
		TripbuddyShareLAK: row.TripbuddyShareLak, FundedBy: row.FundedBy, MinBillLAK: row.MinBillLak,
		MinAge: int(row.MinAge), HiddenFrom: optTime(row.HiddenFrom),
	}
	if row.StockLimit.Valid {
		n := int(row.StockLimit.Int32)
		r.StockLimit = &n
	}
	return r, true, nil
}

func (t txRepo) VendorStaffActive(ctx context.Context, vendorID, userID string) (bool, error) {
	return t.q.VendorStaffActive(ctx, ledgerdb.VendorStaffActiveParams{VendorID: vendorID, UserID: userID})
}

func (t txRepo) CountLiveVouchers(ctx context.Context, rewardID string) (int, error) {
	n, err := t.q.CountLiveVouchersOfReward(ctx, rewardID)
	return int(n), err
}

func (t txRepo) CountUserVendorVouchers(ctx context.Context, userID, vendorID string, since time.Time) (int, error) {
	n, err := t.q.CountUserVendorVouchers(ctx, ledgerdb.CountUserVendorVouchersParams{UserID: userID, VendorID: vendorID, Since: ts(since)})
	return int(n), err
}

func (t txRepo) NextVoucherID(ctx context.Context) (int64, error) {
	return t.q.NextVoucherID(ctx)
}

func (t txRepo) InsertVoucher(ctx context.Context, v ledger.Voucher) (ledger.Voucher, error) {
	cost, err := int4(v.CostPoints)
	if err != nil {
		return ledger.Voucher{}, err
	}
	row, err := t.q.InsertVoucher(ctx, ledgerdb.InsertVoucherParams{
		ID: v.ID, UserID: v.UserID, RewardID: v.RewardID, VendorID: v.VendorID, Code: v.Code, CostPoints: cost,
		FaceValueLak: v.FaceValueLAK, TripbuddyShareLak: v.TripbuddyShareLAK, FundedBy: v.FundedBy, MinBillLak: v.MinBillLAK,
		SpendEntryID: pgtype.Int8{Int64: v.SpendEntryID, Valid: v.SpendEntryID != 0},
		IssuedAt:     ts(v.IssuedAt), ExpiresAt: ts(v.ExpiresAt),
	})
	return toVoucher(row), err
}

func (t txRepo) IssueRequest(ctx context.Context, userID, requestID string) (ledger.Voucher, []byte, bool, error) {
	var id pgtype.UUID
	if err := id.Scan(requestID); err != nil {
		return ledger.Voucher{}, nil, false, err
	}
	r, err := t.q.VoucherIssueRequest(ctx, ledgerdb.VoucherIssueRequestParams{UserID: userID, RequestID: id})
	if errors.Is(err, pgx.ErrNoRows) {
		return ledger.Voucher{}, nil, false, nil
	}
	if err != nil {
		return ledger.Voucher{}, nil, false, err
	}
	v := toVoucher(ledgerdb.Voucher{
		ID: r.ID, UserID: r.UserID, RewardID: r.RewardID, VendorID: r.VendorID, Code: r.Code, CostPoints: r.CostPoints,
		FaceValueLak: r.FaceValueLak, TripbuddyShareLak: r.TripbuddyShareLak, FundedBy: r.FundedBy, MinBillLak: r.MinBillLak,
		SpendEntryID: r.SpendEntryID, IssuedAt: r.IssuedAt, ExpiresAt: r.ExpiresAt, Status: r.Status, ClosedAt: r.ClosedAt,
		CancelReason: r.CancelReason, RefundEntryID: r.RefundEntryID, ScanID: r.ScanID, BillAmountLak: r.BillAmountLak,
		ScannedAt: r.ScannedAt, ReceivedAt: r.ReceivedAt,
	})
	return v, r.RequestSha256, true, nil
}

func (t txRepo) InsertIssueRequest(ctx context.Context, userID, requestID string, sha []byte, voucherID int64, at time.Time) error {
	var id pgtype.UUID
	if err := id.Scan(requestID); err != nil {
		return err
	}
	return t.q.InsertVoucherIssueRequest(ctx, ledgerdb.InsertVoucherIssueRequestParams{
		UserID: userID, RequestID: id, RequestSha256: sha, VoucherID: voucherID, CreatedAt: ts(at),
	})
}

func (t txRepo) GetVoucher(ctx context.Context, id int64) (ledger.Voucher, bool, error) {
	return oneVoucher(t.q.GetVoucher(ctx, id))
}

func (t txRepo) LockVoucher(ctx context.Context, id int64) (ledger.Voucher, bool, error) {
	return oneVoucher(t.q.LockVoucher(ctx, id))
}

func (t txRepo) LockVoucherByCode(ctx context.Context, code string) (ledger.Voucher, bool, error) {
	return oneVoucher(t.q.LockVoucherByCode(ctx, code))
}

func (t txRepo) CloseVoucher(ctx context.Context, c ledger.VoucherClose) (ledger.Voucher, error) {
	row, err := t.q.CloseVoucher(ctx, ledgerdb.CloseVoucherParams{
		ID: c.ID, Status: c.Status, ClosedAt: ts(c.ClosedAt),
		CancelReason:  pgtype.Text{String: c.CancelReason, Valid: c.CancelReason != ""},
		RefundEntryID: pgtype.Int8{Int64: c.RefundEntryID, Valid: c.RefundEntryID != 0},
	})
	if errors.Is(err, pgx.ErrNoRows) { // the caller holds the row lock and saw it issued
		return ledger.Voucher{}, errors.New("voucher was not issued")
	}
	return toVoucher(row), err
}

func (t txRepo) RedeemVoucher(ctx context.Context, id int64, s ledger.Scan) (ledger.Voucher, error) {
	var scan pgtype.UUID
	if err := scan.Scan(s.ScanID); err != nil {
		return ledger.Voucher{}, err
	}
	p := ledgerdb.RedeemVoucherParams{ID: id, ScanID: scan, ReceivedAt: ts(s.ReceivedAt)}
	if s.BillAmountLAK != nil {
		p.BillAmountLak = pgtype.Int8{Int64: *s.BillAmountLAK, Valid: true}
	}
	if s.ScannedAt != nil {
		p.ScannedAt = ts(*s.ScannedAt)
	}
	row, err := t.q.RedeemVoucher(ctx, p)
	if errors.Is(err, pgx.ErrNoRows) {
		return ledger.Voucher{}, errors.New("voucher was not issued")
	}
	return toVoucher(row), err
}

func (t txRepo) VoucherScan(ctx context.Context, scanID string) (ledger.Scan, bool, error) {
	var id pgtype.UUID
	if err := id.Scan(scanID); err != nil {
		return ledger.Scan{}, false, err
	}
	row, err := t.q.GetVoucherScan(ctx, id)
	if errors.Is(err, pgx.ErrNoRows) {
		return ledger.Scan{}, false, nil
	}
	if err != nil {
		return ledger.Scan{}, false, err
	}
	s := ledger.Scan{
		ScanID: row.ScanID.String(), RequestSHA256: row.RequestSha256, Code: row.Code, VendorID: row.VendorID,
		StaffUserID: row.StaffUserID, DeviceID: row.DeviceID.String, ScannedAt: optTime(row.ScannedAt),
		ReceivedAt: row.ReceivedAt.Time.UTC(), Result: row.Result,
	}
	if row.VoucherID.Valid {
		v := row.VoucherID.Int64
		s.VoucherID = &v
	}
	if row.BillAmountLak.Valid {
		b := row.BillAmountLak.Int64
		s.BillAmountLAK = &b
	}
	return s, true, nil
}

func (t txRepo) InsertVoucherScan(ctx context.Context, s ledger.Scan) (bool, error) {
	var id pgtype.UUID
	if err := id.Scan(s.ScanID); err != nil {
		return false, err
	}
	p := ledgerdb.InsertVoucherScanParams{
		ScanID: id, RequestSha256: s.RequestSHA256, Code: s.Code, VendorID: s.VendorID, StaffUserID: s.StaffUserID,
		ReceivedAt: ts(s.ReceivedAt), Result: s.Result, DeviceID: pgtype.Text{String: s.DeviceID, Valid: s.DeviceID != ""},
	}
	if s.VoucherID != nil {
		p.VoucherID = pgtype.Int8{Int64: *s.VoucherID, Valid: true}
	}
	if s.BillAmountLAK != nil {
		p.BillAmountLak = pgtype.Int8{Int64: *s.BillAmountLAK, Valid: true}
	}
	if s.ScannedAt != nil {
		p.ScannedAt = ts(*s.ScannedAt)
	}
	n, err := t.q.InsertVoucherScan(ctx, p)
	return n == 1, err
}

func (t txRepo) OpenWriteOff(ctx context.Context, userID string) (int, error) {
	n, err := t.q.OpenWriteOff(ctx, userID)
	return int(n), err
}

func (t txRepo) RecoveryBySource(ctx context.Context, source string) (int, error) {
	n, err := t.q.WriteOffRecoveryBySource(ctx, source)
	return int(n), err
}

func (t txRepo) InsertRecovery(ctx context.Context, userID, source string, amount int, at time.Time) error {
	n, err := int4(amount)
	if err != nil {
		return err
	}
	return t.q.InsertWriteOffRecovery(ctx, ledgerdb.InsertWriteOffRecoveryParams{UserID: userID, Source: source, Amount: n, CreatedAt: ts(at)})
}

func (t txRepo) ApplyRewardSnapshot(ctx context.Context, r ledger.RewardSnapshot) (bool, error) {
	cost, err := int4(r.CostPoints)
	if err != nil {
		return false, err
	}
	p := ledgerdb.UpsertRewardSnapshotParams{
		RewardID: r.RewardID, VendorID: r.VendorID, CostPoints: cost, FaceValueLak: r.FaceValueLAK,
		TripbuddyShareLak: r.TripbuddyShareLAK, FundedBy: r.FundedBy, MinBillLak: r.MinBillLAK,
		MinAge: int16(r.MinAge), Version: r.Version, UpdatedAt: ts(r.UpdatedAt), //nolint:gosec // ValidateReward: 13..99
	}
	if r.StockLimit != nil {
		n, err := int4(*r.StockLimit)
		if err != nil {
			return false, err
		}
		p.StockLimit = pgtype.Int4{Int32: n, Valid: true}
	}
	if r.HiddenFrom != nil {
		p.HiddenFrom = ts(*r.HiddenFrom)
	}
	n, err := t.q.UpsertRewardSnapshot(ctx, p)
	return n == 1, err
}

func (t txRepo) ApplyVendorStaff(ctx context.Context, s ledger.VendorStaff) (bool, error) {
	n, err := t.q.UpsertVendorStaff(ctx, ledgerdb.UpsertVendorStaffParams{
		VendorID: s.VendorID, UserID: s.UserID, Active: s.Active, Version: s.Version, UpdatedAt: ts(s.UpdatedAt),
	})
	return n == 1, err
}

func (t txRepo) OpenVouchersOfVendor(ctx context.Context, vendorID string) ([]int64, error) {
	return t.q.OpenVouchersOfVendor(ctx, vendorID)
}

func (t txRepo) OpenVouchersOfUser(ctx context.Context, userID string) ([]int64, error) {
	return t.q.OpenVouchersOfUser(ctx, userID)
}

func oneVoucher(v ledgerdb.Voucher, err error) (ledger.Voucher, bool, error) {
	if errors.Is(err, pgx.ErrNoRows) {
		return ledger.Voucher{}, false, nil
	}
	if err != nil {
		return ledger.Voucher{}, false, err
	}
	return toVoucher(v), true, nil
}

func toVoucher(v ledgerdb.Voucher) ledger.Voucher {
	out := ledger.Voucher{
		ID: v.ID, UserID: v.UserID, RewardID: v.RewardID, VendorID: v.VendorID, Code: v.Code, CostPoints: int(v.CostPoints),
		FaceValueLAK: v.FaceValueLak, TripbuddyShareLAK: v.TripbuddyShareLak, FundedBy: v.FundedBy, MinBillLAK: v.MinBillLak,
		SpendEntryID: v.SpendEntryID.Int64, IssuedAt: v.IssuedAt.Time.UTC(), ExpiresAt: v.ExpiresAt.Time.UTC(),
		Status: v.Status, ClosedAt: optTime(v.ClosedAt), CancelReason: v.CancelReason.String, RedeemedAt: optTime(v.ReceivedAt),
	}
	if v.RefundEntryID.Valid {
		id := v.RefundEntryID.Int64
		out.RefundEntryID = &id
	}
	if v.BillAmountLak.Valid {
		b := v.BillAmountLak.Int64
		out.BillAmountLAK = &b
	}
	return out
}
