// Package handler is the vendor payable's staff routes (cmd/admin, behind auth.StaffGuard): vendor
// balances, monthly statements (JSON and CSV), payment and refund requests with a second person,
// and disputes. The actor of every write is the staff token's subject.
package handler

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"strconv"

	"github.com/go-chi/chi/v5"

	"github.com/paperplanehq/tripbuddy-points-service/internal/auth"
	"github.com/paperplanehq/tripbuddy-points-service/internal/payable"
	"github.com/paperplanehq/tripbuddy-points-service/internal/platform/apperr"
	"github.com/paperplanehq/tripbuddy-points-service/internal/platform/httpx"
)

// Payables is what the routes need from payable.Service.
type Payables interface {
	Vendors(ctx context.Context) ([]payable.Vendor, error)
	Statement(ctx context.Context, vendor, month string) (payable.Statement, error)
	RequestPayment(ctx context.Context, n payable.NewRequest) (payable.Request, error)
	Approve(ctx context.Context, id, approver string) (payable.Request, error)
	Reject(ctx context.Context, id, actor, reason string) (payable.Request, error)
	Get(ctx context.Context, id string) (payable.Request, error)
	List(ctx context.Context, f payable.Filter) ([]payable.Request, error)
	OpenDispute(ctx context.Context, n payable.NewDispute) (payable.Dispute, error)
	CloseDispute(ctx context.Context, id, actor, resolution string) (payable.Dispute, error)
	Disputes(ctx context.Context, f payable.Filter) ([]payable.Dispute, error)
}

type Staff struct {
	Payables Payables
	Log      *slog.Logger
}

func (h Staff) Vendors(w http.ResponseWriter, r *http.Request) {
	list, err := h.Payables.Vendors(r.Context())
	if err != nil {
		httpx.Fail(w, r, h.Log, err)
		return
	}
	if list == nil {
		list = []payable.Vendor{}
	}
	httpx.WriteSuccess(w, r, http.StatusOK, list, "Vendors retrieved successfully")
}

// vendorParam decodes {id} once when the client escaped it (chi hands over the raw segment).
func vendorParam(r *http.Request) (string, error) {
	v, err := url.PathUnescape(chi.URLParam(r, "id"))
	if err != nil {
		return "", apperr.Validation("vendor id is not a valid path segment")
	}
	return v, nil
}

func (h Staff) statement(w http.ResponseWriter, r *http.Request) (payable.Statement, bool) {
	vendor, err := vendorParam(r)
	if err != nil {
		httpx.Fail(w, r, h.Log, err)
		return payable.Statement{}, false
	}
	st, err := h.Payables.Statement(r.Context(), vendor, r.URL.Query().Get("month"))
	if err != nil {
		httpx.Fail(w, r, h.Log, err)
		return payable.Statement{}, false
	}
	return st, true
}

// Statement is one vendor's statement for a finished Lao month (?month=YYYY-MM).
func (h Staff) Statement(w http.ResponseWriter, r *http.Request) {
	if st, ok := h.statement(w, r); ok {
		httpx.WriteSuccess(w, r, http.StatusOK, st, "Vendor statement retrieved successfully")
	}
}

// StatementCSV is the same statement as the CSV Finance sends the vendor.
func (h Staff) StatementCSV(w http.ResponseWriter, r *http.Request) {
	st, ok := h.statement(w, r)
	if !ok {
		return
	}
	body := st.CSV()
	hd := w.Header()
	hd.Set("Content-Type", "text/csv; charset=utf-8")
	hd.Set("Content-Disposition", `attachment; filename="vendor-statement-`+st.VendorID+`-`+st.Month+`.csv"`)
	hd.Set("Content-Length", strconv.Itoa(len(body)))
	hd.Set("Cache-Control", "no-store")
	hd.Set("X-Content-Type-Options", "nosniff")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(body) //nolint:gosec // G705: a text/csv attachment, nosniff; vendor id and month were validated by payable.Statement

}

func limit(w http.ResponseWriter, r *http.Request, log *slog.Logger) (int, bool) {
	v := r.URL.Query().Get("limit")
	if v == "" {
		return 0, true
	}
	n, err := strconv.Atoi(v)
	if err != nil {
		httpx.Fail(w, r, log, apperr.Validation("limit must be a whole number"))
		return 0, false
	}
	return n, true
}

func (h Staff) filter(w http.ResponseWriter, r *http.Request) (payable.Filter, bool) {
	n, ok := limit(w, r, h.Log)
	q := r.URL.Query()
	return payable.Filter{Status: q.Get("status"), VendorID: q.Get("vendor_id"), Month: q.Get("month"), Limit: n}, ok
}

func (h Staff) Payments(w http.ResponseWriter, r *http.Request) {
	f, ok := h.filter(w, r)
	if !ok {
		return
	}
	list, err := h.Payables.List(r.Context(), f)
	if err != nil {
		httpx.Fail(w, r, h.Log, err)
		return
	}
	if list == nil {
		list = []payable.Request{}
	}
	httpx.WriteSuccess(w, r, http.StatusOK, list, "Vendor payment requests retrieved successfully")
}

func (h Staff) Payment(w http.ResponseWriter, r *http.Request) {
	got, err := h.Payables.Get(r.Context(), chi.URLParam(r, "id"))
	if err != nil {
		httpx.Fail(w, r, h.Log, err)
		return
	}
	httpx.WriteSuccess(w, r, http.StatusOK, got, "Vendor payment request retrieved successfully")
}

type paymentBody struct {
	Kind          string `json:"kind"`
	VendorID      string `json:"vendor_id"`
	Month         string `json:"month"`
	AmountLAK     int64  `json:"amount_lak"`
	BankReference string `json:"bank_reference"`
	Reason        string `json:"reason"`
}

func (h Staff) CreatePayment(w http.ResponseWriter, r *http.Request) {
	var b paymentBody
	if !httpx.Decode(w, r, h.Log, &b) {
		return
	}
	got, err := h.Payables.RequestPayment(r.Context(), payable.NewRequest{Kind: b.Kind, VendorID: b.VendorID, Month: b.Month,
		AmountLAK: b.AmountLAK, BankReference: b.BankReference, Reason: b.Reason, RequestedBy: auth.Staff(r.Context()).Subject})
	if err != nil {
		httpx.Fail(w, r, h.Log, err)
		return
	}
	httpx.WriteSuccess(w, r, http.StatusCreated, got, "Vendor payment request recorded")
}

// ApprovePayment takes no input; an empty body and {} are the same, anything else is refused.
func (h Staff) ApprovePayment(w http.ResponseWriter, r *http.Request) {
	var b struct{}
	if err := httpx.DecodeJSON(w, r, &b); err != nil && !errors.Is(err, io.EOF) {
		httpx.Fail(w, r, h.Log, httpx.ErrBadBody)
		return
	}
	got, err := h.Payables.Approve(r.Context(), chi.URLParam(r, "id"), auth.Staff(r.Context()).Subject)
	if err != nil {
		httpx.Fail(w, r, h.Log, err)
		return
	}
	httpx.WriteSuccess(w, r, http.StatusOK, got, "Vendor payment request approved")
}

type reasonBody struct {
	Reason string `json:"reason"`
}

// RejectPayment is also the requester's withdraw: the service tells them apart by actor.
func (h Staff) RejectPayment(w http.ResponseWriter, r *http.Request) {
	var b reasonBody
	if !httpx.Decode(w, r, h.Log, &b) {
		return
	}
	got, err := h.Payables.Reject(r.Context(), chi.URLParam(r, "id"), auth.Staff(r.Context()).Subject, b.Reason)
	if err != nil {
		httpx.Fail(w, r, h.Log, err)
		return
	}
	msg := "Vendor payment request rejected"
	if got.Status == payable.StatusWithdrawn {
		msg = "Vendor payment request withdrawn"
	}
	httpx.WriteSuccess(w, r, http.StatusOK, got, msg)
}

func (h Staff) Disputes(w http.ResponseWriter, r *http.Request) {
	f, ok := h.filter(w, r)
	if !ok {
		return
	}
	list, err := h.Payables.Disputes(r.Context(), f)
	if err != nil {
		httpx.Fail(w, r, h.Log, err)
		return
	}
	if list == nil {
		list = []payable.Dispute{}
	}
	httpx.WriteSuccess(w, r, http.StatusOK, list, "Vendor disputes retrieved successfully")
}

type disputeBody struct {
	VendorID  string `json:"vendor_id"`
	Month     string `json:"month"`
	VoucherID *int64 `json:"voucher_id"`
	Reason    string `json:"reason"`
}

func (h Staff) OpenDispute(w http.ResponseWriter, r *http.Request) {
	var b disputeBody
	if !httpx.Decode(w, r, h.Log, &b) {
		return
	}
	got, err := h.Payables.OpenDispute(r.Context(), payable.NewDispute{VendorID: b.VendorID, Month: b.Month, VoucherID: b.VoucherID,
		Reason: b.Reason, OpenedBy: auth.Staff(r.Context()).Subject})
	if err != nil {
		httpx.Fail(w, r, h.Log, err)
		return
	}
	httpx.WriteSuccess(w, r, http.StatusCreated, got, "Vendor dispute recorded")
}

func (h Staff) CloseDispute(w http.ResponseWriter, r *http.Request) {
	var b reasonBody
	if !httpx.Decode(w, r, h.Log, &b) {
		return
	}
	got, err := h.Payables.CloseDispute(r.Context(), chi.URLParam(r, "id"), auth.Staff(r.Context()).Subject, b.Reason)
	if err != nil {
		httpx.Fail(w, r, h.Log, err)
		return
	}
	httpx.WriteSuccess(w, r, http.StatusOK, got, "Vendor dispute closed")
}
