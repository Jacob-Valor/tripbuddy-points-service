package internal_test

import (
	"fmt"
	"os"
	"regexp"
	"testing"
	"time"

	"github.com/paperplanehq/tripbuddy-points-service/internal/earn"
	"github.com/paperplanehq/tripbuddy-points-service/internal/ledger"
)

// scripts/smoke.sh hard-codes two numbers that come from Go: how long to wait before the pull feed
// shows a new entry (ledger.FeedHorizon plus a second) and the Lao UTC offset (earn.Lao). This test
// fails when either changes without the script, so the smoke run cannot go stale silently.
func TestSmokeScriptMatchesGoConstants(t *testing.T) {
	raw, err := os.ReadFile("../scripts/smoke.sh")
	if err != nil {
		t.Fatal(err)
	}
	script := string(raw)

	wantSleep := int((ledger.FeedHorizon + time.Second) / time.Second)
	if m := regexp.MustCompile(`(?m)^sleep (\d+)\nafter=0$`).FindStringSubmatch(script); m == nil {
		t.Errorf("smoke.sh: no `sleep N` before the feed loop; update this test")
	} else if m[1] != fmt.Sprint(wantSleep) {
		t.Errorf("smoke.sh sleeps %ss before reading the feed; ledger.FeedHorizon %s needs %ds", m[1], ledger.FeedHorizon, wantSleep)
	}

	_, offset := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC).In(earn.Lao).Zone()
	wantHours := fmt.Sprintf("timedelta(hours=%d)", offset/3600)
	if !regexp.MustCompile(regexp.QuoteMeta(wantHours)).MatchString(script) {
		t.Errorf("smoke.sh does not use %s for the Lao month (earn.Lao is UTC%+d)", wantHours, offset/3600)
	}
}
