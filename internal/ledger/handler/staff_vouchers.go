package handler

import (
	"context"
	"log/slog"
	"net/http"

	"github.com/go-chi/chi/v5"

	"github.com/paperplanehq/tripbuddy-points-service/internal/auth"
	"github.com/paperplanehq/tripbuddy-points-service/internal/ledger"
	"github.com/paperplanehq/tripbuddy-points-service/internal/platform/httpx"
)

// VoucherDesk is what the staff voucher reads need from ledger.VoucherDesk (intent 0056).
type VoucherDesk interface {
	ByID(ctx context.Context, id int64) (ledger.VoucherDetail, error)
	ByCode(ctx context.Context, code string) (ledger.VoucherDetail, error)
	UserVouchers(ctx context.Context, userID string, before int64, limit int) ([]ledger.Voucher, error)
	Rewards(ctx context.Context, vendorID, after string, limit int) ([]ledger.RewardSnapshot, error)
	VendorStaff(ctx context.Context, vendorID string) ([]ledger.VendorStaff, error)
}

// StaffVouchers serves the dashboard's voucher, reward and vendor staff lookups (bp.read).
type StaffVouchers struct {
	Desk VoucherDesk
	Log  *slog.Logger
}

// fullCodes: only staff who may adjust points (bp.adjust) see whole voucher codes; everyone else
// sees the last characters (ledger.MaskCode), since a live code works like cash at the shop.
func fullCodes(r *http.Request) bool { return auth.Staff(r.Context()).Has(auth.PermAdjust) }

func detailFor(r *http.Request, d ledger.VoucherDetail) ledger.VoucherDetail {
	if fullCodes(r) {
		return d
	}
	return d.Masked()
}

func (h StaffVouchers) Get(w http.ResponseWriter, r *http.Request) {
	id, err := ledger.ParseVoucherID(chi.URLParam(r, "id"))
	if err != nil {
		httpx.Fail(w, r, h.Log, err)
		return
	}
	d, err := h.Desk.ByID(r.Context(), id)
	if err != nil {
		httpx.Fail(w, r, h.Log, err)
		return
	}
	httpx.WriteSuccess(w, r, http.StatusOK, detailFor(r, d), "Voucher retrieved successfully")
}

func (h StaffVouchers) GetByCode(w http.ResponseWriter, r *http.Request) {
	d, err := h.Desk.ByCode(r.Context(), chi.URLParam(r, "code"))
	if err != nil {
		httpx.Fail(w, r, h.Log, err)
		return
	}
	httpx.WriteSuccess(w, r, http.StatusOK, detailFor(r, d), "Voucher retrieved successfully")
}

// List is one user's vouchers newest first (user_id required), one page per call.
func (h StaffVouchers) List(w http.ResponseWriter, r *http.Request) {
	before, ok := beforeParam(w, r, h.Log)
	if !ok {
		return
	}
	vs, err := h.Desk.UserVouchers(r.Context(), r.URL.Query().Get("user_id"), before, voucherPageSize+1)
	if err != nil {
		httpx.Fail(w, r, h.Log, err)
		return
	}
	page := voucherPage{Vouchers: vs}
	if len(vs) > voucherPageSize {
		page.Vouchers = vs[:voucherPageSize]
		page.NextBefore = page.Vouchers[voucherPageSize-1].ID
	}
	if page.Vouchers == nil {
		page.Vouchers = []ledger.Voucher{}
	}
	if !fullCodes(r) {
		for i := range page.Vouchers {
			page.Vouchers[i] = page.Vouchers[i].Masked()
		}
	}
	httpx.WriteSuccess(w, r, http.StatusOK, page, "Vouchers retrieved successfully")
}

type rewardPage struct {
	Rewards   []ledger.RewardSnapshot `json:"rewards"`
	NextAfter string                  `json:"next_after,omitempty"`
}

const rewardPageSize = ledger.DefaultEntriesLimit

// Rewards lists reward snapshots by reward_id; vendor_id filters, after pages.
func (h StaffVouchers) Rewards(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	rs, err := h.Desk.Rewards(r.Context(), q.Get("vendor_id"), q.Get("after"), rewardPageSize+1)
	if err != nil {
		httpx.Fail(w, r, h.Log, err)
		return
	}
	page := rewardPage{Rewards: rs}
	if len(rs) > rewardPageSize {
		page.Rewards = rs[:rewardPageSize]
		page.NextAfter = page.Rewards[rewardPageSize-1].RewardID
	}
	if page.Rewards == nil {
		page.Rewards = []ledger.RewardSnapshot{}
	}
	httpx.WriteSuccess(w, r, http.StatusOK, page, "Rewards retrieved successfully")
}

func (h StaffVouchers) VendorStaff(w http.ResponseWriter, r *http.Request) {
	list, err := h.Desk.VendorStaff(r.Context(), chi.URLParam(r, "vendorID"))
	if err != nil {
		httpx.Fail(w, r, h.Log, err)
		return
	}
	if list == nil {
		list = []ledger.VendorStaff{}
	}
	httpx.WriteSuccess(w, r, http.StatusOK, list, "Vendor staff retrieved successfully")
}
