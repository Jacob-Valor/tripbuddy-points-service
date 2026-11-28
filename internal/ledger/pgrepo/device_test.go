package pgrepo_test

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/paperplanehq/tripbuddy-points-service/internal/ledger"
)

func TestEntryStoresPhoneAndDeviceOnPostgres(t *testing.T) {
	requireDB(t)
	ctx := context.Background()
	u := user(t)
	data := fmt.Sprintf(`{"post_id":"p1","user_id":%q,"place_tagged":true,"new_media_count":1,"caption_length":20,"phone_verified":true,"phone_id":"ph_1","device_id":"inst_1"}`, u)
	raw := fmt.Sprintf(`{"event_id":"%s:e1","type":"post.created","occurred_at":%q,"data":%s}`, u, t0.Format(time.RFC3339), data)
	ev := ledger.Event{EventID: u + ":e1", Type: ledger.EventPostCreated, OccurredAt: t0, Data: []byte(data)}
	if _, err := service(t0).HandleEvent(ctx, ev, []byte(raw)); err != nil {
		t.Fatal(err)
	}
	if n := countRows(t, `SELECT count(*) FROM point_entries WHERE user_id = $1 AND phone_id = 'ph_1' AND device_id = 'inst_1'`, u); n != 1 {
		t.Errorf("entries with ids = %d", n)
	}
	send(t, service(t0), u, post{eventID: "e2", postID: "p2", at: t0}) // no ids: NULL, still pays
	if n := countRows(t, `SELECT count(*) FROM point_entries WHERE user_id = $1 AND phone_id IS NULL AND device_id IS NULL`, u); n != 1 {
		t.Errorf("entries without ids = %d", n)
	}
}
