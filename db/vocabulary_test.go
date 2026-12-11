package db_test

import (
	"fmt"
	"io/fs"
	"os"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/paperplanehq/tripbuddy-points-service/db"
	"github.com/paperplanehq/tripbuddy-points-service/internal/adjust"
	"github.com/paperplanehq/tripbuddy-points-service/internal/audit"
	"github.com/paperplanehq/tripbuddy-points-service/internal/creatorcash"
	"github.com/paperplanehq/tripbuddy-points-service/internal/earn"
	issuelog "github.com/paperplanehq/tripbuddy-points-service/internal/issue"
	"github.com/paperplanehq/tripbuddy-points-service/internal/killswitch"
	"github.com/paperplanehq/tripbuddy-points-service/internal/ledger"
	"github.com/paperplanehq/tripbuddy-points-service/internal/payable"
	"github.com/paperplanehq/tripbuddy-points-service/internal/payout"
	"github.com/paperplanehq/tripbuddy-points-service/internal/report"
)

// The Go constants that mirror a migration CHECK stay (the database is the backstop), and this file
// is what makes the copy visible: each test reads the migration text and fails when Go and SQL drift.

func migration(t *testing.T, name string) string {
	t.Helper()
	b, err := fs.ReadFile(db.Migrations, "migrations/"+name)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// sqlList is the quoted values of the first `<column> IN ('a', 'b')` in sql.
func sqlList(t *testing.T, sql, column string) []string {
	t.Helper()
	m := regexp.MustCompile(`\b` + column + ` IN \(([^)]*)\)`).FindStringSubmatch(sql)
	if m == nil {
		t.Fatalf("no %s IN (...) in the migration", column)
	}
	var out []string
	for _, v := range strings.Split(m[1], ",") {
		out = append(out, strings.Trim(strings.TrimSpace(v), "'"))
	}
	return out
}

// lifecycleOutcomes widened the review and streak outcome CHECKs for the account lifecycle refusals.
const lifecycleOutcomes = "00059_lifecycle_review_streak_outcomes.sql"

// after is the migration text from the first marker on (the Up section comes first in the file).
func after(t *testing.T, sql, marker string) string {
	t.Helper()
	i := strings.Index(sql, marker)
	if i < 0 {
		t.Fatalf("no %q in the migration", marker)
	}
	return sql[i:]
}

func sameSet(t *testing.T, what string, goVals, sqlVals []string) {
	t.Helper()
	g, s := slices.Sorted(slices.Values(goVals)), slices.Sorted(slices.Values(sqlVals))
	if !slices.Equal(g, s) {
		t.Errorf("%s: Go has %v, the migration says %v", what, g, s)
	}
}

func TestEntryTypesMatchTheCheck(t *testing.T) {
	sameSet(t, "point_entries.type", ledger.EntryTypes, sqlList(t, migration(t, "00001_ledger.sql"), "type"))
}

func TestCategoriesMatchTheCheck(t *testing.T) {
	sameSet(t, "point_entries.category", append([]string{ledger.CategoryAdmin}, earn.Categories...),
		sqlList(t, migration(t, "00001_ledger.sql"), "category"))
}

func TestEarnReasonsMatchTheCheck(t *testing.T) {
	sameSet(t, "earn_eligibility.reason", ledger.EarnReasons, sqlList(t, migration(t, "00016_earn_eligibility.sql"), "reason"))
}

// The latest status CHECK (00017 replaced 00007's) is the Go statuses.
func TestAdjustmentStatusesMatchTheCheck(t *testing.T) {
	sameSet(t, "adjustment_requests.status",
		[]string{adjust.StatusPending, adjust.StatusApproved, adjust.StatusRejected, adjust.StatusExpired, adjust.StatusWithdrawn},
		sqlList(t, migration(t, "00017_adjustment_expiry_withdraw.sql"), "status"))
}

// Issue log kinds and statuses (00024) and the budgets it seeds are the Go ones (intent 0030).
func TestIssueLogVocabularyMatchesTheMigration(t *testing.T) {
	sql := migration(t, "00024_issue_log.sql")
	sameSet(t, "issue_log.kind", issuelog.Kinds, sqlList(t, sql, "kind"))
	sameSet(t, "issue_log.status", issuelog.Statuses, sqlList(t, sql, "status"))
	var seeded []string
	for _, m := range regexp.MustCompile(`\('budget:([a-z_]+)', 'budget', 'points'\)`).FindAllStringSubmatch(sql, -1) {
		seeded = append(seeded, m[1])
	}
	sameSet(t, "seeded budgets", append([]string{ledger.BudgetReserve}, ledger.CategoryBudgets...), seeded)
	if m := regexp.MustCompile(`char_length\(btrim\(reason\)\) >= (\d+)`).FindStringSubmatch(sql); m == nil || m[1] != strconv.Itoa(audit.MinReasonLen) {
		t.Errorf("issue_log reason CHECK = %v, audit.MinReasonLen = %d", m, audit.MinReasonLen)
	}
	if m := regexp.MustCompile(`lak_paid = abs\(amount::bigint\) \* (\d+)`).FindStringSubmatch(sql); m == nil || m[1] != strconv.Itoa(issuelog.LAKPerSponsorPoint) {
		t.Errorf("issue_log lak CHECK = %v, issue.LAKPerSponsorPoint = %d", m, issuelog.LAKPerSponsorPoint)
	}
}

func TestCampaignStatusesMatchTheCheck(t *testing.T) {
	sql := migration(t, "00025_account_slices.sql")
	sameSet(t, "campaigns.status", issuelog.CampaignStatuses, sqlList(t, sql, "status"))
	if m := regexp.MustCompile(`char_length\(btrim\(end_reason\)\) >= (\d+)`).FindStringSubmatch(sql); m == nil || m[1] != strconv.Itoa(audit.MinReasonLen) {
		t.Errorf("campaigns end_reason CHECK = %v, audit.MinReasonLen = %d", m, audit.MinReasonLen)
	}
}

func TestCampaignOutcomesMatchTheCheck(t *testing.T) {
	// 00058 (intents 0053-0054) last set the outcome CHECK; its Up section comes first in the file.
	sameSet(t, "campaign_decisions.outcome", earn.CampaignOutcomes, sqlList(t, migration(t, "00058_deletion_test_group.sql"), "outcome"))
	sql := migration(t, "00028_campaign_earns.sql")
	// The seeded switch must fit the key grammar, or the migration fails on a clean database.
	if !regexp.MustCompile(killswitch.KeyPattern).MatchString(earn.RuleSwitchKey(earn.RuleSponsorActivity)) ||
		!strings.Contains(sql, "'"+earn.RuleSwitchKey(earn.RuleSponsorActivity)+"', true") {
		t.Errorf("%s is not seeded off within the key grammar", earn.RuleSwitchKey(earn.RuleSponsorActivity))
	}
}

// Review statuses, outcomes and flags (00052, intent 0050) are the Go ones.
func TestReviewVocabularyMatchesTheMigration(t *testing.T) {
	sql := migration(t, "00052_reviews.sql")
	sameSet(t, "reviews.status", ledger.ReviewStatuses, sqlList(t, sql, "status"))
	// 00059 (intents 0052-0054 meet 0050) last set the outcome CHECK.
	sameSet(t, "reviews.outcome", ledger.ReviewOutcomes, sqlList(t, after(t, migration(t, lifecycleOutcomes), "ADD CONSTRAINT reviews_outcome_check"), "outcome"))
	m := regexp.MustCompile(`flags <@ ARRAY\[([^\]]*)\]`).FindStringSubmatch(sql)
	if m == nil {
		t.Fatal("no flags <@ ARRAY[...] in the migration")
	}
	var flags []string
	for _, v := range strings.Split(m[1], ",") {
		flags = append(flags, strings.Trim(strings.TrimSpace(v), "'"))
	}
	sameSet(t, "reviews.flags", earn.ReviewFlags, flags)
	if !regexp.MustCompile(killswitch.KeyPattern).MatchString(earn.RuleSwitchKey(earn.RuleReview)) {
		t.Errorf("%s does not fit the key grammar", earn.RuleSwitchKey(earn.RuleReview))
	}
}

// streak_days (00055, intent 0051): kinds, stored outcomes and freezes are the Go ones, and the
// bought-freeze bound is the setting.
func TestStreakVocabularyMatchesTheMigration(t *testing.T) {
	sql := migration(t, "00055_streak_days.sql")
	sameSet(t, "streak_days.kind", earn.StreakKinds, sqlList(t, sql, "kind"))
	// 00059 (intents 0052-0054 meet 0051) last set the outcome and kind CHECKs: a refused day holds
	// every outcome but the counted and saved ones.
	widened := migration(t, lifecycleOutcomes)
	sameSet(t, "streak_days.outcome", earn.StreakOutcomes, sqlList(t, after(t, widened, "ADD CONSTRAINT streak_days_outcome_check"), "outcome"))
	refused := slices.DeleteFunc(slices.Clone(earn.StreakOutcomes), func(o string) bool {
		return o == earn.OutcomeAwarded || o == earn.OutcomeDailyCapReached || o == earn.OutcomePaused || o == earn.OutcomeSaved
	})
	sameSet(t, "streak_days_kind refused outcomes", refused, sqlList(t, after(t, widened, "kind <> 'refused' OR"), "outcome"))
	sameSet(t, "streak_days.freeze_used", earn.Freezes, sqlList(t, sql, "freeze_used"))
	if !strings.Contains(sql, fmt.Sprintf("bought_freezes BETWEEN 0 AND %d", earn.Default.Streak.MaxBoughtFreezes)) {
		t.Errorf("bought_freezes CHECK is not 0..%d", earn.Default.Streak.MaxBoughtFreezes)
	}
}

// The report's per-category FILTERs must cover the earn categories, or the movement stops adding up.
func TestReportFiltersCoverEveryEarnCategory(t *testing.T) {
	b, err := os.ReadFile("queries/report.sql")
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, m := range regexp.MustCompile(`type = 'earn' AND category = '([a-z]+)'`).FindAllStringSubmatch(string(b), -1) {
		got = append(got, m[1])
	}
	sameSet(t, "report.sql earned_<category> lines", earn.Categories, got)
}

// Creator cash (intent 0042): the kinds of 00030, the metrics and day outcomes of 00031, and the
// creator.earn switch both the ledger and creatorcash name, seeded off within the key grammar.
func TestCreatorCashVocabularyMatchesTheMigrations(t *testing.T) {
	kinds := migration(t, "00030_creator_cash_kinds_and_switches.sql")
	sameSet(t, "creator_earnings.kind", creatorcash.Kinds, sqlList(t, kinds, "kind"))
	tables := migration(t, "00031_creator_pay_from_views.sql")
	sameSet(t, "creator_posts.metric", creatorcash.Metrics, sqlList(t, tables, "metric"))
	sameSet(t, "creator_post_days.outcome", creatorcash.DayOutcomes, sqlList(t, tables, "outcome"))
	if ledger.CreatorEarnSwitch != creatorcash.SwitchKey || !regexp.MustCompile(killswitch.KeyPattern).MatchString(creatorcash.SwitchKey) ||
		!strings.Contains(kinds, "('"+creatorcash.SwitchKey+"', true") {
		t.Errorf("%s is not seeded off within the key grammar, or the ledger names another key", creatorcash.SwitchKey)
	}
	if !strings.Contains(tables, fmt.Sprintf("quantity BETWEEN 0 AND %d", creatorcash.MaxQuantity)) ||
		!strings.Contains(tables, fmt.Sprintf("octet_length(post_id) BETWEEN 1 AND %d", creatorcash.MaxPostIDLen)) {
		t.Error("the quantity or post_id bound differs from creatorcash")
	}
}

func TestKillSwitchKeyGrammarMatchesTheCheck(t *testing.T) {
	// 00051 (redeem.issue, intent 0034) last set the CHECK; its Up section comes first in the file.
	m := regexp.MustCompile(`key ~ '([^']*)'`).FindStringSubmatch(migration(t, "00051_voucher_issue_switch.sql"))
	if m == nil {
		t.Fatal("no key ~ '...' in the migration")
	}
	if killswitch.KeyPattern != m[1] {
		t.Errorf("kill switch key grammar\n go  %s\n sql %s", killswitch.KeyPattern, m[1])
	}
}

func TestAuditActionGrammarMatchesTheCheck(t *testing.T) {
	m := regexp.MustCompile(`action ~ '([^']*)'`).FindStringSubmatch(migration(t, "00008_audit_log.sql"))
	if m == nil {
		t.Fatal("no action ~ '...' in the migration")
	}
	if audit.ActionPattern != m[1] {
		t.Errorf("audit action grammar: go %s, sql %s", audit.ActionPattern, m[1])
	}
}

// A statement's sponsor id is the sid of entry_moves.funder sponsor:{sid} (00023, intent 0033).
func TestStatementSponsorIDMatchesTheMovesCheck(t *testing.T) {
	m := regexp.MustCompile(`funder ~ '\^\(tripbuddy\|sponsor:([^)]*)\)\$'`).FindStringSubmatch(migration(t, "00023_entry_moves.sql"))
	if m == nil {
		t.Fatal("no funder ~ '...' in the migration")
	}
	if want := "^" + m[1] + "$"; report.SponsorIDPattern != want {
		t.Errorf("sponsor id grammar: go %s, sql %s", report.SponsorIDPattern, want)
	}
}

// Every reason column (kill switches, adjustments, audit_log) requires the same length.
func TestReasonLengthMatchesTheChecks(t *testing.T) {
	re := regexp.MustCompile(`char_length\(btrim\(reason\)\) >= (\d+)`)
	for _, name := range []string{"00004_kill_switches.sql", "00007_adjustments.sql", "00008_audit_log.sql"} {
		m := re.FindStringSubmatch(migration(t, name))
		if m == nil {
			t.Fatalf("%s: no reason length CHECK", name)
		}
		if n, _ := strconv.Atoi(m[1]); n != audit.MinReasonLen {
			t.Errorf("%s: reason length %d, audit.MinReasonLen = %d", name, n, audit.MinReasonLen)
		}
	}
}

func TestIDLengthMatchesTheChecks(t *testing.T) {
	sql := migration(t, "00010_entry_phone_device.sql")
	for _, col := range []string{"phone_id", "device_id"} {
		want := fmt.Sprintf("char_length(%s) BETWEEN 1 AND %d", col, ledger.MaxIDLen)
		if !strings.Contains(sql, want) {
			t.Errorf("migration 00010 has no %q (ledger.MaxIDLen = %d)", want, ledger.MaxIDLen)
		}
	}
}

// ledger.CountsAsActivity is the Go side of v_wallet_ledger_mismatch's last_activity_at filter:
// Reconcile compares the wallet cache with the view, so the two must agree on every type and sign.
func TestActivityRuleMatchesTheView(t *testing.T) {
	m := regexp.MustCompile(`FILTER \(WHERE type IN \(([^)]*)\) OR \(type = '(\w+)' AND amount > 0\)\)`).
		FindStringSubmatch(migration(t, "00006_reporting_views.sql"))
	if m == nil {
		t.Fatal("the activity FILTER of v_wallet_ledger_mismatch has changed shape: update this test and ledger.CountsAsActivity together")
	}
	always := map[string]bool{}
	for _, v := range strings.Split(m[1], ",") {
		always[strings.Trim(strings.TrimSpace(v), "'")] = true
	}
	creditsOnly := m[2]
	for _, typ := range ledger.EntryTypes {
		for _, amount := range []int{10, -10} {
			want := always[typ] || (typ == creditsOnly && amount > 0)
			if got := ledger.CountsAsActivity(typ, amount); got != want {
				t.Errorf("CountsAsActivity(%s, %d) = %v, the view says %v", typ, amount, got, want)
			}
		}
	}
}

// The test group control (00058, intent 0054): its splits and reason length are the Go ones.
func TestTestGroupVocabularyMatchesTheMigration(t *testing.T) {
	sql := migration(t, "00058_deletion_test_group.sql")
	sameSet(t, "test_group_changes.split", earn.TestGroupSplits, sqlList(t, sql, "split"))
	if m := regexp.MustCompile(`char_length\(btrim\(reason\)\) >= (\d+)`).FindStringSubmatch(sql); m == nil ||
		m[1] != strconv.Itoa(ledger.MinTestGroupReasonLen) || ledger.MinTestGroupReasonLen != audit.MinReasonLen {
		t.Errorf("test_group_changes reason CHECK = %v, ledger %d, audit %d", m, ledger.MinTestGroupReasonLen, audit.MinReasonLen)
	}
	if m := regexp.MustCompile(`bucket BETWEEN 0 AND (\d+)`).FindStringSubmatch(sql); m == nil || m[1] != strconv.Itoa(earn.TestGroupBuckets-1) {
		t.Errorf("test_group_members bucket CHECK = %v, earn.TestGroupBuckets = %d", m, earn.TestGroupBuckets)
	}
}

// Vendor payable kinds, statuses and limits (00061-00062) are the Go ones (intent 0026).
func TestVendorPayableVocabularyMatchesTheMigrations(t *testing.T) {
	sql := migration(t, "00061_vendor_payable.sql")
	reqs := after(t, sql, "CREATE TABLE vendor_payment_requests")
	sameSet(t, "vendor_payment_requests.kind", payable.Kinds, sqlList(t, reqs, "kind"))
	sameSet(t, "vendor_payment_requests.status", payable.Statuses, sqlList(t, reqs, "status"))
	sameSet(t, "vendor_payable_entries.kind", payable.EntryKinds, sqlList(t, after(t, sql, "CREATE TABLE vendor_payable_entries"), "kind"))
	sameSet(t, "vendor_disputes.status", payable.DisputeStatuses,
		sqlList(t, after(t, migration(t, "00062_vendor_disputes.sql"), "CREATE TABLE vendor_disputes"), "status"))
	for _, want := range []string{
		"amount_lak <= " + strconv.Itoa(payable.MaxAmountLAK),
		"BETWEEN 1 AND " + strconv.Itoa(payable.MaxBankReference),
		"vendor:" + strings.TrimSuffix(strings.TrimPrefix(payable.VendorIDPattern, "^"), "$"),
		">= " + strconv.Itoa(audit.MinReasonLen),
	} {
		if !strings.Contains(sql, want) {
			t.Errorf("00061 does not contain %q", want)
		}
	}
}

// TestCreatorDisputeVocabularyMatchesTheMigration: intent 0045's CHECKs and the adjust vocabularies.
func TestCreatorDisputeVocabularyMatchesTheMigration(t *testing.T) {
	m := migration(t, "00032_creator_disputes.sql")
	sameSet(t, "adjustment_requests.target", adjust.Targets, sqlList(t, m, "target"))
	sameSet(t, "adjustment_requests.creator_kind", adjust.CashKinds, sqlList(t, m, "creator_kind"))
	table := m[strings.Index(m, "CREATE TABLE creator_disputes"):]
	sameSet(t, "creator_disputes.channel", adjust.Channels, sqlList(t, table, "channel"))
	sameSet(t, "creator_disputes.status", adjust.DisputeStatuses, sqlList(t, table, "status"))
	if !strings.Contains(m, fmt.Sprintf("BETWEEN %d AND %d", adjust.MinSummary, adjust.MaxSummary)) {
		t.Error("the summary bounds differ from adjust")
	}
}

// Creator payout kinds, statuses and causes (00066, intent 0043) are the Go ones.
func TestPayoutVocabularyMatchesTheMigration(t *testing.T) {
	sql := migration(t, "00066_creator_payout.sql")
	sameSet(t, "creator_payout_batches.kind", payout.Kinds, sqlList(t, sql, "kind"))
	sameSet(t, "creator_payout_batches.status", payout.Statuses, sqlList(t, sql, "status"))
	lines := after(t, sql, "CREATE TABLE creator_payout_lines")
	sameSet(t, "creator_payout_lines.status", payout.LineStatuses, sqlList(t, lines, "status"))
	sameSet(t, "creator_payout_lines.cancel_cause", payout.CancelCauses, sqlList(t, lines, "cancel_cause"))
	holds := after(t, sql, "CREATE TABLE creator_payout_holds")
	sameSet(t, "creator_payout_holds.kind", payout.HoldKinds, sqlList(t, holds, "kind"))
	sameSet(t, "creator_payout_holds.outcome", payout.HoldOutcomes, sqlList(t, holds, "outcome"))
}

// Founding Creator guarantee outcomes (00068, intent 0044) are the Go ones; its switch key is seeded
// off by 00030 within the key grammar.
func TestGuaranteeVocabularyMatchesTheMigration(t *testing.T) {
	sql := migration(t, "00068_guarantee_lines.sql")
	sameSet(t, "guarantee_lines.outcome", creatorcash.GuaranteeOutcomes, sqlList(t, sql, "outcome"))
	if !regexp.MustCompile(killswitch.KeyPattern).MatchString(creatorcash.GuaranteeSwitchKey) ||
		!strings.Contains(migration(t, "00030_creator_cash_kinds_and_switches.sql"), "('"+creatorcash.GuaranteeSwitchKey+"', true") {
		t.Errorf("%s is not seeded off within the key grammar", creatorcash.GuaranteeSwitchKey)
	}
}
