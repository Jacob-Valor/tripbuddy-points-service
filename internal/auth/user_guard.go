package auth

import (
	"context"
	"errors"
	"net/http"
	"strings"

	"github.com/paperplanehq/tripbuddy-points-service/internal/platform/httpx"
)

// Tokens checks a bearer token: HS256 today, KeySet once JWKS_URL is set.
type Tokens interface {
	Verify(ctx context.Context, raw string) (Claims, error)
}

var (
	errTokenExpired   = httpx.NewError(http.StatusUnauthorized, "AUTHENTICATION_ERROR", "Token has expired")
	errWrongTokenType = httpx.NewError(http.StatusUnauthorized, "AUTH_INVALID_TOKEN_TYPE", "Authentication token is not valid for this operation.")
)

func bearer(r *http.Request) (string, bool) {
	raw, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
	return raw, ok && raw != ""
}

type userIDKey struct{}

// UserID is the app user RequireUser let through (the token's sub).
func UserID(ctx context.Context) string {
	id, _ := ctx.Value(userIDKey{}).(string)
	return id
}

// RequireUser accepts only tripbuddy-backend access tokens (Bearer, type=access; HS256 or EdDSA via JWKS).
func RequireUser(tokens Tokens) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			raw, ok := bearer(r)
			if !ok {
				httpx.WriteError(w, r, httpx.ErrUnauthenticated)
				return
			}
			claims, err := tokens.Verify(r.Context(), raw)
			switch {
			case errors.Is(err, ErrWrongType):
				httpx.WriteError(w, r, errWrongTokenType)
				return
			case errors.Is(err, ErrExpired):
				httpx.WriteError(w, r, errTokenExpired)
				return
			case err != nil:
				httpx.WriteError(w, r, httpx.ErrUnauthenticated)
				return
			}
			next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), userIDKey{}, claims.Subject)))
		})
	}
}
