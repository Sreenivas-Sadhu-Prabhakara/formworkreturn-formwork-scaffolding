package rental

import (
	"errors"
	"fmt"
	"strconv"
	"strings"
)

// Money in this tool is an int64 count of MINOR UNITS — paise in India,
// centavos in the Philippines — and never a binary float. A rental invoice is
// added up over hundreds of line items across a month; a float64 rupee would
// drift, and the drift would land in an argument between a dealer and a
// contractor over a shortage penalty. Every amount crossing the API is minor
// units with the field name saying so (`...Minor`), and the interface prints
// the major unit beside the currency symbol the user chose.
type Minor int64

// MinorPerMajor is 100 in both markets this tool serves: 100 paise to the
// rupee, 100 centavos to the peso.
const MinorPerMajor int64 = 100

// MaxMinor caps any single rate or amount the tool will accept, at ten crore
// major units. It exists so a mistyped rate cannot overflow the arithmetic
// when multiplied by a quantity and a day count.
const MaxMinor Minor = 10_000_000_000 * 100

// String renders minor units as a plain major-unit decimal with two places and
// no symbol and no grouping, which is what a CSV wants. The interface adds the
// symbol.
func (m Minor) String() string {
	neg := m < 0
	v := int64(m)
	if neg {
		v = -v
	}
	out := fmt.Sprintf("%d.%02d", v/MinorPerMajor, v%MinorPerMajor)
	if neg {
		return "-" + out
	}
	return out
}

// ParseMinor reads a major-unit amount typed by a person — "1250", "1250.50",
// "₹1,250.50" — into minor units, exactly, with no float anywhere in the path.
// More than two decimal places is refused rather than silently truncated,
// because a rate of 12.345 a day is a typo the dealer needs to see.
func ParseMinor(raw string) (Minor, error) {
	s := strings.TrimSpace(raw)
	s = strings.NewReplacer(",", "", " ", "", "₹", "", "₱", "", "Rs.", "", "Rs", "", "PHP", "", "INR", "").Replace(s)
	if s == "" {
		return 0, nil
	}
	neg := strings.HasPrefix(s, "-")
	s = strings.TrimPrefix(strings.TrimPrefix(s, "-"), "+")

	whole, frac, hasFrac := strings.Cut(s, ".")
	if whole == "" {
		whole = "0"
	}
	w, err := strconv.ParseInt(whole, 10, 64)
	if err != nil || w < 0 {
		return 0, fmt.Errorf("%q is not an amount", raw)
	}
	var f int64
	if hasFrac {
		if len(frac) > 2 {
			return 0, fmt.Errorf("%q has more than two decimal places; amounts are in whole paise or centavos", raw)
		}
		for len(frac) < 2 {
			frac += "0"
		}
		f, err = strconv.ParseInt(frac, 10, 64)
		if err != nil || f < 0 {
			return 0, fmt.Errorf("%q is not an amount", raw)
		}
	}
	if w > int64(MaxMinor)/MinorPerMajor {
		return 0, fmt.Errorf("%q is larger than this tool will handle", raw)
	}
	out := Minor(w*MinorPerMajor + f)
	if neg {
		out = -out
	}
	return out, nil
}

// ErrDivideByZero guards the one way the rounding helper can be misused.
var ErrDivideByZero = errors.New("a rate cannot be divided by nought days")

// DivRoundHalfUp divides and rounds HALF UP AWAY FROM ZERO — 0.5 becomes 1,
// -0.5 becomes -1 — which is the rounding a hand-written rental bill uses and
// the only mode this tool applies.
//
// It is the single place any division happens in the money arithmetic. Every
// charge is built as an exact integer numerator over an exact integer
// denominator (quantity x rate x days over the days in the rate's unit) and
// rounded ONCE, here, at the end of the line. Rounding each day of a month
// separately and adding the results is how a monthly rate stops matching
// twelve of itself, so the tool never does that.
func DivRoundHalfUp(num, den int64) (int64, error) {
	if den == 0 {
		return 0, ErrDivideByZero
	}
	if den < 0 {
		num, den = -num, -den
	}
	if num >= 0 {
		return (num + den/2) / den, nil
	}
	return -((-num + den/2) / den), nil
}

// Currency is a symbol and a name for the minor unit, chosen by the user. The
// tool does no conversion of any kind and holds no rate between them: a
// register is in one currency, the one the dealer invoices in.
type Currency struct {
	Code   string `json:"code"`   // INR or PHP
	Symbol string `json:"symbol"` // ₹ or ₱
	Minor  string `json:"minor"`  // paise or centavos
}

// Currencies are the two markets this tool was written for.
func Currencies() []Currency {
	return []Currency{
		{Code: "INR", Symbol: "₹", Minor: "paise"},
		{Code: "PHP", Symbol: "₱", Minor: "centavos"},
	}
}

// ParseCurrency accepts either code and refuses anything else loudly, rather
// than defaulting to one of them and billing in the wrong money.
func ParseCurrency(code string) (Currency, error) {
	want := strings.ToUpper(strings.TrimSpace(code))
	for _, c := range Currencies() {
		if c.Code == want {
			return c, nil
		}
	}
	return Currency{}, fmt.Errorf("%q is not a currency this tool knows: use INR or PHP", code)
}
