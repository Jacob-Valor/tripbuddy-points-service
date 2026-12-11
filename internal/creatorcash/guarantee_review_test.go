package creatorcash_test

import (
	"context"
	"slices"
	"testing"
	"time"

	"github.com/paperplanehq/tripbuddy-points-service/internal/audit"
	"github.com/paperplanehq/tripbuddy-points-service/internal/creatorcash"
	"github.com/paperplanehq/tripbuddy-points-service/internal/platform/apperr"
)

func code(err error) string {
	if e, ok := apperr.As(err); ok {
		return e.Code
	}
	if err != nil {
		return err.Error()
	}
	return ""
}

// TestGuaranteeLimits (req. 9.6): 10 lines and 1,500,000 LAK a month, 6 top-ups a creator, 10
// creators ever; a creator already approved once is not a new creator.
func TestGuaranteeLimits(t *testing.T) {
	for _, c := range []struct {
		name   string
		counts creatorcash.GuaranteeCounts
		topup  int64
		want   string
	}{
		{"first approval", creatorcash.GuaranteeCounts{}, 150_000, ""},
		{"the tenth line of the month", creatorcash.GuaranteeCounts{MonthLines: 9, MonthLAK: 1_350_000, Creators: 9}, 150_000, ""},
		{"an eleventh line of the month", creatorcash.GuaranteeCounts{MonthLines: 10, MonthLAK: 1_000_000, CreatorLines: 1, Creators: 10}, 1, "GUARANTEE_LIMIT"},
		{"one LAK over the month cap", creatorcash.GuaranteeCounts{MonthLines: 9, MonthLAK: 1_400_000, CreatorLines: 1, Creators: 9}, 100_001, "GUARANTEE_LIMIT"},
		{"the creator's sixth top-up", creatorcash.GuaranteeCounts{CreatorLines: 5, Creators: 10}, 150_000, ""},
		{"the creator's seventh top-up", creatorcash.GuaranteeCounts{CreatorLines: 6, Creators: 3}, 150_000, "GUARANTEE_LIMIT"},
		{"an eleventh creator", creatorcash.GuaranteeCounts{Creators: 10}, 150_000, "GUARANTEE_LIMIT"},
		{"a known creator when ten have top-ups", creatorcash.GuaranteeCounts{CreatorLines: 2, Creators: 10}, 150_000, ""},
	} {
		t.Run(c.name, func(t *testing.T) {
			if got := code(c.counts.Allows(c.topup)); got != c.want {
				t.Errorf("Allows = %q, want %q", got, c.want)
			}
		})
	}
}

// TestSummarize (req. 3): the latest window's months with their lines (none before the line), a
// line from an earlier window added, approved counts and the lifetime totals.
func TestSummarize(t *testing.T) {
	from, until := day("2026-12-17"), day("2027-12-16")
	windows := []creatorcash.GuaranteeWindow{{UserID: "a", From: &from, Until: &until}, {UserID: "b"}}
	lines := []creatorcash.GuaranteeLine{
		{UserID: "a", Month: day("2027-01-01"), Outcome: creatorcash.GuaranteeApproved, TopupLAK: 50_000},
		{UserID: "a", Month: day("2027-02-01"), Outcome: creatorcash.GuaranteeTooFewPosts},
		{UserID: "b", Month: day("2027-03-01"), Outcome: creatorcash.GuaranteeApproved, TopupLAK: 150_000},
		{UserID: "b", Month: day("2027-04-01"), Outcome: creatorcash.GuaranteeApproved, TopupLAK: 10_000},
	}
	s := creatorcash.Summarize(windows, lines)
	if s.ApprovedCreators != 2 || s.ApprovedLAK != 210_000 || len(s.Creators) != 2 {
		t.Fatalf("totals = %+v", s)
	}
	var got []string
	for _, m := range s.Creators[0].Months {
		o := "-"
		if m.Line != nil {
			o = m.Line.Outcome
		}
		got = append(got, m.Month.Format("2006-01")+" "+o)
	}
	want := []string{"2027-01 approved", "2027-02 too_few_posts", "2027-03 -", "2027-04 -", "2027-05 -", "2027-06 -"}
	if !slices.Equal(got, want) || s.Creators[0].ApprovedCount != 1 || len(s.Creators[0].GuaranteeMonths) != 6 {
		t.Errorf("a = %v (approved %d)", got, s.Creators[0].ApprovedCount)
	}
	if b := s.Creators[1]; len(b.GuaranteeMonths) != 0 || len(b.Months) != 2 || b.ApprovedCount != 2 {
		t.Errorf("b = %+v", b)
	}
}

// reviewFake is one review transaction over a single line, recording the lock order and writes.
type reviewFake struct {
	line    *creatorcash.GuaranteeLine
	noRow   bool
	counts  creatorcash.GuaranteeCounts
	off     bool
	calls   []string
	audits  []audit.Entry
	topups  int
	decided *creatorcash.GuaranteeLine
}

func (f *reviewFake) InReviewTx(_ context.Context, fn func(creatorcash.GuaranteeReviewTx) error) error {
	return fn(f)
}
func (f *reviewFake) MonthLines(context.Context, time.Time) ([]creatorcash.GuaranteeLine, error) {
	return nil, nil
}
func (f *reviewFake) Windows(context.Context) ([]creatorcash.GuaranteeWindow, error) { return nil, nil }
func (f *reviewFake) Lines(context.Context) ([]creatorcash.GuaranteeLine, error)     { return nil, nil }
func (f *reviewFake) Off(context.Context, ...string) ([]string, error) {
	if f.off {
		return []string{creatorcash.GuaranteeSwitchKey}, nil
	}
	return nil, nil
}
func (f *reviewFake) LockCreator(context.Context, string) (bool, error) {
	f.calls = append(f.calls, "creator")
	return !f.noRow, nil
}
func (f *reviewFake) LockGuarantee(context.Context) error {
	f.calls = append(f.calls, "guarantee")
	return nil
}
func (f *reviewFake) LockGuaranteeLine(context.Context, string, time.Time) (creatorcash.GuaranteeLine, bool, error) {
	f.calls = append(f.calls, "line")
	if f.line == nil {
		return creatorcash.GuaranteeLine{}, false, nil
	}
	return *f.line, true, nil
}
func (f *reviewFake) ApprovedCounts(context.Context, string, time.Time) (creatorcash.GuaranteeCounts, error) {
	return f.counts, nil
}
func (f *reviewFake) InsertGuaranteeTopup(context.Context, creatorcash.GuaranteeLine, string, time.Time) (int64, error) {
	f.topups++
	return 77, nil
}
func (f *reviewFake) DecideGuaranteeLine(_ context.Context, l creatorcash.GuaranteeLine) error {
	f.decided = &l
	return nil
}
func (f *reviewFake) Audit(_ context.Context, e audit.Entry) error {
	f.audits = append(f.audits, e)
	return nil
}

// TestApproveGuarantee (req. 9): lock order creators row, guarantee lock, line; refusals in order
// not found, decided, own line (sub or app_sub), switch off, limit; an approval writes the top-up,
// the decided line and one audit row.
func TestApproveGuarantee(t *testing.T) {
	ctx := context.Background()
	jan := day("2027-01-01")
	now := time.Date(2027, 2, 16, 3, 0, 0, 0, time.UTC)
	pending := func() *creatorcash.GuaranteeLine {
		return &creatorcash.GuaranteeLine{UserID: "noy", Month: jan, GuaranteeLAK: 150_000, EarnedLAK: 100_000, TopupLAK: 50_000, Outcome: creatorcash.GuaranteePending}
	}
	approver := creatorcash.Decider{Subject: "staff-b"}
	for _, c := range []struct {
		name string
		f    *reviewFake
		by   creatorcash.Decider
		want string
	}{
		{"no creators row", &reviewFake{noRow: true, off: true}, approver, "NOT_FOUND"},
		{"no line", &reviewFake{off: true}, approver, "NOT_FOUND"},
		{"decided", &reviewFake{line: &creatorcash.GuaranteeLine{Outcome: creatorcash.GuaranteeExcluded}, off: true}, approver, "GUARANTEE_LINE_DECIDED"},
		{"own line by sub", &reviewFake{line: pending(), off: true}, creatorcash.Decider{Subject: "noy"}, "SELF_ADJUSTMENT"},
		{"own line by app_sub", &reviewFake{line: pending(), off: true}, creatorcash.Decider{Subject: "staff-b", AppUser: "noy"}, "SELF_ADJUSTMENT"},
		{"switch off", &reviewFake{line: pending(), off: true, counts: creatorcash.GuaranteeCounts{Creators: 10}}, approver, "GUARANTEE_OFF"},
		{"limit", &reviewFake{line: pending(), counts: creatorcash.GuaranteeCounts{Creators: 10}}, approver, "GUARANTEE_LIMIT"},
	} {
		t.Run(c.name, func(t *testing.T) {
			_, err := creatorcash.NewGuaranteeReview(c.f, c.f, func() time.Time { return now }).Approve(ctx, jan, "noy", c.by)
			if code(err) != c.want || c.f.topups != 0 || c.f.decided != nil || len(c.f.audits) != 0 {
				t.Errorf("err %v, topups %d, decided %v, audits %d", err, c.f.topups, c.f.decided, len(c.f.audits))
			}
		})
	}
	f := &reviewFake{line: pending()}
	l, err := creatorcash.NewGuaranteeReview(f, f, func() time.Time { return now }).Approve(ctx, jan, "noy", approver)
	if err != nil || l.Outcome != creatorcash.GuaranteeApproved || *l.EntryID != 77 || l.DecidedBy != "staff-b" || !l.DecidedAt.Equal(now) || f.topups != 1 {
		t.Fatalf("approve = %+v %v", l, err)
	}
	if !slices.Equal(f.calls, []string{"creator", "guarantee", "line"}) {
		t.Errorf("lock order %v", f.calls)
	}
	if len(f.audits) != 1 || f.audits[0].Action != "guarantee.approved" || f.audits[0].SubjectID != "noy:2027-01" ||
		f.audits[0].Before.(creatorcash.GuaranteeLine).Outcome != creatorcash.GuaranteePending || f.audits[0].Validate() != nil {
		t.Errorf("audit %+v", f.audits)
	}
}

// TestExcludeGuarantee (req. 10): a reason of 5 characters or more, no guarantee lock, no money row.
func TestExcludeGuarantee(t *testing.T) {
	ctx := context.Background()
	jan := day("2027-01-01")
	f := &reviewFake{line: &creatorcash.GuaranteeLine{UserID: "noy", Month: jan, TopupLAK: 50_000, Outcome: creatorcash.GuaranteePending}, off: true}
	r := creatorcash.NewGuaranteeReview(f, f, nil)
	if _, err := r.Exclude(ctx, jan, "noy", creatorcash.Decider{Subject: "staff-b"}, " gam "); code(err) != audit.CodeReasonRequired || len(f.calls) != 0 {
		t.Fatalf("short reason: %v, calls %v", err, f.calls)
	}
	if _, err := r.Exclude(ctx, jan, "noy", creatorcash.Decider{Subject: "noy"}, "eight empty posts"); code(err) != "SELF_ADJUSTMENT" {
		t.Errorf("own line: %v", err)
	}
	f.calls = nil
	l, err := r.Exclude(ctx, jan, "noy", creatorcash.Decider{Subject: "staff-b"}, "  eight empty posts ")
	if err != nil || l.Outcome != creatorcash.GuaranteeExcluded || l.Reason != "eight empty posts" || l.EntryID != nil || f.topups != 0 {
		t.Fatalf("exclude = %+v %v", l, err)
	}
	if !slices.Equal(f.calls, []string{"creator", "line"}) || len(f.audits) != 1 || f.audits[0].Action != "guarantee.excluded" || f.audits[0].Reason != "eight empty posts" {
		t.Errorf("calls %v audits %+v", f.calls, f.audits)
	}
}
