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
	files, _ := filepath.Glob("../../contracts/upstream/core/events/vectors/post.created.*.json")
	if len(files) < 4 {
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
			svc := ledger.NewService(newMemRepo(), offSwitches{}, earn.Default, func() time.Time { return clock })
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
