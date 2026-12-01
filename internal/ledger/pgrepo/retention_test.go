package pgrepo_test

import (
	"context"
	"database/sql"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/paperplanehq/tripbuddy-points-service/db"
	"github.com/paperplanehq/tripbuddy-points-service/internal/ledger"
	"github.com/paperplanehq/tripbuddy-points-service/internal/ledger/pgrepo"
	"github.com/paperplanehq/tripbuddy-points-service/internal/platform/testpg"
)

// Old rows sit years before anything other tests write (received_at defaults to now()).
var (
	retentionCutoff = time.Date(2021, 1, 1, 0, 0, 0, 0, time.UTC)
	longAgo         = time.Date(2020, 1, 1, 0, 0, 0, 0, time.UTC)
)

func kept(t *testing.T, prefix string) (withPayload, without int) {
	t.Helper()
	withPayload = countRows(t, `SELECT count(*) FROM inbound_events WHERE event_id LIKE $1 || '%' AND payload IS NOT NULL`, prefix)
	without = countRows(t, `SELECT count(*) FROM inbound_events WHERE event_id LIKE $1 || '%' AND payload IS NULL
	                         AND type IS NOT NULL AND payload_sha256 IS NOT NULL AND result IS NOT NULL`, prefix)
	return withPayload, without
}

func TestPruneInboundPayloadsOnlyOldInBatches(t *testing.T) {
	requireDB(t)
	ctx := context.Background()
	u := user(t)
	for i := range 7 {
		at := longAgo
		if i >= 5 {
			at = retentionCutoff.Add(time.Hour) // newer than the cutoff: kept
		}
		if _, err := pool.Exec(ctx, `INSERT INTO inbound_events (event_id, type, payload, payload_sha256, result, received_at)
		     VALUES ($1, 'post.created', '{"a":1}', '\x01', '{"outcome":"awarded"}', $2)`, fmt.Sprintf("%s:e%d", u, i), at); err != nil {
			t.Fatal(err)
		}
	}
	repo := pgrepo.New(pool)
	// Batch of 2: the 5 old rows here (and any other old row in the shared database) take >= 3 batches.
	calls := &countingPruner{p: repo}
	n, err := ledger.PruneInboundPayloads(ctx, calls, retentionCutoff, 2)
	if err != nil || n < 5 || calls.n < 3 {
		t.Fatalf("pruned %d in %d batches, err %v; want >= 5 in >= 3", n, calls.n, err)
	}
	if with, without := kept(t, u); with != 2 || without != 5 {
		t.Errorf("payload kept %d, pruned %d; want 2 and 5", with, without)
	}
	// Idempotent: nothing left to prune, nothing changes.
	if n, err := ledger.PruneInboundPayloads(ctx, repo, retentionCutoff, 2); err != nil || n != 0 {
		t.Errorf("second run pruned %d, err %v; want 0", n, err)
	}
	if with, without := kept(t, u); with != 2 || without != 5 {
		t.Errorf("after rerun: payload kept %d, pruned %d; want 2 and 5", with, without)
	}
}

type countingPruner struct {
	p ledger.PayloadPruner
	n int
}

func (c *countingPruner) PruneInboundPayloads(ctx context.Context, before time.Time, limit int) (int64, error) {
	c.n++
	return c.p.PruneInboundPayloads(ctx, before, limit)
}

// A duplicate delivery after its payload was pruned is still answered from result and checked
// against payload_sha256 (draft 16 review #1).
func TestDuplicateAfterPruneReplaysStoredResult(t *testing.T) {
	requireDB(t)
	ctx := context.Background()
	u := user(t)
	svc := service(t0)
	first := send(t, svc, u, post{"e1", "p1", t0, 0})
	if _, err := pool.Exec(ctx, `UPDATE inbound_events SET received_at = $2 WHERE event_id = $1`, u+":e1", longAgo); err != nil {
		t.Fatal(err)
	}
	if _, err := ledger.PruneInboundPayloads(ctx, pgrepo.New(pool), retentionCutoff, ledger.PruneBatch); err != nil {
		t.Fatal(err)
	}
	if with, without := kept(t, u); with != 0 || without != 1 {
		t.Fatalf("payload kept %d, pruned %d; want 0 and 1", with, without)
	}
	again := send(t, svc, u, post{"e1", "p1", t0, 0})
	if !again.Duplicate || again.Outcome != first.Outcome || again.Amount != first.Amount {
		t.Errorf("duplicate after prune = %+v, first = %+v", again, first)
	}
	ev, raw := postEvent(u, post{"e1", "p1", t0, 50})
	if _, err := svc.HandleEvent(ctx, ev, raw); err == nil || !strings.Contains(err.Error(), "different payload") {
		t.Errorf("reused event_id with another body after prune: err = %v", err)
	}
	if n := entries(t, u); n != 1 {
		t.Errorf("entries = %d, want 1", n)
	}
}

// Down of 00011 must refuse to restore NOT NULL while pruned payloads exist, and keep them.
func TestRetentionMigrationDownRefusesPrunedPayloads(t *testing.T) {
	requireDB(t)
	ctx := context.Background()
	conn, err := sql.Open("pgx", testpg.ScratchDB(t, "retention_down"))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = conn.Close() }()
	m, err := db.NewMigrator(conn)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := m.UpTo(ctx, 11); err != nil {
		t.Fatal(err)
	}
	if _, err := conn.ExecContext(ctx, `INSERT INTO inbound_events (event_id, type, payload) VALUES ('e1', 'post.created', NULL)`); err != nil {
		t.Fatal(err)
	}
	if _, err := m.DownTo(ctx, 10); err == nil || !strings.Contains(err.Error(), "pruned payloads") {
		t.Fatalf("down with NULL payloads: err = %v, want refusal", err)
	}
	if v, err := m.GetDBVersion(ctx); err != nil || v != 11 {
		t.Errorf("version after refused down = %d, %v; want 11", v, err)
	}
	if _, err := conn.ExecContext(ctx, `UPDATE inbound_events SET payload = '{}' WHERE event_id = 'e1'`); err != nil {
		t.Fatal(err)
	}
	if _, err := m.DownTo(ctx, 10); err != nil {
		t.Fatalf("down without NULL payloads: %v", err)
	}
	if _, err := m.UpTo(ctx, 11); err != nil {
		t.Fatalf("up again: %v", err)
	}
}
