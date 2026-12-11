package staff_test

import (
	"net/http"
	"regexp"
	"strings"
	"testing"

	"github.com/go-chi/chi/v5"
)

// bp.ban gives no power over points (intent 0059): a token holding only it is refused on every
// staff route, reads and writes alike. Ban and unban are tripbuddy-backend routes.
func TestBanPermissionOpensNoStaffRoute(t *testing.T) {
	routes, ok := newRouter(&fake{}).(chi.Routes)
	if !ok {
		t.Fatal("staff router is not a chi router")
	}
	param := regexp.MustCompile(`\{[^}]+\}`)
	checked := 0
	err := chi.Walk(routes, func(method, route string, _ http.Handler, _ ...func(http.Handler) http.Handler) error {
		if !strings.HasPrefix(route, "/api/v1/admin/") {
			return nil
		}
		path := param.ReplaceAllString(route, "x")
		// A fresh router per call, so the per-user rate limit never answers first.
		code, env := call(t, newRouter(&fake{}), method, path, "ban-only", `{}`)
		if code != http.StatusForbidden || errCode(env) != "FORBIDDEN" {
			t.Errorf("%s %s with only bp.ban: %d %v, want 403 FORBIDDEN", method, route, code, env)
		}
		checked++
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if checked == 0 {
		t.Fatal("no staff route walked")
	}
}
