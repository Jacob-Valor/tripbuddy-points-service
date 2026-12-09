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

// novEnd is 1 Dec 00:00 in Vientiane (UTC+7), the end of November; servedAt is the first instant
// November's statement is served (the grace after it).
var (
	novEnd   = time.Date(2026, 11, 30, 17, 0, 0, 0, time.UTC)
	servedAt = novEnd.Add(15 * time.Minute)
)

func TestSponsorStatementReadsTheLaoMonth(t *testing.T) {
	st := &movesStore{m: report.StatementMoves{HeldAtStart: 30, HeldAtEnd: 11, Given: 27, Returned: 4, Redeemed: 20, Expired: 25, TakenBack: 5}}
	got, err := report.NewStatements(st, func() time.Time { return servedAt }).Sponsor(context.Background(), "s_cola", nov.AddDate(0, 0, 14))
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

// Like cmd/report, and with the month close's 15-minute grace (a move carries its entry's
// created_at, taken before the commit): refused at the month end and one second before the grace
// is over, served from 1 Dec 00:15 Vientiane on.
func TestSponsorStatementRefusesUnfinishedMonth(t *testing.T) {
	for _, c := range []struct {
		now  time.Time
		code string
	}{{novEnd.Add(-time.Second), "MONTH_NOT_FINISHED"}, {novEnd, "MONTH_NOT_FINISHED"}, {servedAt.Add(-time.Second), "MONTH_NOT_FINISHED"}, {servedAt, ""}} {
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
		_, err := report.NewStatements(st, func() time.Time { return servedAt }).Sponsor(context.Background(), sid, nov)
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
	if _, err := report.NewStatements(st, func() time.Time { return servedAt }).Sponsor(context.Background(), "s_cola", nov); err == nil {
		t.Fatal("statement with unlisted moves was served")
	}
}
