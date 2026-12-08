package report_test

import (
	"context"
	"testing"
	"time"

	"github.com/paperplanehq/tripbuddy-points-service/internal/platform/apperr"
	"github.com/paperplanehq/tripbuddy-points-service/internal/report"
)

// movesStore answers one StatementMoves and records what it was asked.
type movesStore struct {
	m          report.StatementMoves
	funder     string
	start, end time.Time
}

func (s *movesStore) SponsorMoves(_ context.Context, funder string, start, end time.Time) (report.StatementMoves, error) {
	s.funder, s.start, s.end = funder, start, end
	return s.m, nil
}

// novEnd is 1 Dec 00:00 in Vientiane (UTC+7): the first instant November is finished.
var novEnd = time.Date(2026, 11, 30, 17, 0, 0, 0, time.UTC)

func TestSponsorStatementReadsTheLaoMonth(t *testing.T) {
	st := &movesStore{m: report.StatementMoves{HeldAtStart: 30, HeldAtEnd: 11, Given: 27, Returned: 4, Redeemed: 20, Expired: 25, TakenBack: 5}}
	got, err := report.NewStatements(st, func() time.Time { return novEnd }).Sponsor(context.Background(), "s_cola", nov.AddDate(0, 0, 14))
	if err != nil {
		t.Fatal(err)
	}
	if st.funder != "sponsor:s_cola" || !st.start.Equal(time.Date(2026, 10, 31, 17, 0, 0, 0, time.UTC)) || !st.end.Equal(novEnd) {
		t.Fatalf("asked %s [%s, %s), want sponsor:s_cola and the Lao month", st.funder, st.start, st.end)
	}
	want := report.Statement{SponsorID: "s_cola", Month: nov, From: st.start, To: novEnd,
		OpeningHeld: 30, Given: 27, Returned: 4, Redeemed: 20, Expired: 25, TakenBack: 5, ClosingHeld: 11}
	if got != want {
		t.Fatalf("statement %+v, want %+v", got, want)
	}
}

// Like cmd/report: a month is refused until it has ended in Lao time (one second before 1 Dec
// 00:00 Vientiane), and served from that instant on.
func TestSponsorStatementRefusesUnfinishedMonth(t *testing.T) {
	for _, c := range []struct {
		now  time.Time
		code string
	}{{novEnd.Add(-time.Second), "MONTH_NOT_FINISHED"}, {novEnd, ""}} {
		_, err := report.NewStatements(&movesStore{}, func() time.Time { return c.now }).Sponsor(context.Background(), "s_cola", nov)
		ae, _ := apperr.As(err)
		switch {
		case c.code == "" && err != nil:
			t.Errorf("at %s: %v", c.now, err)
		case c.code != "" && (ae == nil || ae.Kind != apperr.Invalid || ae.Code != c.code):
			t.Errorf("at %s: %v, want %s", c.now, err, c.code)
		}
	}
}

func TestSponsorStatementRefusesBadSponsorID(t *testing.T) {
	st := &movesStore{}
	for _, sid := range []string{"", "s:cola", "s cola", string(make([]byte, 65))} {
		_, err := report.NewStatements(st, func() time.Time { return novEnd }).Sponsor(context.Background(), sid, nov)
		if ae, ok := apperr.As(err); !ok || ae.Kind != apperr.Invalid {
			t.Errorf("sponsor id %q: %v, want a validation error", sid, err)
		}
	}
	if st.funder != "" {
		t.Errorf("a bad id reached the store: %q", st.funder)
	}
}

// Points moved with an account a statement has no line for would break the sum: refused, not shown.
func TestSponsorStatementRefusesUnlistedMoves(t *testing.T) {
	st := &movesStore{m: report.StatementMoves{HeldAtEnd: 3, Given: 5, Others: 2}}
	if _, err := report.NewStatements(st, func() time.Time { return novEnd }).Sponsor(context.Background(), "s_cola", nov); err == nil {
		t.Fatal("statement with unlisted moves was served")
	}
}
