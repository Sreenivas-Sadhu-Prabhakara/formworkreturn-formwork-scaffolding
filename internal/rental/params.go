package rental

import (
	"fmt"
	"strings"
)

// ---------------------------------------------------------------------------
// The day-counting convention
// ---------------------------------------------------------------------------
//
// Every rental dispute this tool exists to prevent is a dispute about the
// number of days. The convention is therefore NOT implicit in the arithmetic:
// it is this struct, it is stored in the data file, it is shown on every
// invoice line, and the boundaries are tested.
//
// There is no industry-wide answer to any of these questions, and this tool
// does not pretend there is. The defaults below are the commonest hire
// convention we could describe plainly; they are the dealer's to change, and
// whatever they are set to is printed on the bill.

// MonthBasis says what "a month" means when a rate is quoted per month.
type MonthBasis string

const (
	// MonthBasis30 treats a month as exactly 30 days, so a monthly rate is a
	// daily rate times thirty whatever month the hire falls in. This is the
	// commonest quotation in the trade and it is the default.
	MonthBasis30 MonthBasis = "30-day"

	// MonthBasisCalendar charges one whole monthly rate per whole calendar
	// month from the first charged day — 31 January to 28 February is one
	// month — and pro-rates the remainder over the length of the month the
	// remainder falls in, which is 29 days in a leap February.
	MonthBasisCalendar MonthBasis = "calendar"
)

// ParseMonthBasis refuses an unknown basis rather than defaulting to one,
// because the two bases give different money.
func ParseMonthBasis(raw string) (MonthBasis, error) {
	switch MonthBasis(strings.TrimSpace(raw)) {
	case MonthBasis30:
		return MonthBasis30, nil
	case MonthBasisCalendar:
		return MonthBasisCalendar, nil
	case "":
		return MonthBasis30, nil
	}
	return "", fmt.Errorf("%q is not a month basis: use %q or %q", raw, MonthBasis30, MonthBasisCalendar)
}

// DayConvention is the whole of the day-counting contract, in one place.
type DayConvention struct {
	// ChargeIssueDay: is the day the material left the yard a charged day?
	// Default true — the props were on the site that evening.
	ChargeIssueDay bool `json:"chargeIssueDay"`

	// ChargeReturnDay: is the day the material came back a charged day?
	// Default false — so an issue on the 1st returned on the 2nd is one day,
	// not two. Set both to true and that becomes two days.
	ChargeReturnDay bool `json:"chargeReturnDay"`

	// MinimumDays is the floor under any one hire, which is how "a part day
	// counts as a full day" is expressed: with the default convention, issue
	// and return on the same date gives nought charged days, and the floor
	// lifts it to one. Set it to 7 for a one-week minimum hire.
	MinimumDays int `json:"minimumDays"`

	// MonthBasis is what a per-month rate means. See MonthBasis above.
	MonthBasis MonthBasis `json:"monthBasis"`
}

// DefaultDayConvention is the tool's starting point, stated in the interface
// and in the README, and changed by the dealer to match their own terms.
func DefaultDayConvention() DayConvention {
	return DayConvention{
		ChargeIssueDay:  true,
		ChargeReturnDay: false,
		MinimumDays:     1,
		MonthBasis:      MonthBasis30,
	}
}

// MaxMinimumDays caps the minimum-hire floor at a year so a mistyped figure
// cannot bill a decade of props that went out on Tuesday.
const MaxMinimumDays = 365

// Validate refuses a convention that would produce nonsense, at the form,
// rather than letting it reach an invoice.
func (c DayConvention) Validate() error {
	if c.MinimumDays < 0 {
		return fmt.Errorf("a minimum hire cannot be %d days", c.MinimumDays)
	}
	if c.MinimumDays > MaxMinimumDays {
		return fmt.Errorf("a minimum hire of %d days is longer than this tool will accept (%d)", c.MinimumDays, MaxMinimumDays)
	}
	if _, err := ParseMonthBasis(string(c.MonthBasis)); err != nil {
		return err
	}
	return nil
}

// Normalise fills in a convention loaded from an older or hand-edited file.
func (c DayConvention) Normalise() DayConvention {
	if c.MonthBasis == "" {
		c.MonthBasis = MonthBasis30
	}
	if c.MinimumDays < 0 {
		c.MinimumDays = 0
	}
	return c
}

// Sentence is the convention in one line of English, printed on the invoice
// and shown above the outstanding board, so the number of days on the bill is
// never the first time either party meets the rule behind it.
func (c DayConvention) Sentence() string {
	var parts []string
	switch {
	case c.ChargeIssueDay && c.ChargeReturnDay:
		parts = append(parts, "both the issue day and the return day are charged")
	case c.ChargeIssueDay:
		parts = append(parts, "the issue day is charged, the return day is not")
	case c.ChargeReturnDay:
		parts = append(parts, "the return day is charged, the issue day is not")
	default:
		parts = append(parts, "neither the issue day nor the return day is charged")
	}
	switch c.MinimumDays {
	case 0:
		parts = append(parts, "no minimum hire")
	case 1:
		parts = append(parts, "a part day counts as one full day")
	default:
		parts = append(parts, fmt.Sprintf("a minimum hire of %d days", c.MinimumDays))
	}
	if c.MonthBasis == MonthBasisCalendar {
		parts = append(parts, "a month is a calendar month, the remainder pro-rated over the length of its own month")
	} else {
		parts = append(parts, "a month is 30 days")
	}
	return strings.Join(parts, "; ")
}

// ---------------------------------------------------------------------------
// Return matching
// ---------------------------------------------------------------------------
//
// When 40 of 100 props come back, which 40 came back? The tool matches returns
// against the OLDEST open issue first — first in, first out — so the longest
// standing material is cleared first and the remaining days accrue against the
// later lots. FIFO is named here, in the data model, because it changes the
// bill: under FIFO the 40 that came back are the 40 that had been out
// longest, and the days charged for them are the larger number.
const ReturnMatching = "FIFO — a return clears the oldest open issue first"

// ---------------------------------------------------------------------------
// Tax: GST on a rental service (India) and VAT (Philippines)
// ---------------------------------------------------------------------------
//
// NOTHING IN THIS TOOL ASSERTS A TAX RATE OR AN SAC CODE.
//
// The hire of formwork and scaffolding with no operator is a supply of
// services, and in India a services line on an invoice carries a Service
// Accounting Code. Which SAC, and at what rate, is a question for the current
// notifications and for the dealer's own accountant: the rate has moved, the
// classification of leasing and rental services has been reorganised, and a
// wrong SAC on a rental invoice is a real filing problem, not a cosmetic one.
// The Philippine VAT rate and the registration threshold below which a
// business is not VAT-registered at all are the same kind of question.
//
// So this tool ships an EMPTY tax profile. Both the code and the rate are
// typed in by the dealer from their own accountant's advice or the current
// notification, each one carries the note they wrote about where it came from,
// and until the dealer confirms each figure every invoice the tool produces is
// stamped DRAFT and the tool refuses to call it anything else.
type TaxProfile struct {
	// Label is what this line is called on the invoice: "GST", "VAT", or
	// whatever the dealer's own invoice says.
	Label string `json:"label"`

	// Code is the SAC (India) or the classification the dealer's invoice
	// carries (Philippines). Shipped empty. This tool asserts no code.
	Code string `json:"code"`

	// RateBasisPoints is the rate in hundredths of a percent, so 18% is 1800
	// and 12.5% is 1250 — an integer, because a tax rate multiplied into an
	// integer paise amount must not pass through a float. Shipped nought.
	RateBasisPoints int64 `json:"rateBasisPoints"`

	// Source is the dealer's own note: the notification number, the circular,
	// the date their accountant confirmed it. Free text, printed on the
	// invoice beside the figure.
	Source string `json:"source"`

	// Confirmed is set by the dealer, by hand, once they have checked the code
	// and the rate against the current rules. Until it is set, every invoice
	// is DRAFT and the tool says why. The tool never sets this itself.
	Confirmed bool `json:"confirmed"`
}

// DefaultTaxProfile is deliberately empty and unconfirmed.
func DefaultTaxProfile() TaxProfile {
	return TaxProfile{Label: "Tax", Confirmed: false}
}

// MaxRateBasisPoints caps a tax rate at 100%, which is already far past
// anything either market imposes and stops 18 being typed where 1800 belongs
// from producing a bill of eighteen times the hire.
const MaxRateBasisPoints int64 = 10000

// Validate checks the shape of the profile, not its correctness — no code in
// this repository knows what the right SAC or rate is.
func (t TaxProfile) Validate() error {
	if t.RateBasisPoints < 0 {
		return fmt.Errorf("a tax rate cannot be negative")
	}
	if t.RateBasisPoints > MaxRateBasisPoints {
		return fmt.Errorf("a tax rate of %s%% is past anything this tool will accept; the rate is in hundredths of a percent, so 18%% is 1800", BasisPointsPercent(t.RateBasisPoints))
	}
	if t.Confirmed && strings.TrimSpace(t.Source) == "" {
		return fmt.Errorf("confirming the tax figures needs the source you checked them against, so the invoice can print it")
	}
	return nil
}

// Blockers lists, in the dealer's language, every reason an invoice built with
// this profile is still a draft. An empty list means the dealer has confirmed
// the figures — it never means the tool verified them.
func (t TaxProfile) Blockers() []string {
	var out []string
	if strings.TrimSpace(t.Code) == "" {
		out = append(out, "No SAC or tax classification code has been entered. This tool ships none and will not guess one — check the current rules.")
	}
	if t.RateBasisPoints == 0 {
		out = append(out, "The tax rate is nought. If your supply is taxable, enter the rate from the current notification; if it is genuinely not taxable, confirm the profile and say so in the source note.")
	}
	if strings.TrimSpace(t.Source) == "" {
		out = append(out, "No source is recorded for the code and the rate. Write down where you checked them.")
	}
	if !t.Confirmed {
		out = append(out, "The tax figures have not been confirmed. Tick the confirmation under Terms & tax once you have checked the code and the rate against the current rules.")
	}
	return out
}

// BasisPointsPercent renders a basis-point rate as a percentage string with no
// float in the path: 1800 becomes "18", 1250 becomes "12.5".
func BasisPointsPercent(bp int64) string {
	neg := bp < 0
	if neg {
		bp = -bp
	}
	whole := bp / 100
	frac := bp % 100
	out := fmt.Sprintf("%d", whole)
	switch {
	case frac == 0:
	case frac%10 == 0:
		out = fmt.Sprintf("%d.%d", whole, frac/10)
	default:
		out = fmt.Sprintf("%d.%02d", whole, frac)
	}
	if neg {
		return "-" + out
	}
	return out
}
