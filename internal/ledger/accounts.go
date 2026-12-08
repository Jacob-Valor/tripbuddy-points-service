package ledger

import (
	"errors"
	"fmt"
	"regexp"
	"strings"

	"github.com/paperplanehq/tripbuddy-points-service/internal/earn"
)

// Accounts of ledger option C (intent 0028): every point lives in one account and every change is a
// Move from one account to another. Keys:
//
//	user:{user_id}:tripbuddy        a user's points funded by TripBuddy
//	user:{user_id}:sponsor:{sid}    a user's points funded by one sponsor
//	budget:{category}, budget:reserve, sponsor:{sid}, end:{redeemed|expired|taken_back|converted}
//
// The funder part of a user key is the entry's funded_by value (tripbuddy or sponsor:{sid}), so
// one vocabulary names a funder everywhere.
type AccountKind string

const (
	KindUser    AccountKind = "user"
	KindBudget  AccountKind = "budget"
	KindSponsor AccountKind = "sponsor"
	KindEnd     AccountKind = "end"
)

// End accounts: where points finish.
const (
	EndRedeemed  = "redeemed"
	EndExpired   = "expired"
	EndTakenBack = "taken_back"
	EndConverted = "converted"
)

var EndAccounts = []string{EndRedeemed, EndExpired, EndTakenBack, EndConverted}

const (
	sponsorPrefix = "sponsor:"
	// BudgetReserve is the budget that tops up the category budgets.
	BudgetReserve = "reserve"
)

// The seven category budgets (design §2, intent 0030), seeded with the reserve by migration 00024.
const (
	BudgetWelcome = "welcome"
	BudgetHabit   = "habit"
	BudgetContent = "content"
	BudgetVisits  = "visits"
	BudgetSocial  = "social"
	BudgetGames   = "games"
	BudgetSystem  = "system"
)

var CategoryBudgets = []string{BudgetWelcome, BudgetHabit, BudgetContent, BudgetVisits, BudgetSocial, BudgetGames, BudgetSystem}

// categoryBudgets maps an earn category to the budget its TripBuddy earns draw (intent 0030 open
// question: the product owner confirms the mapping). admin is drawn by no earn yet.
var categoryBudgets = map[string]string{
	earn.CategoryDaily:  BudgetHabit,
	earn.CategoryCreate: BudgetContent,
	earn.CategoryVisit:  BudgetVisits,
	earn.CategoryPlay:   BudgetGames,
}

// CategoryBudget is the budget account key ("budget:<name>") an earn of category draws; false when
// none does.
func CategoryBudget(category string) (string, bool) {
	b, ok := categoryBudgets[category]
	if !ok {
		return "", false
	}
	return string(KindBudget) + ":" + b, true
}

var (
	// The sponsor id grammar is funded_by's (migration 00014).
	sponsorID = regexp.MustCompile(`^[A-Za-z0-9_-]{1,64}$`)
	budgetID  = regexp.MustCompile(`^[a-z][a-z0-9_]{0,63}$`)
)

// ErrAccountKey: a key or one of its parts does not follow the grammar above.
var ErrAccountKey = errors.New("invalid account key")

// Account is one parsed key. UserID and Funder are set for user accounts; Name for the others
// (budget category, sponsor id or end name).
type Account struct {
	Kind   AccountKind
	UserID string
	Funder string
	Name   string
}

// SponsorFunder is the funder value of sponsor sid.
func SponsorFunder(sid string) string { return sponsorPrefix + sid }

// IsSponsorFunder reports whether funder names a sponsor (sponsor:{sid}) rather than TripBuddy.
func IsSponsorFunder(funder string) bool { return strings.HasPrefix(funder, sponsorPrefix) }

// validFunder: tripbuddy or sponsor:{sid}.
func validFunder(f string) bool {
	if f == FundedTripbuddy {
		return true
	}
	sid, ok := strings.CutPrefix(f, sponsorPrefix)
	return ok && sponsorID.MatchString(sid)
}

// UserAccount is the account holding userID's points from funder. A user id may not contain ':',
// so a key parses back to the same account.
func UserAccount(userID, funder string) (Account, error) {
	if userID == "" || strings.Contains(userID, ":") {
		return Account{}, fmt.Errorf("%w: user id %q", ErrAccountKey, userID)
	}
	if !validFunder(funder) {
		return Account{}, fmt.Errorf("%w: funder %q", ErrAccountKey, funder)
	}
	return Account{Kind: KindUser, UserID: userID, Funder: funder}, nil
}

func BudgetAccount(category string) (Account, error) {
	if !budgetID.MatchString(category) {
		return Account{}, fmt.Errorf("%w: budget %q", ErrAccountKey, category)
	}
	return Account{Kind: KindBudget, Name: category}, nil
}

func SponsorAccount(sid string) (Account, error) {
	if !sponsorID.MatchString(sid) {
		return Account{}, fmt.Errorf("%w: sponsor %q", ErrAccountKey, sid)
	}
	return Account{Kind: KindSponsor, Name: sid}, nil
}

func EndAccount(name string) (Account, error) {
	for _, e := range EndAccounts {
		if e == name {
			return Account{Kind: KindEnd, Name: name}, nil
		}
	}
	return Account{}, fmt.Errorf("%w: end %q", ErrAccountKey, name)
}

// String is the account's key.
func (a Account) String() string {
	if a.Kind == KindUser {
		return "user:" + a.UserID + ":" + a.Funder
	}
	return string(a.Kind) + ":" + a.Name
}

// ParseAccount reads a key written by String; anything else is ErrAccountKey.
func ParseAccount(key string) (Account, error) {
	kind, rest, ok := strings.Cut(key, ":")
	if !ok {
		return Account{}, fmt.Errorf("%w: %q", ErrAccountKey, key)
	}
	switch AccountKind(kind) {
	case KindUser:
		user, funder, _ := strings.Cut(rest, ":")
		return UserAccount(user, funder)
	case KindBudget:
		return BudgetAccount(rest)
	case KindSponsor:
		return SponsorAccount(rest)
	case KindEnd:
		return EndAccount(rest)
	}
	return Account{}, fmt.Errorf("%w: %q", ErrAccountKey, key)
}

// Move is one zero-sum change: Amount leaves From and enters To (money rule M3).
type Move struct {
	From, To Account
	Amount   int
}

var (
	ErrMoveAmount     = errors.New("a move amount must be above 0")
	ErrMoveSameAcct   = errors.New("a move must leave one account for another")
	ErrMoveUserToUser = errors.New("no move from one user account to another (closed loop)")
)

// Validate checks M3 and M8: a positive amount, two different accounts, never user → user (not
// even between two funder accounts of the same user: a reclass of user points is not a move).
func (m Move) Validate() error {
	switch {
	case m.Amount <= 0:
		return ErrMoveAmount
	case m.From == m.To:
		return ErrMoveSameAcct
	case m.From.Kind == KindUser && m.To.Kind == KindUser:
		return ErrMoveUserToUser
	}
	return nil
}

// ValidateMoves checks every move of one move set; the first failure refuses the whole set.
func ValidateMoves(moves []Move) error {
	if len(moves) == 0 {
		return ErrMoveAmount
	}
	for i, m := range moves {
		if err := m.Validate(); err != nil {
			return fmt.Errorf("move %d (%s → %s): %w", i, m.From, m.To, err)
		}
	}
	return nil
}
