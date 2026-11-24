package adminapi_test

import (
	"encoding/json"
	"os"
	"slices"
	"testing"

	"github.com/paperplanehq/tripbuddy-points-service/internal/adjust"
	"github.com/paperplanehq/tripbuddy-points-service/internal/adminapi"
	"github.com/paperplanehq/tripbuddy-points-service/internal/earn"
	"github.com/paperplanehq/tripbuddy-points-service/internal/ledger"
	"github.com/paperplanehq/tripbuddy-points-service/internal/monitor"
	"github.com/paperplanehq/tripbuddy-points-service/internal/platform/contract"
)

// TestEnumsMatchGo: the contract's enums (the dashboard generates its runtime lists from them) are
// the Go vocabularies.
func TestEnumsMatchGo(t *testing.T) {
	raw, err := os.ReadFile("../../contracts/http/admin.openapi.json")
	if err != nil {
		t.Fatal(err)
	}
	var doc struct {
		Components struct {
			Schemas map[string]struct {
				Enum []string `json:"enum"`
			} `json:"schemas"`
		} `json:"components"`
	}
	if err := json.Unmarshal(raw, &doc); err != nil {
		t.Fatal(err)
	}
	want := map[string][]string{
		"Permission":       {adminapi.PermRead, adminapi.PermAdjust, adminapi.PermApprove, adminapi.PermKillSwitch, adminapi.PermReport},
		"AdjustmentStatus": {adjust.StatusPending, adjust.StatusApproved, adjust.StatusRejected},
		"EntryType":        ledger.EntryTypes,
		"EntryCategory":    append(slices.Clone(earn.Categories), ledger.CategoryAdmin),
		"AlertSeverity":    {string(monitor.P1), string(monitor.P2)},
	}
	for name, vals := range want {
		if got := doc.Components.Schemas[name].Enum; !slices.Equal(got, vals) {
			t.Errorf("%s: contract %v, Go %v", name, got, vals)
		}
	}
}

func TestRoutesMatchContract(t *testing.T) {
	served, documented, err := contract.Diff(newRouter(&fake{}), "../../contracts/http/admin.openapi.json")
	if err != nil {
		t.Fatal(err)
	}
	if len(served) > 0 || len(documented) > 0 {
		t.Errorf("served but not in contracts/http/admin.openapi.json: %v\nin the contract but not served: %v", served, documented)
	}
}
