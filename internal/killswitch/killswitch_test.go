package killswitch_test

import (
	"context"
	"errors"
	"maps"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/paperplanehq/tripbuddy-points-service/internal/killswitch"
	"github.com/paperplanehq/tripbuddy-points-service/internal/ledger"
)

// memRepo is an in-memory killswitch.Repo; failOn makes the named method fail without writing.
type memRepo struct {
	switches map[string]killswitch.Switch
	changes  []killswitch.Switch
	failOn   string
}

var errFail = errors.New("injected repo failure")

func newMemRepo() *memRepo { return &memRepo{switches: map[string]killswitch.Switch{}} }

func (m *memRepo) List(context.Context) ([]killswitch.Switch, error) {
	if m.failOn == "List" {
		return nil, errFail
	}
	var out []killswitch.Switch
	for _, k := range slices.Sorted(maps.Keys(m.switches)) {
		out = append(out, m.switches[k])
	}
	return out, nil
}

func (m *memRepo) Off(_ context.Context, keys []string) ([]string, error) {
	if m.failOn == "Off" {
		return nil, errFail
	}
	var off []string
	for _, k := range keys {
		if m.switches[k].Off {
			off = append(off, k)
		}
	}
	return off, nil
}

func (m *memRepo) Save(_ context.Context, s killswitch.Switch) (killswitch.Switch, error) {
	if m.failOn == "Save" {
		return killswitch.Switch{}, errFail
	}
	m.switches[s.Key] = s
	m.changes = append(m.changes, s)
	return s, nil
}

var written = time.Date(2026, 11, 23, 4, 0, 0, 0, time.UTC)

func TestValidKey(t *testing.T) {
	for _, k := range []string{"earn.rule.post", "earn.rule.daily_login", "earn.category.daily", "earn.category.create",
		"earn.category.visit", "earn.category.play", "redeem.all", "redeem.vendor.v-42", "payout.all", "game.wheel", "game.sponsor.S_1"} {
		if !killswitch.ValidKey(k) {
			t.Errorf("%q rejected", k)
		}
	}
	for _, k := range []string{"", "earn", "earn.rule.", "earn.rule.Post", "earn.category.admin", "redeem.vendor.", "redeem.vendor.a/b",
		"payout.all.x", "game.sponsor." + strings.Repeat("x", 65), "earn.rule.post ", "EARN.RULE.POST"} {
		if killswitch.ValidKey(k) {
			t.Errorf("%q accepted", k)
		}
	}
}

// TestLedgerPauseKeys: the keys the ledger checks are valid switch keys, and the ones this package names.
func TestLedgerPauseKeys(t *testing.T) {
	want := []string{killswitch.EarnRulePost, killswitch.EarnCategoryCreate}
	if !slices.Equal(ledger.EarnPauseKeys, want) {
		t.Fatalf("ledger.EarnPauseKeys = %v, want %v", ledger.EarnPauseKeys, want)
	}
	for _, k := range ledger.EarnPauseKeys {
		if !killswitch.ValidKey(k) {
			t.Errorf("%q is not a valid key", k)
		}
	}
}

func TestSet(t *testing.T) {
	repo := newMemRepo()
	svc := killswitch.NewService(repo, func() time.Time { return written.Add(700 * time.Nanosecond) })
	ctx := context.Background()

	got, err := svc.Set(ctx, killswitch.Change{Key: "earn.rule.post", Off: true, Reason: "  abuse wave  ", ActorID: " admin-1 "})
	if err != nil {
		t.Fatal(err)
	}
	want := killswitch.Switch{Key: "earn.rule.post", Off: true, Reason: "abuse wave", ChangedBy: "admin-1", ChangedAt: written}
	if got != want || len(repo.changes) != 1 || repo.changes[0] != want {
		t.Fatalf("got %+v, changes %+v", got, repo.changes)
	}
	if off, err := svc.Off(ctx, killswitch.EarnRulePost, killswitch.EarnCategoryCreate); err != nil || !slices.Equal(off, []string{"earn.rule.post"}) {
		t.Errorf("Off = %v %v", off, err)
	}

	for name, c := range map[string]struct {
		change killswitch.Change
		msg    string
	}{
		"bad key":      {killswitch.Change{Key: "earn.rule.Post!", Reason: "valid reason", ActorID: "a"}, "unknown kill switch key"},
		"short reason": {killswitch.Change{Key: "payout.all", Reason: " abcd ", ActorID: "a"}, "reason must be at least 5 characters"},
		"no actor":     {killswitch.Change{Key: "payout.all", Reason: "valid reason", ActorID: "  "}, "actor_id is required"},
	} {
		t.Run(name, func(t *testing.T) {
			_, err := svc.Set(ctx, c.change)
			var ke *killswitch.Error
			if !errors.As(err, &ke) || ke.Code != "VALIDATION_ERROR" || ke.Message != c.msg {
				t.Errorf("err = %v, want %q", err, c.msg)
			}
		})
	}
	if len(repo.changes) != 1 {
		t.Errorf("rejected changes were saved: %+v", repo.changes)
	}
	// Five runes, not five bytes.
	if _, err := svc.Set(ctx, killswitch.Change{Key: "payout.all", Reason: "ປິດໄວ້", ActorID: "a"}); err != nil {
		t.Errorf("Lao reason: %v", err)
	}
	repo.failOn = "Save"
	if _, err := svc.Set(ctx, killswitch.Change{Key: "redeem.all", Off: true, Reason: "valid reason", ActorID: "a"}); !errors.Is(err, errFail) {
		t.Errorf("Save failure: %v", err)
	}
	repo.failOn = "Off"
	if _, err := svc.Off(ctx, killswitch.EarnRulePost); !errors.Is(err, errFail) {
		t.Errorf("Off failure: %v", err)
	}
	if (&killswitch.Error{Code: "C", Message: "m"}).Error() != "C: m" {
		t.Error("Error() format")
	}
}

func TestList(t *testing.T) {
	repo := newMemRepo()
	svc := killswitch.NewService(repo, nil)
	ctx := context.Background()
	if list, err := svc.List(ctx); err != nil || list == nil || len(list) != 0 {
		t.Fatalf("empty list = %#v %v", list, err)
	}
	for _, k := range []string{"redeem.all", "earn.rule.post"} {
		if _, err := svc.Set(ctx, killswitch.Change{Key: k, Off: k == "redeem.all", Reason: "incident 42", ActorID: "admin-1"}); err != nil {
			t.Fatal(err)
		}
	}
	list, err := svc.List(ctx)
	if err != nil || len(list) != 2 || list[0].Key != "earn.rule.post" || list[1].Key != "redeem.all" || !list[1].Off {
		t.Fatalf("list = %+v %v", list, err)
	}
	repo.failOn = "List"
	if _, err := svc.List(ctx); !errors.Is(err, errFail) {
		t.Errorf("err = %v", err)
	}
}
