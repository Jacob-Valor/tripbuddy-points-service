package main

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/paperplanehq/tripbuddy-points-service/internal/config"
)

const (
	dispatchToken = "ghp_FAKE-dispatch-token" //nolint:gosec // G101: fake token for the fake GitHub API
	repository    = "paperplanehq/tripbuddy-points-service"
)

type dispatchRequest struct {
	path, auth, apiVersion string
	body                   []byte
}

// fakeGitHub is the repository_dispatch endpoint; it answers status to every request.
type fakeGitHub struct {
	mu     sync.Mutex
	status int
	reqs   []dispatchRequest
}

func (f *fakeGitHub) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	b, _ := io.ReadAll(r.Body)
	f.mu.Lock()
	f.reqs = append(f.reqs, dispatchRequest{path: r.URL.Path, auth: r.Header.Get("Authorization"), apiVersion: r.Header.Get("X-GitHub-Api-Version"), body: b})
	status := f.status
	f.mu.Unlock()
	w.WriteHeader(status)
	if status != http.StatusNoContent {
		_, _ = io.WriteString(w, `{"message":"Server Error"}`)
	}
}

func (f *fakeGitHub) requests() []dispatchRequest {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Clone(f.reqs)
}

// startWithDispatch runs the monitor (telegram sink, fake Telegram/Telbiz/GitHub) on a scratch
// database seeded by seed.
func startWithDispatch(t *testing.T, name string, status int, seed string) (*startedRun, *fakeGitHub, *fakeTelegram) {
	t.Helper()
	appURL, owner := scratch(t, name)
	if _, err := owner.Exec(context.Background(), seed); err != nil {
		t.Fatal(err)
	}
	gh, tg, tb := &fakeGitHub{status: status}, &fakeTelegram{}, &fakeTelbiz{}
	ghSrv, tgSrv, tbSrv := httptest.NewServer(gh), httptest.NewServer(tg), httptest.NewServer(tb)
	t.Cleanup(ghSrv.Close)
	t.Cleanup(tgSrv.Close)
	t.Cleanup(tbSrv.Close)
	t.Setenv("DATABASE_URL", appURL)
	setTelegramEnv(t, tgSrv.URL, tbSrv.URL)
	t.Setenv("GITHUB_DISPATCH_TOKEN", dispatchToken)
	t.Setenv("GITHUB_REPOSITORY", repository)
	t.Setenv("GITHUB_API_URL", ghSrv.URL)
	cfg, err := config.LoadMonitor()
	if err != nil {
		t.Fatal(err)
	}
	clk := &fakeClock{}
	clk.set(monday10) // Monday 10:00 Lao: P2 messages go out too
	return start(t, cfg, clk), gh, tg
}

func TestBreachDispatchOnOpenOnly(t *testing.T) {
	// A wallet that disagrees with the ledger (P1) and a user at the daily cap three Lao days in a
	// row (P2, per-user: its id must not leave the service).
	var seed strings.Builder
	seed.WriteString(`INSERT INTO wallets (user_id, balance) VALUES ('w', 5);`)
	for _, day := range []string{"2026-11-20", "2026-11-21", "2026-11-22"} {
		seed.WriteString(`INSERT INTO point_entries (user_id, type, category, amount, rule_key, action_day, reason, source_type, source_id, created_at)
			VALUES ('secret-user-77', 'earn', 'create', 150, 'k-` + day + `', '` + day + `', 'test', 'post', 'p', '` + day + `T05:00:00Z');`)
	}
	r, gh, tg := startWithDispatch(t, "monitor_dispatch", http.StatusNoContent, seed.String())

	eventually(t, "two dispatches", func() bool { return len(gh.requests()) == 2 })
	// Repeat: the alerts stay open; nothing more is dispatched.
	waitTicks(t, r.log, 3)
	reqs := gh.requests()
	if len(reqs) != 2 {
		t.Fatalf("%d dispatches after repeats, want 2", len(reqs))
	}
	rules := map[string]map[string]any{}
	for _, q := range reqs {
		if q.path != "/repos/"+repository+"/dispatches" || q.auth != "Bearer "+dispatchToken || q.apiVersion != "2022-11-28" {
			t.Errorf("request %s auth %q version %q", q.path, q.auth, q.apiVersion)
		}
		if strings.Contains(string(q.body), "secret-user-77") {
			t.Errorf("a user id left the service: %s", q.body)
		}
		var body struct {
			EventType     string         `json:"event_type"`
			ClientPayload map[string]any `json:"client_payload"`
		}
		if err := json.Unmarshal(q.body, &body); err != nil || body.EventType != "band-breach" {
			t.Fatalf("body %s: %v", q.body, err)
		}
		keys := make([]string, 0, len(body.ClientPayload))
		for k := range body.ClientPayload {
			keys = append(keys, k)
		}
		slices.Sort(keys)
		if strings.Join(keys, ",") != "fingerprint,opened_at,rule,severity,summary" {
			t.Errorf("payload keys %v", keys)
		}
		rules[body.ClientPayload["rule"].(string)] = body.ClientPayload
	}
	mm, cs := rules["wallet_ledger_mismatch"], rules["cap_streak"]
	if mm == nil || cs == nil {
		t.Fatalf("dispatched rules %v", rules)
	}
	if mm["severity"] != "P1" || mm["fingerprint"] != "wallet_ledger_mismatch" || mm["opened_at"] != "2026-11-23T03:00:00Z" ||
		!strings.Contains(mm["summary"].(string), "2 wallets") {
		t.Errorf("mismatch payload %v", mm)
	}
	if fp, _ := cs["fingerprint"].(string); cs["severity"] != "P2" || !strings.HasPrefix(fp, "cap_streak:") || len(fp) != len("cap_streak:")+12 {
		t.Errorf("cap_streak payload %v", cs)
	}
	if s, _, _ := tg.snapshot(); len(s) != 2 {
		t.Errorf("%d pages, want 2 (dispatch must not replace paging)", len(s))
	}
	if strings.Contains(r.log.String(), dispatchToken) || strings.Contains(r.log.String(), "breach dispatch failed") {
		t.Errorf("log: %s", r.log.String())
	}
}

func TestBreachDispatchFailureStillPages(t *testing.T) {
	r, gh, tg := startWithDispatch(t, "monitor_dispatch_500", http.StatusInternalServerError,
		`INSERT INTO wallets (user_id, balance) VALUES ('w', 5)`)
	eventually(t, "the dispatch attempt", func() bool { return len(gh.requests()) == 1 })
	eventually(t, "the failure warning", func() bool { return strings.Contains(r.log.String(), `"msg":"breach dispatch failed"`) })
	waitTicks(t, r.log, 3)
	if s, _, _ := tg.snapshot(); len(s) != 1 || s[0].ChatID != -1001 {
		t.Fatalf("P1 page after a failed dispatch: %+v", s)
	}
	if n := len(gh.requests()); n != 1 {
		t.Errorf("failed dispatch retried: %d requests", n)
	}
	log := r.log.String()
	if !strings.Contains(log, `"level":"WARN","msg":"breach dispatch failed"`) || !strings.Contains(log, "HTTP 500") || strings.Contains(log, dispatchToken) {
		t.Errorf("warning: %s", log)
	}
	if strings.Contains(log, "monitor tick failed") {
		t.Error("a failed dispatch failed the tick")
	}
}

// Without GITHUB_* nothing is dispatched (TestLogSinkRunsWithoutCredentials runs that way); this
// guards that the run still starts and ticks with dispatch configured but GitHub unreachable.
func TestBreachDispatchUnreachable(t *testing.T) {
	appURL, owner := scratch(t, "monitor_dispatch_down")
	if _, err := owner.Exec(context.Background(), `INSERT INTO wallets (user_id, balance) VALUES ('w', 5)`); err != nil {
		t.Fatal(err)
	}
	dead := httptest.NewServer(http.NotFoundHandler())
	dead.Close()
	cfg := config.Monitor{DatabaseURL: appURL, Sink: config.SinkLog, Interval: 20 * time.Millisecond, AckTimeout: time.Minute,
		GitHubDispatchToken: dispatchToken, GitHubRepository: repository, GitHubAPIURL: dead.URL}
	clk := &fakeClock{}
	clk.set(monday10)
	r := start(t, cfg, clk)
	eventually(t, "the page and the warning", func() bool {
		l := r.log.String()
		return strings.Contains(l, `"msg":"ALERT"`) && strings.Contains(l, "breach dispatch failed")
	})
}
