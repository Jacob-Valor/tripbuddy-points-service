package monitor

import (
	"context"
	"fmt"
	"regexp"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/paperplanehq/tripbuddy-points-service/internal/platform/apperr"
)

// RuleDeadLetter: a tripbuddy-backend outbox item dead-lettered more than [1 h] ago (Spec §6 P1).
const RuleDeadLetter = "dead_letter"

// ExternalRule is a rule another service detects and reports through POST /internal/v1/alerts
// (Tech stack §9.3, T15). This service, not the caller, decides its severity; its playbook is in
// Rules like every other rule.
type ExternalRule struct {
	ID       string
	Severity Severity
	Source   string
}

// External is the allowlist of rules a caller may report; any other rule is UNKNOWN_ALERT_RULE.
var External = []ExternalRule{
	{RuleDeadLetter, P1, "tripbuddy-backend"},
}

func externalRule(id string) (ExternalRule, bool) {
	for _, r := range External {
		if r.ID == id {
			return r, true
		}
	}
	return ExternalRule{}, false
}

// IsExternal reports whether rule is reported by another service: Sync never resolves its alerts
// because Evaluate does not raise them.
func IsExternal(rule string) bool {
	_, ok := externalRule(rule)
	return ok
}

const (
	CodeUnknownAlertRule = "UNKNOWN_ALERT_RULE"

	ReportFiring   = "firing"
	ReportResolved = "resolved"

	MaxSubjectLen = 128
	MaxSummaryLen = 500
)

// Report is one call from another service: the rule fires (open, or keep open) or is resolved.
type Report struct {
	Rule    string
	State   string
	Subject string // optional id within the rule (one alert per subject); never a user id
	Summary string // the on-call text; required when firing
}

// Outcomes of a Report.
const (
	OutcomeOpened   = "opened"   // a new alert: cmd/monitor pages it on its next tick
	OutcomeUpdated  = "updated"  // already open: last_seen_at and summary moved, no new page
	OutcomeResolved = "resolved" // closed: cmd/monitor sends the "resolved" message if it was announced
	OutcomeNotOpen  = "not_open" // resolved, but nothing was open: nothing changed
)

type ReportResult struct {
	AlertID     int64 // 0 for OutcomeNotOpen
	Rule        string
	Fingerprint string
	Severity    Severity
	Playbook    string
	Outcome     string
}

// ReportStore is what Ingest needs from the database (internal/monitor/pgrepo).
type ReportStore interface {
	// FireExternal opens an alert for b, or touches the open one with its fingerprint.
	FireExternal(ctx context.Context, b Breach, now time.Time) (id int64, opened bool, err error)
	// ResolveExternal closes the open alert with rule and fingerprint; ok is false when none is open.
	ResolveExternal(ctx context.Context, rule, fingerprint string, now time.Time) (id int64, ok bool, err error)
}

// Ingest records reports from other services in monitor_alerts; cmd/monitor delivers them like its
// own alerts (opened message, SMS escalation, resolved message).
type Ingest struct {
	Store ReportStore
	Now   func() time.Time
}

func (i Ingest) Report(ctx context.Context, r Report) (ReportResult, error) {
	rule, err := r.validate()
	if err != nil {
		return ReportResult{}, err
	}
	fp := r.Rule
	if r.Subject != "" {
		fp += ":" + r.Subject
	}
	res := ReportResult{Rule: r.Rule, Fingerprint: fp, Severity: rule.Severity, Playbook: Playbook(r.Rule)}
	now := i.Now()
	if r.State == ReportFiring {
		id, opened, err := i.Store.FireExternal(ctx, Breach{Fingerprint: fp, Rule: r.Rule, Severity: rule.Severity,
			Summary: r.Summary, Subject: r.Subject, PublicSummary: r.Summary}, now)
		if err != nil {
			return ReportResult{}, err
		}
		res.AlertID, res.Outcome = id, OutcomeUpdated
		if opened {
			res.Outcome = OutcomeOpened
		}
		return res, nil
	}
	id, ok, err := i.Store.ResolveExternal(ctx, r.Rule, fp, now)
	if err != nil {
		return ReportResult{}, err
	}
	res.Outcome = OutcomeNotOpen
	if ok {
		res.AlertID, res.Outcome = id, OutcomeResolved
	}
	return res, nil
}

// subjectPattern keeps subjects to opaque ids (event ids, buckets) that are safe in a fingerprint.
var subjectPattern = regexp.MustCompile(`^[A-Za-z0-9._:-]+$`)

func (r Report) validate() (ExternalRule, error) {
	if r.Rule == "" {
		return ExternalRule{}, apperr.Validation("rule is required")
	}
	rule, ok := externalRule(r.Rule)
	if !ok {
		return ExternalRule{}, apperr.New(apperr.Invalid, CodeUnknownAlertRule, fmt.Sprintf("Unknown alert rule %q", r.Rule))
	}
	if r.State != ReportFiring && r.State != ReportResolved {
		return ExternalRule{}, apperr.Validation(`state must be "firing" or "resolved"`)
	}
	if r.Subject != "" && (len(r.Subject) > MaxSubjectLen || !subjectPattern.MatchString(r.Subject)) {
		return ExternalRule{}, apperr.Validation(fmt.Sprintf("subject must be 1-%d characters of A-Z a-z 0-9 . _ : -", MaxSubjectLen))
	}
	if r.State == ReportFiring && r.Summary == "" {
		return ExternalRule{}, apperr.Validation("summary is required when firing")
	}
	if utf8.RuneCountInString(r.Summary) > MaxSummaryLen || !printable(r.Summary) {
		return ExternalRule{}, apperr.Validation(fmt.Sprintf("summary must be at most %d characters of printable text", MaxSummaryLen))
	}
	return rule, nil
}

// printable refuses invalid UTF-8 and control characters, so a summary stays one clean line in
// Telegram and the log.
func printable(s string) bool {
	if !utf8.ValidString(s) {
		return false
	}
	for _, c := range s {
		if unicode.IsControl(c) {
			return false
		}
	}
	return true
}
