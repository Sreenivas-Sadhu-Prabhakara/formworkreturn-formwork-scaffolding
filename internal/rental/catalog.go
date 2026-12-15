package rental

import (
	"fmt"
	"strings"
)

// RateUnit is the period a hire rate is quoted for.
type RateUnit string

const (
	PerDay   RateUnit = "day"
	PerWeek  RateUnit = "week"
	PerMonth RateUnit = "month"
)

// WeekDays is what a week means in a per-week rate: seven days, always. There
// is no six-day working week in the arithmetic, because material on a site
// over a Sunday is still off the dealer's yard.
const WeekDays = 7

// ParseRateUnit refuses an unknown unit loudly. An empty unit is not quietly
// a day: a rate with no unit is a rate nobody can bill.
func ParseRateUnit(raw string) (RateUnit, error) {
	switch RateUnit(strings.TrimSpace(strings.ToLower(raw))) {
	case PerDay:
		return PerDay, nil
	case PerWeek:
		return PerWeek, nil
	case PerMonth:
		return PerMonth, nil
	}
	return "", fmt.Errorf("%q is not a rate unit: use day, week or month", raw)
}

// AllRateUnits is for the interface's select, which sets an explicit value on
// every option.
func AllRateUnits() []RateUnit { return []RateUnit{PerDay, PerWeek, PerMonth} }

// Term is one of the dealer's own commercial terms: a rate, and the clause it
// came from. Nothing in this tool invents either half.
//
// A penalty with no clause recorded is not computed. The tool reports it as a
// quantity short with no agreed rate, which is a question for the dealer, not
// a number the tool is free to make up. See PenaltyLine in billing.go.
type Term struct {
	// RateMinor is the amount per unit short or per unit damaged, in minor
	// units. Nought means the dealer has not set a rate.
	RateMinor Minor `json:"rateMinor"`

	// Clause is where the rate comes from in the dealer's own paperwork:
	// "clause 7(b) of the hire agreement dated 2026-04-01", "the rate card
	// signed with the site". Free text; printed against every penalty the tool
	// computes from it.
	Clause string `json:"clause"`
}

// Set reports whether the dealer has given this term both a rate and a clause.
// Both are required: a rate with no clause is a number with no authority, and
// this tool will not put one on a bill.
func (t Term) Set() bool {
	return t.RateMinor > 0 && strings.TrimSpace(t.Clause) != ""
}

// Validate refuses a malformed term at the form.
func (t Term) Validate(what string) error {
	if t.RateMinor < 0 {
		return fmt.Errorf("the %s rate cannot be negative", what)
	}
	if t.RateMinor > MaxMinor {
		return fmt.Errorf("the %s rate is larger than this tool will handle", what)
	}
	if t.RateMinor > 0 && strings.TrimSpace(t.Clause) == "" {
		return fmt.Errorf("a %s rate needs the clause of your own agreement it comes from — this tool prints the basis of every charge it makes", what)
	}
	return nil
}

// Item is one line of hire material: plywood sheets, props, cuplock verticals,
// ledgers, spans, base jacks, U-heads. Codes are the dealer's own.
//
// The hire rate and both penalty terms live here as the CURRENT terms. They
// are also copied onto every issue movement at the moment of issue, and it is
// the copy on the movement that prices the bill — so changing a rate today
// does not silently reprice material that went out in March under the old
// rate. See Issue in movement.go.
type Item struct {
	Code string `json:"code"` // "PROP-3M", "PLY-12MM"
	Name string `json:"name"` // "Adjustable steel prop, 3 m"
	Unit string `json:"unit"` // "no.", "sheet", "m", "kg" — the dealer's own

	RateMinor Minor    `json:"rateMinor"`
	RateUnit  RateUnit `json:"rateUnit"`

	// Shortage is what the agreement says is payable per unit not returned.
	// It is a commercial term of the dealer's own, not a statutory figure.
	Shortage Term `json:"shortage"`

	// Damage is what the agreement says is payable per unit returned damaged.
	Damage Term `json:"damage"`

	// OwnedQty is how many the dealer owns in total, used only to show how
	// much of the fleet is out. Nought means "not recorded" and the tool then
	// says so rather than reporting a yard balance it cannot know.
	OwnedQty int `json:"ownedQty"`

	Note string `json:"note"`
}

// MaxQty caps any single quantity. Ten million props is already absurd; the
// cap is here so a mistyped quantity cannot overflow a multiplication.
const MaxQty = 10_000_000

// Validate checks an item before it joins the catalogue.
func (i Item) Validate() error {
	if strings.TrimSpace(i.Code) == "" {
		return fmt.Errorf("an item needs a code")
	}
	if strings.TrimSpace(i.Name) == "" {
		return fmt.Errorf("item %s needs a name", i.Code)
	}
	if _, err := ParseRateUnit(string(i.RateUnit)); err != nil {
		return fmt.Errorf("item %s: %w", i.Code, err)
	}
	if i.RateMinor < 0 || i.RateMinor > MaxMinor {
		return fmt.Errorf("item %s: the hire rate is outside what this tool will handle", i.Code)
	}
	if err := i.Shortage.Validate("shortage"); err != nil {
		return fmt.Errorf("item %s: %w", i.Code, err)
	}
	if err := i.Damage.Validate("damage"); err != nil {
		return fmt.Errorf("item %s: %w", i.Code, err)
	}
	if i.OwnedQty < 0 || i.OwnedQty > MaxQty {
		return fmt.Errorf("item %s: the owned quantity is outside what this tool will handle", i.Code)
	}
	return nil
}

// Site is a place material goes to: a project site, a contractor's yard, a
// branch depot. Codes are the dealer's own.
type Site struct {
	Code       string `json:"code"`
	Name       string `json:"name"`
	Contractor string `json:"contractor"` // who signed for it
	Note       string `json:"note"`
}

// Validate checks a site before it joins the catalogue.
func (s Site) Validate() error {
	if strings.TrimSpace(s.Code) == "" {
		return fmt.Errorf("a site needs a code")
	}
	if strings.TrimSpace(s.Name) == "" {
		return fmt.Errorf("site %s needs a name", s.Code)
	}
	return nil
}

// normaliseCode trims and upper-cases a code so "prop-3m" and "PROP-3M " are
// the same item. The display name keeps whatever case the dealer typed.
func normaliseCode(raw string) string {
	return strings.ToUpper(strings.Join(strings.Fields(strings.TrimSpace(raw)), " "))
}
