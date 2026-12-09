package ledger_test

import (
	"context"
	"strconv"

	"github.com/paperplanehq/tripbuddy-points-service/internal/earn"
	"github.com/paperplanehq/tripbuddy-points-service/internal/ledger"
)

// The memRepo side of the account lifecycle (intents 0041-0043).

func (m *memRepo) UserAge(_ context.Context, userID string) (earn.Age, error) {
	return m.ages[userID].Age, m.fail("UserAge")
}

func (m *memRepo) ApplyUserAge(_ context.Context, a ledger.UserAge) (bool, error) {
	if err := m.fail("ApplyUserAge"); err != nil {
		return false, err
	}
	if old, ok := m.ages[a.UserID]; ok && old.Version >= a.Version {
		return false, nil
	}
	m.ages[a.UserID] = a
	return true, nil
}

func (m *memRepo) AccountDeletion(_ context.Context, userID string) (ledger.AccountDeletion, bool, error) {
	d, ok := m.deletions[userID]
	return d, ok, m.fail("AccountDeletion")
}

func (m *memRepo) ApplyAccountDeletion(_ context.Context, d ledger.AccountDeletion) (bool, error) {
	if err := m.fail("ApplyAccountDeletion"); err != nil {
		return false, err
	}
	if old, ok := m.deletions[d.UserID]; ok && old.Version >= d.Version {
		return false, nil
	}
	m.deletions[d.UserID] = d
	return true, nil
}

func (m *memRepo) TestGroupRun(context.Context) (ledger.TestGroupRun, bool, error) {
	if err := m.fail("TestGroupRun"); err != nil || len(m.runs) == 0 {
		return ledger.TestGroupRun{}, false, err
	}
	return m.runs[len(m.runs)-1], true, nil
}

func (m *memRepo) TestGroupMember(_ context.Context, userID string) (ledger.TestGroupMember, bool, error) {
	t, ok := m.members[userID]
	return t, ok, m.fail("TestGroupMember")
}

func (m *memRepo) TestGroupCounts(_ context.Context, runID int64) (int, int, error) {
	var in, out int
	for _, t := range m.members {
		switch {
		case t.RunID != runID:
		case t.InTest:
			in++
		default:
			out++
		}
	}
	return in, out, m.fail("TestGroupCounts")
}

func (m *memRepo) InsertTestGroupMember(_ context.Context, t ledger.TestGroupMember) error {
	if err := m.fail("InsertTestGroupMember"); err != nil {
		return err
	}
	if _, ok := m.members[t.UserID]; !ok {
		m.members[t.UserID] = t
	}
	return nil
}

// startRun appends a test_group_changes row.
func (m *memRepo) startRun(running bool, split string) ledger.TestGroupRun {
	r := ledger.TestGroupRun{ID: int64(len(m.runs) + 1), Running: running, Split: split}
	m.runs = append(m.runs, r)
	return r
}

func (m *memRepo) DeletionForfeits(_ context.Context, userID string, version int64) (int, error) {
	n := 0
	for _, e := range m.entries {
		if e.UserID == userID && e.SourceType == ledger.SourceDeletion && e.SourceID == strconv.FormatInt(version, 10) {
			n++
		}
	}
	return n, m.fail("DeletionForfeits")
}
