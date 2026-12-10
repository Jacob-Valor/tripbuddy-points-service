package ledger

import (
	"context"
	"slices"
	"strings"
	"time"

	"github.com/paperplanehq/tripbuddy-points-service/internal/earn"
	"github.com/paperplanehq/tripbuddy-points-service/internal/platform/apperr"
)

// The test group control (intent 0054, RM §8.1): staff start a run with its split and end it; the
// earn rules assign and withhold (EarnRefusal). Each change is an append-only test_group_changes
// row with who and why, so the table is its own audit.

// MinTestGroupReasonLen is the shortest reason a change accepts (the test_group_changes CHECK; the
// same length as audit.MinReasonLen, tied by the db vocabulary test).
const MinTestGroupReasonLen = 5

// TestGroupChange is one staff start (Running, with Split) or end.
type TestGroupChange struct {
	Running bool
	Split   string
	Reason  string
	ActorID string
}

// TestGroupState is what the staff route reads: the latest change, the latest start (the run whose
// members are counted) and the size of its two groups.
type TestGroupState struct {
	Latest    *TestGroupRun // nil when no test ever ran
	Start     *TestGroupRun // nil when no test ever started
	InTest    int
	InControl int
}

// TestGroupRepo is the staff side's storage port; internal/ledger/pgrepo implements it.
type TestGroupRepo interface {
	TestGroupState(ctx context.Context) (TestGroupState, error)
	// ChangeTestGroup appends c after check accepted the latest change, serialised against other
	// changes; check's error aborts it.
	ChangeTestGroup(ctx context.Context, c TestGroupChange, check func(latest TestGroupRun, ok bool) error) (TestGroupRun, error)
}

// TestGroups serves the staff test group routes.
type TestGroups struct {
	repo     TestGroupRepo
	settings earn.TestGroupSettings
}

func NewTestGroups(repo TestGroupRepo, s earn.TestGroupSettings) *TestGroups {
	return &TestGroups{repo: repo, settings: s}
}

// TestGroupView is GET /api/v1/admin/test-group.
type TestGroupView struct {
	Running   bool       `json:"running"`
	RunID     *int64     `json:"run_id"` // the latest started run
	Split     *string    `json:"split"`  // of that run
	StartedAt *time.Time `json:"started_at"`
	EndedAt   *time.Time `json:"ended_at"` // set when the latest change ended the run
	// SplitBP is the share of new users the test takes now (basis points); 0 when not running.
	SplitBP     int `json:"split_bp"`
	InTest      int `json:"in_test"`
	InControl   int `json:"in_control"`
	MinPerGroup int `json:"min_per_group"`
	LengthDays  int `json:"length_days"`
}

func (g *TestGroups) State(ctx context.Context) (TestGroupView, error) {
	st, err := g.repo.TestGroupState(ctx)
	if err != nil {
		return TestGroupView{}, err
	}
	v := TestGroupView{InTest: st.InTest, InControl: st.InControl, MinPerGroup: g.settings.MinPerGroup,
		LengthDays: int(g.settings.Length / (24 * time.Hour))}
	if st.Start != nil {
		v.RunID, v.Split, v.StartedAt = &st.Start.ID, &st.Start.Split, &st.Start.ChangedAt
	}
	if st.Latest != nil {
		v.Running = st.Latest.Running
		if !st.Latest.Running {
			v.EndedAt = &st.Latest.ChangedAt
		}
	}
	if v.Running && st.Start != nil {
		v.SplitBP = g.settings.SplitBP(st.Start.Split, st.InTest, st.InControl)
	}
	return v, nil
}

// Change starts or ends the test. Starting needs a split and no running test (409
// TEST_GROUP_RUNNING); ending needs a running one (409 TEST_GROUP_NOT_RUNNING). Ending releases
// every member at once; a later start is a new run, and earlier members stay out of it.
func (g *TestGroups) Change(ctx context.Context, c TestGroupChange) (TestGroupRun, error) {
	c.Reason = strings.TrimSpace(c.Reason)
	switch {
	case c.ActorID == "":
		return TestGroupRun{}, apperr.Validation("actor is required")
	case len([]rune(c.Reason)) < MinTestGroupReasonLen:
		return TestGroupRun{}, apperr.Validation("reason must be at least 5 characters")
	case c.Running && !slices.Contains(earn.TestGroupSplits, c.Split):
		return TestGroupRun{}, apperr.Validation("split must be one of standard, small")
	case !c.Running && c.Split != "":
		return TestGroupRun{}, apperr.Validation("split is only given when starting the test")
	}
	return g.repo.ChangeTestGroup(ctx, c, func(latest TestGroupRun, ok bool) error {
		running := ok && latest.Running
		if c.Running && running {
			return apperr.New(apperr.Conflict, "TEST_GROUP_RUNNING", "The test group is already running; end it first")
		}
		if !c.Running && !running {
			return apperr.New(apperr.Conflict, "TEST_GROUP_NOT_RUNNING", "No test group is running")
		}
		return nil
	})
}
