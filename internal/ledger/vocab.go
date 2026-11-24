package ledger

import "time"

// Entry types (the point_entries.type CHECK; the db vocabulary test ties them). Only earn and admin
// have a producer here; the rest belong to planned phases and are named so every rule below is
// written for the whole set.
const (
	TypeEarn     = "earn"
	TypeSpend    = "spend"
	TypeTakeBack = "take_back"
	TypeExpiry   = "expiry"
	TypeRefund   = "refund"
	TypeAdmin    = "admin"
)

// EntryTypes lists every entry type.
var EntryTypes = []string{TypeEarn, TypeSpend, TypeTakeBack, TypeExpiry, TypeRefund, TypeAdmin}

// CountsAsActivity reports whether an entry of this type and sign moves the wallet's
// last_activity_at: earn, spend, refund and admin credits do (Spec B.2). Reconcile compares the
// wallet with view v_wallet_ledger_mismatch, which spells the same rule in SQL (db vocabulary test).
func CountsAsActivity(entryType string, amount int) bool {
	switch entryType {
	case TypeEarn, TypeSpend, TypeRefund:
		return true
	case TypeAdmin:
		return amount > 0
	}
	return false
}

// activityAt is the wallet's new last_activity_at for an entry written at at: at when the entry
// counts as activity, nil (keep the old one) when not.
func activityAt(entryType string, amount int, at time.Time) *time.Time {
	if !CountsAsActivity(entryType, amount) {
		return nil
	}
	return &at
}
