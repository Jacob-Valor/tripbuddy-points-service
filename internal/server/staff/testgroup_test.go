package staff_test

import (
	"context"
	"net/http"
	"testing"

	"github.com/paperplanehq/tripbuddy-points-service/internal/ledger"
	"github.com/paperplanehq/tripbuddy-points-service/internal/platform/apperr"
)

type testGroupsFake struct {
	change *ledger.TestGroupChange
	err    error
}

func (f *testGroupsFake) State(context.Context) (ledger.TestGroupView, error) {
	return ledger.TestGroupView{Running: f.change != nil && f.change.Running, InTest: 3, InControl: 4, MinPerGroup: 1570, LengthDays: 90}, f.err
}

func (f *testGroupsFake) Change(_ context.Context, c ledger.TestGroupChange) (ledger.TestGroupRun, error) {
	if f.err != nil {
		return ledger.TestGroupRun{}, f.err
	}
	f.change = &c
	return ledger.TestGroupRun{ID: 1, Running: c.Running, Split: c.Split}, nil
}

// TestTestGroupRoutes (intent 0043): the sizes need bp.report; a change needs bp.kill_switch;
// starting needs a fresh sign-in, ending never does; the actor is the token's subject.
func TestTestGroupRoutes(t *testing.T) {
	f := &fake{}
	h := newRouter(f)
	if status, env := call(t, h, http.MethodGet, "/api/v1/admin/test-group", "reader", ""); status != http.StatusForbidden {
		t.Errorf("reader get: %d %v", status, env)
	}
	status, env := call(t, h, http.MethodGet, "/api/v1/admin/test-group", "report", "")
	data, _ := env["data"].(map[string]any)
	if status != http.StatusOK || data["in_test"] != float64(3) || data["in_control"] != float64(4) || data["min_per_group"] != float64(1570) {
		t.Errorf("get: %d %v", status, env)
	}
	start := `{"running":true,"split":"standard","reason":"1a launch test"}`
	if status, env := call(t, h, http.MethodPut, "/api/v1/admin/test-group", "report", start); status != http.StatusForbidden {
		t.Errorf("report start: %d %v", status, env)
	}
	if status, env := call(t, h, http.MethodPut, "/api/v1/admin/test-group", "stale", start); status != http.StatusForbidden || errCode(env) != "STEP_UP_REQUIRED" {
		t.Errorf("stale start: %d %v", status, env)
	}
	if f.testGroups.change != nil {
		t.Fatal("a refused start changed the test group")
	}
	status, env = call(t, h, http.MethodPut, "/api/v1/admin/test-group", "full", start)
	if c := f.testGroups.change; status != http.StatusOK || c == nil || !c.Running || c.Split != "standard" || c.ActorID != "staff-a" {
		t.Fatalf("start: %d %v %+v", status, env, c)
	}
	if status, env := call(t, h, http.MethodPut, "/api/v1/admin/test-group", "stale", `{"running":false,"reason":"day 90 decision"}`); status != http.StatusOK ||
		f.testGroups.change.Running || f.testGroups.change.ActorID != "staff-s" {
		t.Errorf("stale end: %d %v", status, env)
	}
	if status, env := call(t, h, http.MethodPut, "/api/v1/admin/test-group", "full", `{"reason":"day 90 decision"}`); status != http.StatusUnprocessableEntity {
		t.Errorf("no running: %d %v", status, env)
	}
	if status, env := call(t, h, http.MethodPut, "/api/v1/admin/test-group", "full", `{"running":`); status != http.StatusBadRequest && status != http.StatusUnprocessableEntity {
		t.Errorf("bad json: %d %v", status, env)
	}
	f.testGroups.err = apperr.New(apperr.Conflict, "TEST_GROUP_RUNNING", "running")
	if status, env := call(t, h, http.MethodPut, "/api/v1/admin/test-group", "full", start); status != http.StatusConflict || errCode(env) != "TEST_GROUP_RUNNING" {
		t.Errorf("conflict: %d %v", status, env)
	}
	if status, env := call(t, h, http.MethodGet, "/api/v1/admin/test-group", "report", ""); status != http.StatusConflict {
		t.Errorf("get error: %d %v", status, env)
	}
}
