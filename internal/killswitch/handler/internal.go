// Package handler is the kill switches' HTTP routes: the signed internal routes tripbuddy-backend's
// admin calls (Internal, cmd/api) and the staff routes behind the dashboard (Staff, cmd/admin).
package handler

import (
	"bytes"
	"context"
	"encoding/json"
	"log/slog"
	"net/http"

	"github.com/go-chi/chi/v5"

	"github.com/paperplanehq/tripbuddy-points-service/internal/audit"
	"github.com/paperplanehq/tripbuddy-points-service/internal/auth"
	"github.com/paperplanehq/tripbuddy-points-service/internal/killswitch"
	"github.com/paperplanehq/tripbuddy-points-service/internal/platform/apperr"
	"github.com/paperplanehq/tripbuddy-points-service/internal/platform/httpx"
)

// Switches is what the routes need from killswitch.Service.
type Switches interface {
	List(ctx context.Context) ([]killswitch.Switch, error)
	Set(ctx context.Context, c killswitch.Change) (killswitch.Switch, error)
}

// Internal serves the admin calls from tripbuddy-backend, which checks the admin role;
// auth.RequireSigned verifies them with ADMIN_SECRET (GET signs the empty body).
type Internal struct {
	Switches Switches
	Log      *slog.Logger
}

func (h Internal) List(w http.ResponseWriter, r *http.Request) {
	list, err := h.Switches.List(r.Context())
	if err != nil {
		httpx.Fail(w, r, h.Log, err)
		return
	}
	httpx.WriteSuccess(w, r, http.StatusOK, list, "Kill switches retrieved successfully")
}

type setKillSwitchBody struct {
	Off     *bool  `json:"off"`
	Reason  string `json:"reason"`
	ActorID string `json:"actor_id"`
}

func (h Internal) Put(w http.ResponseWriter, r *http.Request) {
	var body setKillSwitchBody
	dec := json.NewDecoder(bytes.NewReader(auth.SignedBody(r.Context())))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&body); err != nil {
		httpx.Fail(w, r, h.Log, apperr.Validation("Body must be {off, reason, actor_id}"))
		return
	}
	if body.Off == nil {
		httpx.WriteError(w, r, httpx.FieldErr("off", "off is required"))
		return
	}
	sw, err := h.Switches.Set(r.Context(), killswitch.Change{
		Key: chi.URLParam(r, "key"), Off: *body.Off, Reason: body.Reason, ActorID: body.ActorID,
	})
	if err != nil {
		httpx.Fail(w, r, h.Log, signedError(err))
		return
	}
	h.Log.InfoContext(r.Context(), "kill switch changed",
		slog.String("request_id", httpx.RequestID(r.Context())),
		slog.String("key", sw.Key), slog.Bool("off", sw.Off),
		slog.String("actor_id", sw.ChangedBy), slog.String("reason", sw.Reason))
	httpx.WriteSuccess(w, r, http.StatusOK, sw, "Kill switch updated")
}

// signedError answers a bad reason as VALIDATION_ERROR: the signed internal route has always done so
// (the contract pins it), while the service reports audit's REASON_REQUIRED.
func signedError(err error) error {
	if ae, ok := apperr.As(err); ok && ae.Code == audit.CodeReasonRequired {
		return apperr.Validation(ae.Message)
	}
	return err
}
