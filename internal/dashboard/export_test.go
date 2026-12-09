package dashboard

import (
	"net/http"
	"time"
)

// WithIdentityTimeout shortens h's identity deadline so a test needs no 10 s wait.
func WithIdentityTimeout(h http.Handler, d time.Duration) http.Handler {
	h.(*handler).timeout = d
	return h
}
