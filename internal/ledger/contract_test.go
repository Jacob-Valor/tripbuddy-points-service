package ledger_test

import (
	"context"
	"encoding/json"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/paperplanehq/tripbuddy-points-service/internal/earn"
	"github.com/paperplanehq/tripbuddy-points-service/internal/ledger"
	"github.com/paperplanehq/tripbuddy-points-service/internal/platform/apperr"
)

// The pinned producer vectors (contracts/upstream/core) must be accepted or refused exactly as
// they say, by the real validation path.
func TestUpstreamPostCreatedVectors(t *testing.T) {
	runVectors(t, "../../contracts/upstream/core/events/vectors/post.created.*.json", 6)
}

// The user event and post.deleted vectors (contracts/events) must be accepted or refused exactly as
// they say.
func TestUserEventVectors(t *testing.T) {
	runVectors(t, "../../contracts/events/vectors/user.*.json", 26)
}

func TestPostDeletedVectors(t *testing.T) {
	runVectors(t, "../../contracts/events/vectors/post.deleted.*.json", 3)
}

// The voucher snapshot events' refusals need no storage; their accepted vectors run against
// Postgres (pgrepo TestVoucherEventVectors), since the in-memory repo keeps no vouchers.
func TestVoucherEventInvalidVectors(t *testing.T) {
	runVectors(t, "../../contracts/events/vectors/reward.upserted.invalid-*.json", 5)
	runVectors(t, "../../contracts/events/vectors/vendor.staff_changed.invalid-*.json", 2)
	runVectors(t, "../../contracts/events/vectors/vendor.closed.invalid-*.json", 1)
}

// review.created and review.deleted (intent 0050): the vectors' expected answers.
func TestReviewVectors(t *testing.T) {
	runVectors(t, "../../contracts/events/vectors/review.*.json", 7)
}

// runVectors sends each vector ({"expect", "event"}) through HandleEvent on an empty ledger.
func runVectors(t *testing.T, glob string, minFiles int, seed ...func(*memRepo)) {
	t.Helper()
	files, _ := filepath.Glob(glob)
	if len(files) < minFiles {
		t.Fatalf("vectors = %v", files)
	}
	clock := time.Date(2026, 11, 23, 3, 20, 0, 0, time.UTC) // 5 min after the vectors' occurred_at
	for _, f := range files {
		t.Run(filepath.Base(f), func(t *testing.T) {
			var v struct {
				Expect string          `json:"expect"`
				Event  json.RawMessage `json:"event"`
			}
			raw, _ := os.ReadFile(f) //nolint:gosec // repo file from a fixed glob
			if err := json.Unmarshal(raw, &v); err != nil {
				t.Fatal(err)
			}
			var ev ledger.Event
			if err := json.Unmarshal(v.Event, &ev); err != nil {
				t.Fatal(err)
			}
			repo := newMemRepo()
			for _, s := range seed {
				s(repo)
			}
			svc := ledger.NewService(repo, offSwitches{}, earn.Default, func() time.Time { return clock })
			_, err := svc.HandleEvent(context.Background(), ev, v.Event)
			switch be, _ := apperr.As(err); {
			case v.Expect == "accepted" && err != nil:
				t.Errorf("refused: %v", err)
			case v.Expect != "accepted" && (be == nil || be.Code != v.Expect):
				t.Errorf("err = %v, want %s", err, v.Expect)
			}
		})
	}
}

// Each schema this service owns as a consumer names its type and lists exactly the fields of its
// payload struct, all required except the optional ones named below.
func TestUserEventSchemasMatchPayload(t *testing.T) {
	optional := map[string][]string{ledger.EventUserBanned: {"kind", "until"}} // intent 0043 proposal 7
	for typ, payload := range map[string]any{
		// Voucher snapshots (intent 0034): every field present, nullable ones included.
		ledger.EventUserBanned:            ledger.BanEvent{Kind: ledger.BanTimed, Until: new(time.Now())},
		ledger.EventUserUnbanned:          ledger.UserEvent{},
		ledger.EventPostDeleted:           ledger.PostDeleted{},
		ledger.EventRewardUpserted:        ledger.RewardEvent{},
		ledger.EventVendorStaffChanged:    ledger.VendorStaffEvent{},
		ledger.EventVendorClosed:          ledger.VendorClosedEvent{},
		ledger.EventReviewDeleted:         ledger.ReviewDeletion{},
		ledger.EventUserAgeChanged:        ledger.AgeEvent{},
		ledger.EventUserDeletionRequested: ledger.UserEvent{},
		ledger.EventUserDeletionCancelled: ledger.UserEvent{},
	} {
		b, _ := json.Marshal(payload)
		var data map[string]any
		_ = json.Unmarshal(b, &data)
		want := slices.Sorted(maps.Keys(data))
		t.Run(typ, func(t *testing.T) {
			raw, err := os.ReadFile("../../contracts/events/" + typ + ".v1.schema.json") //nolint:gosec // repo file named by a constant
			if err != nil {
				t.Fatal(err)
			}
			var schema struct {
				Properties struct {
					Type struct {
						Const string `json:"const"`
					} `json:"type"`
					Data struct {
						Properties map[string]json.RawMessage `json:"properties"`
						Required   []string                   `json:"required"`
					} `json:"data"`
				} `json:"properties"`
			}
			if err := json.Unmarshal(raw, &schema); err != nil {
				t.Fatal(err)
			}
			if schema.Properties.Type.Const != typ {
				t.Errorf("type const = %q", schema.Properties.Type.Const)
			}
			if got := slices.Sorted(maps.Keys(schema.Properties.Data.Properties)); !slices.Equal(got, want) {
				t.Errorf("data properties %v, UserEvent fields %v", got, want)
			}
			required := slices.DeleteFunc(slices.Clone(want), func(f string) bool { return slices.Contains(optional[typ], f) })
			if got := slices.Sorted(slices.Values(schema.Properties.Data.Required)); !slices.Equal(got, required) {
				t.Errorf("data required %v, want %v", got, required)
			}
		})
	}
}

// The feed item this service sends has exactly the fields its published schema lists.
func TestFeedItemMatchesSchema(t *testing.T) {
	raw, err := os.ReadFile("../../contracts/events/points.feed-item.v1.schema.json")
	if err != nil {
		t.Fatal(err)
	}
	var schema struct {
		Properties map[string]json.RawMessage `json:"properties"`
		Required   []string                   `json:"required"`
	}
	if err := json.Unmarshal(raw, &schema); err != nil {
		t.Fatal(err)
	}
	b, _ := json.Marshal(ledger.FeedItem{ID: 1})
	var item map[string]any
	_ = json.Unmarshal(b, &item)
	got, want := slices.Sorted(maps.Keys(item)), slices.Sorted(maps.Keys(schema.Properties))
	if !slices.Equal(got, want) {
		t.Errorf("FeedItem fields %v, schema %v", got, want)
	}
	slices.Sort(schema.Required)
	if !slices.Equal(schema.Required, want) {
		t.Errorf("required %v, properties %v", schema.Required, want)
	}
}

// review.created's schema names exactly the fields earn.ReviewCreated reads; the optional ones
// (vendor_id, text_sha256, phone_id, device_id) are the omitempty fields.
func TestReviewCreatedSchemaMatchesPayload(t *testing.T) {
	b, _ := json.Marshal(earn.ReviewCreated{})
	var data map[string]any
	_ = json.Unmarshal(b, &data)
	required := slices.Sorted(maps.Keys(data))
	all := slices.Sorted(slices.Values(append(slices.Clone(required), "vendor_id", "text_sha256", "phone_id", "device_id")))
	raw, err := os.ReadFile("../../contracts/events/review.created.v1.schema.json")
	if err != nil {
		t.Fatal(err)
	}
	var schema struct {
		Properties struct {
			Data struct {
				Properties map[string]json.RawMessage `json:"properties"`
				Required   []string                   `json:"required"`
			} `json:"data"`
		} `json:"properties"`
	}
	if err := json.Unmarshal(raw, &schema); err != nil {
		t.Fatal(err)
	}
	if got := slices.Sorted(maps.Keys(schema.Properties.Data.Properties)); !slices.Equal(got, all) {
		t.Errorf("data properties %v, Go fields %v", got, all)
	}
	if got := slices.Sorted(slices.Values(schema.Properties.Data.Required)); !slices.Equal(got, required) {
		t.Errorf("data required %v, Go non-omitempty fields %v", got, required)
	}
}
