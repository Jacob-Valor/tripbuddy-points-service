package httpx

import (
	"context"
	"log/slog"
	"net/http"
	"strconv"
	"time"

	"github.com/paperplanehq/tripbuddy-points-service/internal/platform/apperr"
)

// StatusClientClosedRequest is logged (nginx's 499) when the caller went away before the answer.
const StatusClientClosedRequest = 499

// ErrUnauthenticated is the answer to a missing or invalid credential.
var ErrUnauthenticated = NewError(http.StatusUnauthorized, "AUTHENTICATION_ERROR", "Could not validate credentials")

// TooManyRequests answers 429 RATE_LIMIT_EXCEEDED the way tripbuddy-backend's limiter does:
// details.retry_after_seconds, plus the Retry-After header; whole seconds, rounded up.
func TooManyRequests(w http.ResponseWriter, r *http.Request, retryAfter time.Duration) {
	secs := max(1, int((retryAfter+time.Second-1)/time.Second))
	w.Header().Set("Retry-After", strconv.Itoa(secs))
	WriteError(w, r, &Error{
		Status:  http.StatusTooManyRequests,
		Code:    "RATE_LIMIT_EXCEEDED",
		Message: "Too many requests. Please wait and try again.",
		Details: map[string]int{"retry_after_seconds": secs},
	})
}

// Fail answers a handler's error, the one mapping for every route:
//   - the client went away: 499, no body (nothing to answer, not a server fault);
//   - an *apperr.Error: its Kind's status with its code and message; Busy adds Retry-After;
//   - anything else: logged, 500 INTERNAL_SERVER_ERROR without leaking its text.
func Fail(w http.ResponseWriter, r *http.Request, log *slog.Logger, err error) {
	if r.Context().Err() != nil {
		log.InfoContext(r.Context(), "client went away", slog.String("request_id", RequestID(r.Context())), slog.Any("error", err))
		w.WriteHeader(StatusClientClosedRequest)
		return
	}
	if ae, ok := apperr.As(err); ok {
		if ae.Kind == apperr.Busy {
			w.Header().Set("Retry-After", "1")
		}
		WriteError(w, r, NewError(status(ae.Kind), ae.Code, ae.Message))
		return
	}
	log.ErrorContext(r.Context(), "request failed", slog.Any("error", err), slog.String("request_id", RequestID(r.Context())))
	WriteError(w, r, err)
}

func status(k apperr.Kind) int {
	switch k {
	case apperr.Invalid:
		return http.StatusUnprocessableEntity
	case apperr.NotFound:
		return http.StatusNotFound
	case apperr.Forbidden:
		return http.StatusForbidden
	case apperr.Conflict:
		return http.StatusConflict
	case apperr.Busy:
		return http.StatusServiceUnavailable
	}
	return http.StatusInternalServerError
}

// Healthz answers 200 while ping succeeds and 503 otherwise; public, no envelope.
func Healthz(log *slog.Logger, ping func(context.Context) error) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
		defer cancel()
		if err := ping(ctx); err != nil {
			log.WarnContext(r.Context(), "healthz: database ping failed", slog.Any("error", err))
			WriteJSON(w, http.StatusServiceUnavailable, map[string]string{"status": "unavailable"})
			return
		}
		WriteJSON(w, http.StatusOK, map[string]string{"status": "ok"})
	}
}
