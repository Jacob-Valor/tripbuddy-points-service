package api

import (
	"context"
	"errors"
	"net/http"
	"strings"

	"github.com/paperplanehq/tripbuddy-points-service/internal/platform/authn"
	"github.com/paperplanehq/tripbuddy-points-service/internal/platform/httpx"
)

var (
	errUnauthenticated = httpx.NewError(http.StatusUnauthorized, "AUTHENTICATION_ERROR", "Could not validate credentials")
	errTokenExpired    = httpx.NewError(http.StatusUnauthorized, "AUTHENTICATION_ERROR", "Token has expired")
	errWrongTokenType  = httpx.NewError(http.StatusUnauthorized, "AUTH_INVALID_TOKEN_TYPE", "Authentication token is not valid for this operation.")
)

func (s *server) getWallet(w http.ResponseWriter, r *http.Request) {
	v, err := s.Ledger.Wallet(r.Context(), userID(r.Context()))
	if err != nil {
		s.writeDomainError(w, r, err)
		return
	}
	httpx.WriteSuccess(w, r, http.StatusOK, v, "Wallet retrieved successfully")
}

type userIDKey struct{}

func userID(ctx context.Context) string {
	id, _ := ctx.Value(userIDKey{}).(string)
	return id
}

// requireUser accepts only tripbuddy-backend access tokens (Bearer, type=access; HS256 or EdDSA via JWKS).
func (s *server) requireUser(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
		if !ok || raw == "" {
			httpx.WriteError(w, r, errUnauthenticated)
			return
		}
		claims, err := s.Tokens.Verify(r.Context(), raw)
		switch {
		case errors.Is(err, authn.ErrWrongType):
			httpx.WriteError(w, r, errWrongTokenType)
			return
		case errors.Is(err, authn.ErrExpired):
			httpx.WriteError(w, r, errTokenExpired)
			return
		case err != nil:
			httpx.WriteError(w, r, errUnauthenticated)
			return
		}
		next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), userIDKey{}, claims.Subject)))
	})
}
