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
	"github.com/paperplanehq/tripbuddy-points-service/internal/platform/apperr"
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

func (m *memRepo) Off(_ context.Context, keys ...string) ([]string, error) {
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

// A key is valid when Set accepts it; the grammar is the kill_switches.key CHECK (db vocabulary test).
func TestKeyGrammar(t *testing.T) {
	svc := killswitch.NewService(newMemRepo(), nil)
	set := func(k string) error {
		_, err := svc.Set(context.Background(), killswitch.Change{Key: k, Reason: "valid reason", ActorID: "a"})
		return err
	}
	for _, k := range []string{"earn.rule.post", "earn.rule.daily_login", "earn.category.daily", "earn.category.create",
		"earn.category.visit", "earn.category.play", "redeem.all", "redeem.issue", "redeem.vendor.v-42", "payout.all", "game.wheel", "game.sponsor.S_1"} {
		if err := set(k); err != nil {
			t.Errorf("%q rejected: %v", k, err)
		}
	}
	for _, k := range []string{"", "earn", "earn.rule.", "earn.rule.Post", "earn.category.admin", "redeem.issue.x", "redeem.vendor.", "redeem.vendor.a/b",
		"payout.all.x", "game.sponsor." + strings.Repeat("x", 65), "earn.rule.post ", "EARN.RULE.POST"} {
		if err := set(k); err == nil {
			t.Errorf("%q accepted", k)
		}
	}
}

func TestSet(t *testing.T) {
	repo := newMemRepo()
	svc := killswitch.NewService(repo, func() time.Time { return written })
	ctx := context.Background()

	got, err := svc.Set(ctx, killswitch.Change{Key: "earn.rule.post", Off: true, Reason: "  abuse wave  ", ActorID: " admin-1 "})
	if err != nil {
		t.Fatal(err)
	}
	want := killswitch.Switch{Key: "earn.rule.post", Off: true, Reason: "abuse wave", ChangedBy: "admin-1", ChangedAt: written}
	if got != want || len(repo.changes) != 1 || repo.changes[0] != want {
		t.Fatalf("got %+v, changes %+v", got, repo.changes)
	}

	for name, c := range map[string]struct {
		change killswitch.Change
		code   string
		msg    string
	}{
		"bad key":      {killswitch.Change{Key: "earn.rule.Post!", Reason: "valid reason", ActorID: "a"}, "VALIDATION_ERROR", "unknown kill switch key"},
		"short reason": {killswitch.Change{Key: "payout.all", Reason: " abcd ", ActorID: "a"}, "REASON_REQUIRED", "A reason of at least 5 characters is required"},
		"no actor":     {killswitch.Change{Key: "payout.all", Reason: "valid reason", ActorID: "  "}, "VALIDATION_ERROR", "actor_id is required"},
	} {
		t.Run(name, func(t *testing.T) {
			_, err := svc.Set(ctx, c.change)
			if ae, ok := apperr.As(err); !ok || ae.Kind != apperr.Invalid || ae.Code != c.code || ae.Message != c.msg {
				t.Errorf("err = %v, want %s %q", err, c.code, c.msg)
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
}

func TestList(t *testing.T) {
	repo := newMemRepo()
	svc := killswitch.NewService(repo, nil)
	ctx := context.Background()
	if list, err := svc.List(ctx); err != nil || list == nil || len(list) != 0 {
		t.Fatalf("empty list = %#v %v", list, err)
	}
	repo.failOn = "List"
	if _, err := svc.List(ctx); !errors.Is(err, errFail) {
		t.Errorf("err = %v", err)
	}
}
