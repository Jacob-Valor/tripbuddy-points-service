// Package audit describes the append-only record of staff actions (audit_log). Writers live next to
// the change they record, in the same transaction.
package audit

import (
	"errors"
	"fmt"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/paperplanehq/tripbuddy-points-service/internal/platform/apperr"
)

// MinReasonLen is the shortest reason a staff action may carry (once trimmed): one for audit_log,
// kill switches and adjustments, so a later reader can act on it. The SQL CHECKs say the same
// (db vocabulary test).
const MinReasonLen = 5

// CodeReasonRequired is the code of a reason that is missing or too short.
const CodeReasonRequired = "REASON_REQUIRED"

// ValidReason reports a reason shorter than MinReasonLen as a 422 *apperr.Error, nil when it is fine.
func ValidReason(s string) *apperr.Error {
	if utf8.RuneCountInString(strings.TrimSpace(s)) >= MinReasonLen {
		return nil
	}
	return apperr.New(apperr.Invalid, CodeReasonRequired, fmt.Sprintf("A reason of at least %d characters is required", MinReasonLen))
}

// ActionPattern is the shape of an action, as the audit_log CHECK says.
const ActionPattern = `^[a-z_]+\.[a-z_]+$`

var actionRe = regexp.MustCompile(ActionPattern)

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
	if err := ValidReason(e.Reason); err != nil {
		errs = append(errs, err)
	}
	if e.At.IsZero() {
		errs = append(errs, errors.New("audit: time is required"))
	}
	return errors.Join(errs...)
}
