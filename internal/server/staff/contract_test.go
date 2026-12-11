package staff_test

import (
	"encoding/json"
	"os"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/paperplanehq/tripbuddy-points-service/internal/auth"

	"github.com/paperplanehq/tripbuddy-points-service/internal/adjust"
	"github.com/paperplanehq/tripbuddy-points-service/internal/creator"
	"github.com/paperplanehq/tripbuddy-points-service/internal/creatorcash"
	creatorcashhttp "github.com/paperplanehq/tripbuddy-points-service/internal/creatorcash/handler"
	"github.com/paperplanehq/tripbuddy-points-service/internal/earn"
	"github.com/paperplanehq/tripbuddy-points-service/internal/issue"
	"github.com/paperplanehq/tripbuddy-points-service/internal/ledger"
	"github.com/paperplanehq/tripbuddy-points-service/internal/monitor"
	"github.com/paperplanehq/tripbuddy-points-service/internal/payable"
	"github.com/paperplanehq/tripbuddy-points-service/internal/payout"
	"github.com/paperplanehq/tripbuddy-points-service/internal/platform/contract"
)

// TestEnumsMatchGo: the contract's enums (the dashboard generates its runtime lists from them) are
// the Go vocabularies.
func TestEnumsMatchGo(t *testing.T) {
	raw, err := os.ReadFile("../../../contracts/http/admin.openapi.json")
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
		"Permission":        {auth.PermRead, auth.PermAdjust, auth.PermApprove, auth.PermKillSwitch, auth.PermReport, auth.PermPayout, auth.PermBan},
		"AdjustmentStatus":  {adjust.StatusPending, adjust.StatusApproved, adjust.StatusRejected, adjust.StatusExpired, adjust.StatusWithdrawn},
		"EntryType":         ledger.EntryTypes,
		"EntryCategory":     append(slices.Clone(earn.Categories), ledger.CategoryAdmin),
		"AlertSeverity":     {string(monitor.P1), string(monitor.P2)},
		"IssueKind":         issue.Kinds,
		"IssueStatus":       issue.Statuses,
		"CampaignStatus":    issue.CampaignStatuses,
		"CreatorBasis":      creator.Bases,
		"ReviewStatus":      ledger.ReviewStatuses,
		"ReviewQueue":       ledger.ReviewQueues,
		"ReviewFlag":        earn.ReviewFlags,
		"TestGroupSplit":    earn.TestGroupSplits,
		"EligibilityReason": ledger.EarnReasons,
		"HoldState":         creatorcashhttp.HoldStates,
		"GuaranteeOutcome":  creatorcash.GuaranteeOutcomes,
		"AdjustmentTarget":  adjust.Targets,
		"CreatorCashKind":   adjust.CashKinds,
		"DisputeStatus":     adjust.DisputeStatuses,
		"DisputeChannel":    adjust.Channels,
		// Vendor payable (intent 0026).
		"VendorPaymentKind":   payable.Kinds,
		"VendorPaymentStatus": payable.Statuses,
		"VendorDisputeStatus": payable.DisputeStatuses,
		// Creator payout (intent 0043).
		"PayoutBatchKind":     payout.Kinds,
		"PayoutBatchStatus":   payout.Statuses,
		"PayoutLineStatus":    payout.LineStatuses,
		"PayoutCancelCause":   payout.CancelCauses,
		"PayoutLeftOutReason": payout.Reasons,
		"PayoutHoldKind":      payout.HoldKinds,
		"PayoutHoldOutcome":   payout.HoldOutcomes,
		"VoucherStatus":       {ledger.VoucherIssued, ledger.VoucherRedeemed, ledger.VoucherCancelled, ledger.VoucherExpired, ledger.VoucherRefused},
	}
	for name, vals := range want {
		if got := doc.Components.Schemas[name].Enum; !slices.Equal(got, vals) {
			t.Errorf("%s: contract %v, Go %v", name, got, vals)
		}
	}
}

func TestRoutesMatchContract(t *testing.T) {
	served, documented, err := contract.Diff(newRouter(&fake{}), "../../../contracts/http/admin.openapi.json")
	if err != nil {
		t.Fatal(err)
	}
	if len(served) > 0 || len(documented) > 0 {
		t.Errorf("served but not in contracts/http/admin.openapi.json: %v\nin the contract but not served: %v", served, documented)
	}
}

// TestStaffRoutesDocumentRateLimit: every staff operation sits behind the per-user limit, so each
// documents its 429 with Retry-After.
func TestStaffRoutesDocumentRateLimit(t *testing.T) {
	raw, err := os.ReadFile("../../../contracts/http/admin.openapi.json")
	if err != nil {
		t.Fatal(err)
	}
	var doc struct {
		Paths map[string]map[string]struct {
			Responses map[string]struct {
				Headers map[string]any `json:"headers"`
			} `json:"responses"`
		} `json:"paths"`
	}
	if err := json.Unmarshal(raw, &doc); err != nil {
		t.Fatal(err)
	}
	for path, ops := range doc.Paths {
		if !strings.HasPrefix(path, "/api/v1/admin/") {
			continue
		}
		for method, op := range ops {
			if r, ok := op.Responses["429"]; !ok || r.Headers["Retry-After"] == nil {
				t.Errorf("%s %s: no 429 with Retry-After", method, path)
			}
		}
	}
}

// TestAudienceMatchesDashboard: the dashboard rejects an identity token without this audience, so
// the two literals must agree.
func TestAudienceMatchesDashboard(t *testing.T) {
	raw, err := os.ReadFile("../../../web/src/lib/api/identity-client.ts")
	if err != nil {
		t.Fatal(err)
	}
	if want := `AUDIENCE = "` + auth.StaffAudience + `"`; !strings.Contains(string(raw), want) {
		t.Errorf("web/src/lib/api/identity-client.ts does not contain %s", want)
	}
}

// TestListLimitMatchesContract: the adjustments `limit` maximum and default in the contract are
// adjust's, and the dashboard's page size (web/src/features/adjustments/status.ts LIST_LIMIT) is the maximum.
func TestListLimitMatchesContract(t *testing.T) {
	raw, err := os.ReadFile("../../../contracts/http/admin.openapi.json")
	if err != nil {
		t.Fatal(err)
	}
	var doc struct {
		Paths map[string]map[string]struct {
			Parameters []struct {
				Name   string `json:"name"`
				Schema struct {
					Default int `json:"default"`
					Maximum int `json:"maximum"`
				} `json:"schema"`
			} `json:"parameters"`
		} `json:"paths"`
	}
	if err := json.Unmarshal(raw, &doc); err != nil {
		t.Fatal(err)
	}
	// The creators list uses the same rule (intent 0041 req. 11).
	if creator.MaxListLimit != adjust.MaxListLimit || creator.DefaultListLimit != adjust.DefaultListLimit {
		t.Errorf("creator limits %d/%d differ from adjust's", creator.DefaultListLimit, creator.MaxListLimit)
	}
	for _, path := range []string{"/api/v1/admin/adjustments", "/api/v1/admin/creators"} {
		found := false
		for _, p := range doc.Paths[path]["get"].Parameters {
			if p.Name != "limit" {
				continue
			}
			found = true
			if p.Schema.Maximum != adjust.MaxListLimit || p.Schema.Default != adjust.DefaultListLimit {
				t.Errorf("%s: contract limit default %d maximum %d, Go %d and %d", path, p.Schema.Default, p.Schema.Maximum, adjust.DefaultListLimit, adjust.MaxListLimit)
			}
		}
		if !found {
			t.Errorf("%s has no limit parameter", path)
		}
	}
	status, err := os.ReadFile("../../../web/src/features/adjustments/status.ts")
	if err != nil {
		t.Fatal(err)
	}
	if want := "LIST_LIMIT = " + strconv.Itoa(adjust.MaxListLimit) + ";"; !strings.Contains(string(status), want) {
		t.Errorf("web status.ts does not contain %q", want)
	}
}
