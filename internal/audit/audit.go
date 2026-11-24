// Package audit describes the append-only record of staff actions (audit_log). Writers live next to
// the change they record, in the same transaction.
package audit

import (
	"errors"
	"regexp"
	"strings"
	"time"
)

// MinReasonLen matches the audit_log CHECK: a reason a later reader can act on.
const MinReasonLen = 5

var actionRe = regexp.MustCompile(`^[a-z_]+\.[a-z_]+$`)

// Entry is one staff action. Before and After are JSON-encodable snapshots (nil when absent).
type Entry struct {
	Actor       string
	Action      string // area.verb, e.g. adjustment.approved
	SubjectType string
	SubjectID   string
	Reason      string
	Before      any
	After       any
	At          time.Time
}

// Validate reports what the audit_log constraints would reject, before the write.
func (e Entry) Validate() error {
	var errs []error
	if e.Actor == "" {
		errs = append(errs, errors.New("audit: actor is required"))
	}
	if !actionRe.MatchString(e.Action) {
		errs = append(errs, errors.New("audit: action must look like area.verb"))
	}
	if e.SubjectType == "" || e.SubjectID == "" {
		errs = append(errs, errors.New("audit: subject is required"))
	}
	if len([]rune(strings.TrimSpace(e.Reason))) < MinReasonLen {
		errs = append(errs, errors.New("audit: reason must be at least 5 characters"))
	}
	if e.At.IsZero() {
		errs = append(errs, errors.New("audit: time is required"))
	}
	return errors.Join(errs...)
}
