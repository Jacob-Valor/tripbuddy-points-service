package pgrepo_test

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"testing"
	"time"

	"github.com/paperplanehq/tripbuddy-points-service/internal/creatorcash"
	"github.com/paperplanehq/tripbuddy-points-service/internal/earn"
	"github.com/paperplanehq/tripbuddy-points-service/internal/killswitch"
	"github.com/paperplanehq/tripbuddy-points-service/internal/ledger"
)

func viewsBody(eventID, postID, userID string, quantity, revision int, earnDay time.Time, posted, occurred time.Time) string {
	return fmt.Sprintf(`{"event_id":%q,"type":%q,"occurred_at":%q,"data":{"post_id":%q,"user_id":%q,"metric":"reel_views_40s",`+
		`"quantity":%d,"earn_day":%q,"posted_at":%q,"revision":%d}}`, eventID, ledger.EventCreatorViewsQualified,
		occurred.UTC().Format(time.RFC3339), postID, userID, quantity, earnDay.Format(time.DateOnly), posted.UTC().Format(time.RFC3339), revision)
}

// creatorEarnOffAfter puts creator.earn back to its seeded state (off) when the test ends.
func creatorEarnOffAfter(t *testing.T) {
	t.Cleanup(func() {
		_, err := killswitch.NewService(switches(pool), nil).Set(context.Background(),
			killswitch.Change{Key: ledger.CreatorEarnSwitch, Off: true, Reason: "test cleanup", ActorID: "test"})
		if err != nil {
			t.Errorf("cleanup: %v", err)
		}
	})
}

// TestHTTPCreatorViewsQualified: signed creator.views_qualified through the real router as
// points_app. creator.earn starts off (migration 00030): paused. On: counted with amount 0 points and
// amount_lak, a post_day row and no point entry or wallet; replay duplicate; a revision; a reused
// event_id with another body → 422; an invalid body → 422 with no inbound event and no row; the app
// month route shows the day and the estimate.
func TestHTTPCreatorViewsQualified(t *testing.T) {
	requireDB(t)
	h := router(appPool(t))
	u := user(t)
	now := time.Now()
	yesterday := earn.LaoDay(now).AddDate(0, 0, -1)
	posted := now.Add(-5 * 24 * time.Hour)
	occurred := now.Add(-time.Minute)
	// A met target in force from six days ago.
	eventResult(t, h, signedCreator(u+":v1", u, 1, false, now.Add(-6*24*time.Hour)))

	creatorEarnOffAfter(t)
	paused := eventResult(t, h, signedBody(u+":c0", viewsBody(u+":c0", u+"-p0", u, 400, 1, yesterday, posted, occurred)))
	if paused.Outcome != creatorcash.OutcomePaused || paused.AmountLAK == nil || *paused.AmountLAK != 0 || paused.Amount != 0 {
		t.Fatalf("switch off: %+v", paused)
	}
	putSwitch(t, h, ledger.CreatorEarnSwitch, false)

	first := viewsBody(u+":c1", u+"-p1", u, 412, 1, yesterday, posted, occurred)
	res := eventResult(t, h, signedBody(u+":c1", first))
	if res.Outcome != creatorcash.OutcomeCounted || res.Amount != 0 || res.AmountLAK == nil || *res.AmountLAK != 2060 ||
		res.RuleKey != "" || res.EntryID != nil || res.ActionDay != "" || res.Duplicate {
		t.Fatalf("counted: %+v", res)
	}
	if dup := eventResult(t, h, signedBody(u+":c1", first)); !dup.Duplicate || *dup.AmountLAK != 2060 {
		t.Errorf("replay: %+v", dup)
	}
	if rev := eventResult(t, h, signedBody(u+":c2", viewsBody(u+":c2", u+"-p1", u, 300, 2, yesterday, posted, occurred))); rev.Outcome != creatorcash.OutcomeRevised || *rev.AmountLAK != 0 {
		t.Errorf("revision 2: %+v", rev)
	}
	if n := entries(t, u); n != 0 {
		t.Errorf("point entries = %d", n)
	}
	var lak int64
	if err := pool.QueryRow(context.Background(), `SELECT COALESCE(sum(amount_lak), 0)::bigint FROM creator_earnings WHERE user_id = $1`, u).Scan(&lak); err != nil || lak != 2060 {
		t.Errorf("creator_earnings sum = %d %v", lak, err)
	}

	for name, b := range map[string]string{
		"reused event_id":   viewsBody(u+":c1", u+"-p1", u, 999, 1, yesterday, posted, occurred),
		"same revision":     viewsBody(u+":c3", u+"-p1", u, 413, 1, yesterday, posted, occurred),
		"earn_day not over": viewsBody(u+":c4", u+"-p4", u, 1, 1, earn.LaoDay(now), posted, occurred),
		"bad metric":        `{"event_id":"` + u + `:c5","type":"creator.views_qualified","occurred_at":"` + occurred.UTC().Format(time.RFC3339) + `","data":{"metric":"likes"}}`,
	} {
		var eventID string
		var probe struct {
			EventID string `json:"event_id"`
		}
		if err := json.Unmarshal([]byte(b), &probe); err != nil {
			t.Fatal(err)
		}
		eventID = probe.EventID
		w, env := do(t, h, signedBody(eventID, b))
		if w.Code != http.StatusUnprocessableEntity || env.Error.Code != "VALIDATION_ERROR" {
			t.Errorf("%s: %d %s", name, w.Code, w.Body)
		}
	}
	var stored int
	if err := pool.QueryRow(context.Background(), `SELECT count(*) FROM inbound_events WHERE event_id IN ($1, $2, $3)`, u+":c3", u+":c4", u+":c5").Scan(&stored); err != nil || stored != 0 {
		t.Errorf("refused events stored: %d %v", stored, err)
	}

	month := yesterday.Format("2006-01")
	w, env := do(t, h, userGet(t, u, "/api/v1/creator-cash/months/"+month))
	var mv struct {
		Closed            bool   `json:"closed"`
		EstimateLAK       int64  `json:"estimate_lak"`
		EstimateCappedLAK int64  `json:"estimate_capped_lak"`
		FinalLAK          *int64 `json:"final_lak"`
		Days              []struct {
			PostID   string `json:"post_id"`
			Quantity int64  `json:"quantity"`
			Outcome  string `json:"outcome"`
		} `json:"days"`
	}
	if err := json.Unmarshal(env.Data, &mv); err != nil || w.Code != http.StatusOK {
		t.Fatalf("month: %d %s", w.Code, w.Body)
	}
	if mv.Closed || mv.EstimateLAK != 2060 || mv.EstimateCappedLAK != 2060 || mv.FinalLAK != nil || len(mv.Days) != 2 {
		t.Errorf("month view %+v", mv)
	}
	for _, d := range mv.Days {
		if d.PostID == u+"-p1" && (d.Quantity != 300 || d.Outcome != creatorcash.OutcomeCounted) {
			t.Errorf("day %+v: want the latest count, decided counted", d)
		}
	}
	if w, _ := do(t, h, userGet(t, u, "/api/v1/creator-cash/months/2027-13")); w.Code != http.StatusUnprocessableEntity {
		t.Errorf("bad month: %d", w.Code)
	}
}
