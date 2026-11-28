package audit_test

import (
	"testing"
	"time"

	"github.com/paperplanehq/tripbuddy-points-service/internal/audit"
)

func TestValidate(t *testing.T) {
	ok := audit.Entry{Actor: "staff-1", Action: "adjustment.approved", SubjectType: "adjustment", SubjectID: "a1",
		Reason: "event prize", At: time.Unix(1, 0)}
	if err := ok.Validate(); err != nil {
		t.Fatal(err)
	}
	bad := map[string]func(e *audit.Entry){
		"no actor":      func(e *audit.Entry) { e.Actor = "" },
		"bad action":    func(e *audit.Entry) { e.Action = "Approve" },
		"no subject":    func(e *audit.Entry) { e.SubjectID = "" },
		"short reason":  func(e *audit.Entry) { e.Reason = " ok  " },
		"no timestamp":  func(e *audit.Entry) { e.At = time.Time{} },
		"no subj. type": func(e *audit.Entry) { e.SubjectType = "" },
	}
	for name, mutate := range bad {
		e := ok
		mutate(&e)
		if e.Validate() == nil {
			t.Errorf("%s: accepted", name)
		}
	}
}
