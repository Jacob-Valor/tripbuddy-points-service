package ledger

import (
	"context"
	"time"

	"github.com/paperplanehq/tripbuddy-points-service/internal/earn"
	"github.com/paperplanehq/tripbuddy-points-service/internal/platform/apperr"
)

// The staff user status view (intent 0046): one read of everything points holds that stops a user
// earning or spending. Points does not own users or bans: the ban, eligibility, deletion and age
// come from the backend's signed user events, so this is what points last received, never a way to
// change it (bans are made in the backend admin).

// UserRecord is a user's rows, read in one snapshot. A nil field means points has no row for it.
type UserRecord struct {
	Ban         *BanRecord
	Eligibility *EligibilityRecord
	Deletion    *DeletionRecord
	Age         *AgeRecord
	Member      *TestGroupMember
	LatestRun   *TestGroupRun // the latest test group change, whoever it concerns; nil when no test ever ran
	Wallet      *Wallet
	Locked      int // points still locked at the read instant (raw, as Repo.Wallet returns it)
}

// BanRecord is the user_status row (user.banned / user.unbanned, T37).
type BanRecord struct {
	Banned     bool
	Version    int64
	RecordedAt time.Time // when points stored it, not when the backend banned
}

// EligibilityRecord is the earn_eligibility row (user.earning_changed, intent 0018).
type EligibilityRecord struct {
	CanEarn    bool
	Reason     string
	Version    int64
	RecordedAt time.Time
}

// DeletionRecord is the account_deletions row (intent 0042).
type DeletionRecord struct {
	Pending     bool
	RequestedAt *time.Time // nil when not pending
	Version     int64
	RecordedAt  time.Time
}

// AgeRecord is the user_ages row (intent 0041); Age.Known is false when the dates are null.
type AgeRecord struct {
	Age        earn.Age
	Version    int64
	RecordedAt time.Time
}

// UserStatusRepo is the staff view's storage port; internal/ledger/pgrepo implements it.
type UserStatusRepo interface {
	// UserRecord reads every row of userID in one snapshot, with the wallet's locked points at now.
	UserRecord(ctx context.Context, userID string, now time.Time) (UserRecord, error)
}

// UserStatuses serves GET /api/v1/admin/users/{user_id}/status.
type UserStatuses struct {
	repo      UserStatusRepo
	testGroup earn.TestGroupSettings
	grace     time.Duration // cmd/deletion's DELETION_GRACE_DAYS, so the due date is the job's
	now       func() time.Time
}

func NewUserStatuses(repo UserStatusRepo, tg earn.TestGroupSettings, grace time.Duration, now func() time.Time) *UserStatuses {
	if now == nil {
		now = time.Now
	}
	return &UserStatuses{repo: repo, testGroup: tg, grace: grace, now: now}
}

// UserStatusView is the staff route's answer. Each section is null when points has no row for it.
type UserStatusView struct {
	UserID      string               `json:"user_id"`
	AsOf        time.Time            `json:"as_of"`
	LaoDate     string               `json:"lao_date"` // the day the age flags are for
	Ban         *BanView             `json:"ban"`
	Eligibility *EligibilityView     `json:"earn_eligibility"`
	Deletion    *DeletionView        `json:"deletion"`
	Age         *AgeView             `json:"age"`
	TestGroup   *TestGroupMembership `json:"test_group"`
	Wallet      *WalletView          `json:"wallet"`
}

type BanView struct {
	Banned     bool      `json:"banned"`
	Version    int64     `json:"version"`
	RecordedAt time.Time `json:"recorded_at"`
}

type EligibilityView struct {
	CanEarn    bool      `json:"can_earn"`
	Reason     string    `json:"reason"`
	Version    int64     `json:"version"`
	RecordedAt time.Time `json:"recorded_at"`
}

type DeletionView struct {
	Pending     bool       `json:"pending"`
	RequestedAt *time.Time `json:"requested_at"`
	// ForfeitDueAt is when cmd/deletion may forfeit the points: requested_at + the grace. The job
	// runs once a day, so the forfeit lands at its first run after this.
	ForfeitDueAt *time.Time `json:"forfeit_due_at"`
	GraceDays    int        `json:"grace_days"`
	Version      int64      `json:"version"`
	RecordedAt   time.Time  `json:"recorded_at"`
}

// AgeView never carries a birth date: only the two threshold dates and what they mean on LaoDate.
type AgeView struct {
	Known      bool      `json:"known"`
	Turns13On  *string   `json:"turns_13_on"`
	Turns18On  *string   `json:"turns_18_on"`
	Is13Plus   *bool     `json:"is_13_plus"` // null when not known
	Is18Plus   *bool     `json:"is_18_plus"`
	Version    int64     `json:"version"`
	RecordedAt time.Time `json:"recorded_at"`
}

// TestGroupMembership is the user's one assignment and whether it withholds points now.
type TestGroupMembership struct {
	RunID      int64     `json:"run_id"`
	InTest     bool      `json:"in_test"` // false: control group, earns normally
	AssignedAt time.Time `json:"assigned_at"`
	// WithheldUntil is assigned_at + the test length for a test user; null for control.
	WithheldUntil *time.Time `json:"withheld_until"`
	RunRunning    bool       `json:"run_running"` // the user's run is the running one
	WithheldNow   bool       `json:"withheld_now"`
}

var errNoUserRecord = apperr.New(apperr.NotFound, "NOT_FOUND", "points holds no record of this user")

// Status reads the user's rows; NOT_FOUND when points holds none at all (no wallet, no state from
// any user event, no test group assignment): an unknown id and a user who never touched points
// look the same here.
func (u *UserStatuses) Status(ctx context.Context, userID string) (UserStatusView, error) {
	if userID == "" {
		return UserStatusView{}, apperr.Validation("user_id is required")
	}
	now := u.now()
	r, err := u.repo.UserRecord(ctx, userID, now)
	if err != nil {
		return UserStatusView{}, err
	}
	if r.Ban == nil && r.Eligibility == nil && r.Deletion == nil && r.Age == nil && r.Member == nil && r.Wallet == nil {
		return UserStatusView{}, errNoUserRecord
	}
	today := earn.LaoDay(now)
	v := UserStatusView{UserID: userID, AsOf: now.UTC(), LaoDate: today.Format(time.DateOnly)}
	if b := r.Ban; b != nil {
		v.Ban = &BanView{Banned: b.Banned, Version: b.Version, RecordedAt: b.RecordedAt.UTC()}
	}
	if e := r.Eligibility; e != nil {
		v.Eligibility = &EligibilityView{CanEarn: e.CanEarn, Reason: e.Reason, Version: e.Version, RecordedAt: e.RecordedAt.UTC()}
	}
	if d := r.Deletion; d != nil {
		v.Deletion = &DeletionView{Pending: d.Pending, GraceDays: int(u.grace / (24 * time.Hour)), Version: d.Version,
			RecordedAt: d.RecordedAt.UTC()}
		if d.Pending && d.RequestedAt != nil {
			at, due := d.RequestedAt.UTC(), d.RequestedAt.Add(u.grace).UTC()
			v.Deletion.RequestedAt, v.Deletion.ForfeitDueAt = &at, &due
		}
	}
	if a := r.Age; a != nil {
		v.Age = ageView(*a, today)
	}
	if m := r.Member; m != nil {
		v.TestGroup = u.membership(*m, r.LatestRun, now)
	}
	if w := r.Wallet; w != nil {
		wv := walletView(*w, r.Locked)
		v.Wallet = &wv
	}
	return v, nil
}

// ageView reads the thresholds on Lao day today the way earn.Settings.DecideAge does: a user is 13+
// from turns_13_on itself.
func ageView(a AgeRecord, today time.Time) *AgeView {
	v := &AgeView{Known: a.Age.Known, Version: a.Version, RecordedAt: a.RecordedAt.UTC()}
	if !a.Age.Known {
		return v
	}
	d13, d18 := a.Age.Turns13On.Format(time.DateOnly), a.Age.Turns18On.Format(time.DateOnly)
	is13, is18 := !today.Before(a.Age.Turns13On), !today.Before(a.Age.Turns18On)
	v.Turns13On, v.Turns18On, v.Is13Plus, v.Is18Plus = &d13, &d18, &is13, &is18
	return v
}

// membership mirrors Service.inTestGroup for a user already assigned: withheld while the user's run
// is the running one, the user is in the test, and the test length has not passed.
func (u *UserStatuses) membership(m TestGroupMember, latest *TestGroupRun, now time.Time) *TestGroupMembership {
	running := latest != nil && latest.Running && latest.ID == m.RunID
	v := &TestGroupMembership{RunID: m.RunID, InTest: m.InTest, AssignedAt: m.AssignedAt.UTC(), RunRunning: running}
	if m.InTest {
		until := m.AssignedAt.Add(u.testGroup.Length).UTC()
		v.WithheldUntil = &until
		v.WithheldNow = running && u.testGroup.Withheld(m.AssignedAt, now)
	}
	return v
}
