package ledger_test

import (
	"context"
	"fmt"
	"maps"
	"slices"
	"time"

	"github.com/paperplanehq/tripbuddy-points-service/internal/earn"
	"github.com/paperplanehq/tripbuddy-points-service/internal/ledger"
)

// memRepo's streak_days, with the table's keys and CHECKs (00055) as errors.

func (m *memRepo) StreakState(_ context.Context, userID string) (ledger.StreakRecord, error) {
	var rec ledger.StreakRecord
	for _, d := range m.streaks {
		if d.UserID != userID {
			continue
		}
		rec.Version = max(rec.Version, d.Version)
		if d.LaoDay.After(rec.LastDecided) {
			rec.LastDecided = d.LaoDay
		}
		if d.Freeze == earn.FreezeFree && d.LaoDay.After(rec.LastFreeFreeze) {
			rec.LastFreeFreeze = d.LaoDay
		}
		if d.Kind != earn.StreakRefused && d.LaoDay.After(rec.LastDay) {
			rec.LastDay, rec.Days, rec.BoughtFreezes = d.LaoDay, d.Days, d.BoughtFreezes
		}
	}
	for _, d := range m.streaks {
		if d.UserID == userID && d.Kind == earn.StreakRefused && d.LaoDay.After(rec.LastDay) &&
			(rec.FirstRefused.IsZero() || d.LaoDay.Before(rec.FirstRefused)) {
			rec.FirstRefused = d.LaoDay
		}
	}
	return rec, m.fail("StreakState")
}

func (m *memRepo) InsertStreakDay(_ context.Context, d ledger.StreakDay) error {
	if err := m.fail("InsertStreakDay"); err != nil {
		return err
	}
	for _, x := range m.streaks {
		if x.UserID == d.UserID && (x.Version == d.Version || x.LaoDay.Equal(d.LaoDay)) {
			return fmt.Errorf("streak_days unique violation: %+v", d)
		}
	}
	refused, saved := d.Kind == earn.StreakRefused, d.Kind == earn.StreakSaved
	ok := slices.Contains(earn.StreakKinds, d.Kind) && slices.Contains(earn.StreakOutcomes, d.Outcome) &&
		refused == (d.Days == 0) && saved == (d.Freeze != "") && saved == (d.Outcome == earn.OutcomeSaved) &&
		(d.Kind == earn.StreakCounted || (d.Points == 0 && !d.Day7)) &&
		(d.Points > 0) == (d.EntryID != nil) && (d.BonusEntryID == nil || d.Day7) && d.Version > 0
	if !ok {
		return fmt.Errorf("streak_days check violation: %+v", d)
	}
	m.streaks = append(m.streaks, d)
	return nil
}

func (m *memRepo) StreakCandidates(_ context.Context, day, since time.Time, after string, limit int) ([]ledger.StreakCandidate, error) {
	if err := m.fail("StreakCandidates"); err != nil {
		return nil, err
	}
	users := map[string]bool{}
	for _, d := range m.streaks {
		users[d.UserID] = true
	}
	var out []ledger.StreakCandidate
	for _, u := range slices.Sorted(maps.Keys(users)) {
		if u <= after || len(out) == limit {
			continue
		}
		rec, _ := m.StreakState(context.Background(), u)
		if rec.LastDay.IsZero() || rec.LastDay.Before(since) || !rec.LastDay.Before(day) || !rec.LastDecided.Before(day) {
			continue
		}
		out = append(out, ledger.StreakCandidate{UserID: u, State: rec.StreakState})
	}
	return out, nil
}
