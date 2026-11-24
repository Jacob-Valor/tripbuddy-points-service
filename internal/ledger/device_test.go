package ledger_test

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/paperplanehq/tripbuddy-points-service/internal/earn"
	"github.com/paperplanehq/tripbuddy-points-service/internal/ledger"
)

func deviceEvent(eventID, postID, extra string) (ledger.Event, []byte) {
	data := fmt.Sprintf(`{"post_id":%q,"user_id":"u1","place_tagged":true,"new_media_count":1,"caption_length":20,"phone_verified":true%s}`, postID, extra)
	raw := fmt.Sprintf(`{"event_id":%q,"type":"post.created","occurred_at":%q,"data":%s}`, eventID, occurred.Format(time.RFC3339Nano), data)
	return ledger.Event{EventID: eventID, Type: ledger.EventPostCreated, OccurredAt: occurred, Data: []byte(data)}, []byte(raw)
}

func TestEntryStoresPhoneAndDevice(t *testing.T) {
	repo := newMemRepo()
	svc := ledger.NewService(repo, offSwitches{}, earn.Default, func() time.Time { return written })
	ev, raw := deviceEvent("e1", "p1", `,"phone_id":"ph_7f3a","device_id":"inst_91c2"`)
	if _, err := svc.HandleEvent(context.Background(), ev, raw); err != nil {
		t.Fatal(err)
	}
	if e := repo.entries[0]; e.PhoneID != "ph_7f3a" || e.DeviceID != "inst_91c2" {
		t.Errorf("entry = %+v", e)
	}
}

func TestEventWithoutDeviceStillPays(t *testing.T) {
	repo := newMemRepo()
	svc := ledger.NewService(repo, offSwitches{}, earn.Default, func() time.Time { return written })
	ev, raw := deviceEvent("e1", "p1", "")
	res, err := svc.HandleEvent(context.Background(), ev, raw)
	if err != nil || res.Amount != 10 {
		t.Fatalf("res = %+v %v", res, err)
	}
	if e := repo.entries[0]; e.PhoneID != "" || e.DeviceID != "" {
		t.Errorf("entry = %+v", e)
	}
}

func TestDeviceIDTooLongRejected(t *testing.T) {
	svc := ledger.NewService(newMemRepo(), offSwitches{}, earn.Default, func() time.Time { return written })
	ev, raw := deviceEvent("e1", "p1", fmt.Sprintf(`,"device_id":%q`, strings.Repeat("d", 129)))
	if _, err := svc.HandleEvent(context.Background(), ev, raw); err == nil {
		t.Fatal("129-character device_id accepted")
	}
}
