package main

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	_ "github.com/jackc/pgx/v5/stdlib" // "pgx" database/sql driver for goose

	"github.com/paperplanehq/tripbuddy-points-service/db"
	"github.com/paperplanehq/tripbuddy-points-service/internal/config"
	"github.com/paperplanehq/tripbuddy-points-service/internal/platform/telegram"
	"github.com/paperplanehq/tripbuddy-points-service/internal/testpg"
)

func TestMain(m *testing.M) { os.Exit(testpg.Main(m, nil)) }

const botToken = "999:BOT-SECRET-TOKEN" //nolint:gosec // G101: fake token for the fake Bot API

func setTelegramEnv(t *testing.T, tgURL, telbizURL string) {
	t.Helper()
	for k, v := range map[string]string{ //nolint:gosec // G101: fake credentials for the fake servers
		"MONITOR_SINK": "telegram", "TELEGRAM_BOT_TOKEN": botToken, "TELEGRAM_ONCALL_CHAT_ID": "-1001",
		"TELEGRAM_P2_CHAT_ID": "-1002", "ONCALL_PHONES": "2055550001,+8562055550002", "TELBIZ_CLIENT_ID": "client",
		"TELBIZ_SECRET": "telbiz-secret-value", "RUNBOOK_URL": "https://runbook.example/monitor",
		"TELEGRAM_API_URL": tgURL, "TELBIZ_API_URL": telbizURL, "MONITOR_INTERVAL": "20ms",
	} {
		t.Setenv(k, v)
	}
}

// scratch creates a migrated database with db/roles.sql applied and returns its points_app URL
// and an owner pool for seeding.
func scratch(t *testing.T, name string) (string, *pgxpool.Pool) {
	t.Helper()
	ownerURL := testpg.ScratchDB(t, name)
	ctx := context.Background()
	conn, err := sql.Open("pgx", ownerURL)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = conn.Close() }()
	mig, err := db.NewMigrator(conn)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := mig.Up(ctx); err != nil {
		t.Fatal(err)
	}
	if err := db.ApplyRoles(ctx, conn); err != nil {
		t.Fatal(err)
	}
	if _, err := conn.ExecContext(ctx, `ALTER ROLE points_app PASSWORD 'points_app'`); err != nil {
		t.Fatal(err)
	}
	owner, err := pgxpool.New(ctx, ownerURL)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(owner.Close)
	return testpg.WithUser(ownerURL, "points_app", "points_app"), owner
}

// syncBuffer is a goroutine-safe log sink.
type syncBuffer struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (s *syncBuffer) Write(p []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.Write(p)
}

func (s *syncBuffer) String() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.String()
}

func eventually(t *testing.T, what string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(15 * time.Second)
	for !cond() {
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for %s", what)
		}
		time.Sleep(5 * time.Millisecond)
	}
}

type fakeClock struct{ ns atomic.Int64 }

func (c *fakeClock) now() time.Time          { return time.Unix(0, c.ns.Load()).UTC() }
func (c *fakeClock) set(t time.Time)         { c.ns.Store(t.UnixNano()) }
func (c *fakeClock) advance(d time.Duration) { c.ns.Add(int64(d)) }

// Monday 23 Nov 2026, 10:00 Lao.
var monday10 = time.Date(2026, 11, 23, 3, 0, 0, 0, time.UTC)

type startedRun struct {
	cancel context.CancelFunc
	done   chan error
	log    *syncBuffer
	once   sync.Once
}

func start(t *testing.T, cfg config.Monitor, clk *fakeClock) *startedRun {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	r := &startedRun{cancel: cancel, done: make(chan error, 1), log: &syncBuffer{}}
	log := slog.New(slog.NewJSONHandler(r.log, nil))
	go func() {
		r.done <- run(ctx, cfg, log, deps{now: clk.now, lockRetry: 10 * time.Millisecond, pollRetry: 10 * time.Millisecond})
	}()
	t.Cleanup(func() { r.stop(t) })
	return r
}

// stop cancels the run (what SIGTERM does) and waits for it to return; safe to call twice.
func (r *startedRun) stop(t *testing.T) {
	t.Helper()
	r.once.Do(func() {
		r.cancel()
		select {
		case err := <-r.done:
			if err != nil {
				t.Errorf("run: %v", err)
			}
		case <-time.After(10 * time.Second):
			t.Error("run did not stop")
		}
	})
}

func TestLogSinkRunsWithoutCredentials(t *testing.T) {
	appURL, owner := scratch(t, "monitor_log")
	if _, err := owner.Exec(context.Background(), `INSERT INTO wallets (user_id, balance) VALUES ('w', 5)`); err != nil {
		t.Fatal(err)
	}
	t.Setenv("DATABASE_URL", appURL)
	t.Setenv("MONITOR_SINK", "log")
	t.Setenv("MONITOR_INTERVAL", "20ms")
	cfg, err := config.LoadMonitor()
	if err != nil {
		t.Fatal(err)
	}
	clk := &fakeClock{}
	clk.set(monday10)
	r := start(t, cfg, clk)
	eventually(t, "the alert in the log", func() bool { return strings.Contains(r.log.String(), `"msg":"ALERT"`) })
	if !strings.Contains(r.log.String(), `"rule":"wallet_ledger_mismatch"`) {
		t.Errorf("log: %s", r.log.String())
	}
}

// fakeTelegram is the Bot API: it records messages and serves queued callback updates.
type fakeTelegram struct {
	mu      sync.Mutex
	sent    []telegram.SendMessage
	edits   []string
	answers []string
	queue   []telegram.Update
	bad     []string
}

func (f *fakeTelegram) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	method, ok := strings.CutPrefix(r.URL.Path, "/bot"+botToken+"/")
	b, _ := io.ReadAll(r.Body)
	f.mu.Lock()
	if !ok {
		f.bad = append(f.bad, r.URL.Path)
	}
	var result any = true
	switch method {
	case "sendMessage":
		var m telegram.SendMessage
		_ = json.Unmarshal(b, &m)
		f.sent = append(f.sent, m)
		result = telegram.Message{MessageID: int64(100 + len(f.sent)), Chat: telegram.Chat{ID: m.ChatID}}
	case "editMessageText":
		var m struct{ Text string }
		_ = json.Unmarshal(b, &m)
		f.edits = append(f.edits, m.Text)
	case "answerCallbackQuery":
		var m struct {
			Text string `json:"text"`
		}
		_ = json.Unmarshal(b, &m)
		f.answers = append(f.answers, m.Text)
	case "getUpdates":
		var req struct{ Offset int64 }
		_ = json.Unmarshal(b, &req)
		var ups []telegram.Update
		for _, u := range f.queue {
			if u.UpdateID >= req.Offset {
				ups = append(ups, u)
			}
		}
		if len(ups) == 0 {
			// Long poll: hold the request a little, like Telegram does.
			f.mu.Unlock()
			select {
			case <-r.Context().Done():
			case <-time.After(20 * time.Millisecond):
			}
			f.mu.Lock()
		}
		result = ups
	}
	f.mu.Unlock()
	_ = json.NewEncoder(w).Encode(map[string]any{"ok": true, "result": result})
}

func (f *fakeTelegram) snapshot() (sent []telegram.SendMessage, edits, answers []string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]telegram.SendMessage(nil), f.sent...), append([]string(nil), f.edits...), append([]string(nil), f.answers...)
}

// fakeTelbiz records SMS phones.
type fakeTelbiz struct {
	mu     sync.Mutex
	phones []string
}

func (f *fakeTelbiz) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	var body map[string]string
	_ = json.NewDecoder(r.Body).Decode(&body)
	if r.URL.Path == "/api/v1/connect/token" {
		_ = json.NewEncoder(w).Encode(map[string]string{"accessToken": "tok"})
		return
	}
	f.mu.Lock()
	f.phones = append(f.phones, body["Phone"])
	f.mu.Unlock()
	_, _ = io.WriteString(w, `{}`)
}

func (f *fakeTelbiz) sent() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]string(nil), f.phones...)
}

func TestTelegramLifecycleAndSingleInstance(t *testing.T) {
	appURL, owner := scratch(t, "monitor_tg")
	ctx := context.Background()
	if _, err := owner.Exec(ctx, `INSERT INTO wallets (user_id, balance) VALUES ('w', 5)`); err != nil {
		t.Fatal(err)
	}
	tg, tb := &fakeTelegram{}, &fakeTelbiz{}
	tgSrv, tbSrv := httptest.NewServer(tg), httptest.NewServer(tb)
	defer tgSrv.Close()
	defer tbSrv.Close()
	t.Setenv("DATABASE_URL", appURL)
	setTelegramEnv(t, tgSrv.URL, tbSrv.URL)
	cfg, err := config.LoadMonitor()
	if err != nil {
		t.Fatal(err)
	}
	clk := &fakeClock{}
	clk.set(monday10)
	first := start(t, cfg, clk)

	// Open: one P1 message to the on-call chat with an Acknowledge button and the runbook.
	eventually(t, "the P1 message", func() bool { s, _, _ := tg.snapshot(); return len(s) == 1 })
	s, _, _ := tg.snapshot()
	m := s[0]
	if m.ChatID != -1001 || m.ReplyMarkup == nil || m.ReplyMarkup.InlineKeyboard[0][0].Text != "Acknowledge" ||
		!strings.Contains(m.Text, "wallet_ledger_mismatch") || !strings.Contains(m.Text, "https://runbook.example/monitor") {
		t.Fatalf("P1 message %+v", m)
	}
	ackData := m.ReplyMarkup.InlineKeyboard[0][0].CallbackData

	// A second instance waits for the lock and runs nothing.
	second := start(t, config.Monitor{DatabaseURL: appURL, Sink: config.SinkLog, Interval: 20 * time.Millisecond, AckTimeout: time.Minute}, clk)
	eventually(t, "the second instance to wait", func() bool { return strings.Contains(second.log.String(), "another monitor holds the lock") })

	// Repeat: still breached, no second message.
	waitTicks(t, first.log, 3)
	if s, _, _ := tg.snapshot(); len(s) != 1 {
		t.Fatalf("repeat sent %d messages", len(s))
	}

	// No ack within ACK_TIMEOUT: exactly one SMS per phone.
	clk.advance(15 * time.Minute)
	eventually(t, "two SMS", func() bool { return len(tb.sent()) == 2 })
	waitTicks(t, first.log, 3)
	if got := strings.Join(tb.sent(), ","); got != "2055550001,2055550002" {
		t.Fatalf("SMS to %s, want each phone once", got)
	}

	// Acknowledge press in the on-call chat.
	tg.mu.Lock()
	tg.queue = append(tg.queue, telegram.Update{UpdateID: 500, CallbackQuery: &telegram.CallbackQuery{
		ID: "cb1", From: telegram.User{ID: 7, Username: "noy"}, Data: ackData,
		Message: &telegram.Message{MessageID: 101, Chat: telegram.Chat{ID: -1001}},
	}})
	tg.mu.Unlock()
	eventually(t, "the acknowledged edit", func() bool { _, e, a := tg.snapshot(); return len(e) == 1 && len(a) == 1 })
	_, edits, answers := tg.snapshot()
	if !strings.Contains(edits[0], "Acknowledged by @noy") || answers[0] != "Acknowledged." {
		t.Fatalf("edit %q answer %q", edits[0], answers[0])
	}
	var ackedBy, offset string
	if err := owner.QueryRow(ctx, `SELECT acked_by FROM monitor_alerts`).Scan(&ackedBy); err != nil || ackedBy != "@noy" {
		t.Fatalf("acked_by %q %v", ackedBy, err)
	}
	if err := owner.QueryRow(ctx, `SELECT value FROM monitor_state WHERE key = 'telegram.update_offset'`).Scan(&offset); err != nil || offset != "501" {
		t.Fatalf("stored offset %q %v", offset, err)
	}

	// Cleared: resolved message, as a reply to the opening one.
	if _, err := owner.Exec(ctx, `DELETE FROM wallets`); err != nil {
		t.Fatal(err)
	}
	eventually(t, "the resolved message", func() bool { s, _, _ := tg.snapshot(); return len(s) == 2 })
	s, _, _ = tg.snapshot()
	if !strings.HasPrefix(s[1].Text, "Resolved") || s[1].ReplyParameters == nil || s[1].ReplyParameters.MessageID != 101 {
		t.Fatalf("resolved message %+v", s[1])
	}

	if strings.Contains(second.log.String(), "monitor tick") {
		t.Fatal("the second instance ran the rules while the first held the lock")
	}
	// First stops (SIGTERM path: context cancelled) → the second takes over.
	first.stop(t)
	if !strings.Contains(first.log.String(), "monitor stopped") {
		t.Errorf("first did not stop cleanly: %s", first.log.String())
	}
	eventually(t, "the second instance to take over", func() bool { return strings.Contains(second.log.String(), "monitor tick") })

	for _, l := range []string{first.log.String(), second.log.String()} {
		for _, secret := range []string{"BOT-SECRET", "telbiz-secret", "2055550001", "2055550002"} {
			if strings.Contains(l, secret) {
				t.Errorf("log contains %q", secret)
			}
		}
	}
	if len(tg.bad) != 0 {
		t.Errorf("requests without the bot path: %v", tg.bad)
	}
}

// waitTicks waits until n more ticks are logged.
func waitTicks(t *testing.T, log *syncBuffer, n int) {
	t.Helper()
	before := strings.Count(log.String(), `"msg":"monitor tick"`)
	eventually(t, "ticks", func() bool { return strings.Count(log.String(), `"msg":"monitor tick"`) >= before+n })
}

func TestRunFailsFast(t *testing.T) {
	ctx := context.Background()
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	if err := run(ctx, config.Monitor{DatabaseURL: "postgres://%%"}, log, deps{now: time.Now}); err == nil {
		t.Error("bad DATABASE_URL accepted")
	}
	// Unreachable database: WaitLock fails instead of waiting forever.
	err := run(ctx, config.Monitor{DatabaseURL: "postgres://u:p@127.0.0.1:1/x?connect_timeout=1", Sink: config.SinkLog, Interval: time.Second}, log, deps{now: time.Now}) //nolint:gosec // G101: nothing listens there
	if err == nil || !strings.Contains(err.Error(), "monitor lock") {
		t.Errorf("unreachable database: %v", err)
	}
	// Shutdown while waiting for the lock is a clean stop.
	cctx, cancel := context.WithCancel(ctx)
	cancel()
	if err := run(cctx, config.Monitor{DatabaseURL: "postgres://u:p@127.0.0.1:1/x", Sink: config.SinkLog, Interval: time.Second}, log, deps{now: time.Now}); err != nil { //nolint:gosec // G101: nothing listens there
		t.Errorf("cancelled before the lock: %v", err)
	}
}

func TestWho(t *testing.T) {
	for u, want := range map[telegram.User]string{
		{ID: 1, Username: "noy"}:    "@noy",
		{ID: 1, FirstName: " Noy "}: "Noy",
		{ID: 42}:                    "user 42",
	} {
		if got := who(u); got != want {
			t.Errorf("who(%+v) = %q, want %q", u, got, want)
		}
	}
}
