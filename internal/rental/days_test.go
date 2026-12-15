package rental

import "testing"

// hire builds a closed spell for the day-counting tests. An empty returnedOn
// leaves the material out.
func hire(issuedOn, returnedOn string, qty int, rate Minor, unit RateUnit) Segment {
	seg := Segment{
		ItemCode: "PROP", SiteCode: "SITE", Qty: qty,
		From: MustParseDate(issuedOn), OriginIssuedOn: MustParseDate(issuedOn),
		Start: StartIssue, End: EndOpen, RateMinor: rate, RateUnit: unit,
	}
	if returnedOn != "" {
		seg.To, seg.End = MustParseDate(returnedOn), EndReturned
	}
	return seg
}

// ---------------------------------------------------------------------------
// The boundaries the dispute is actually about
// ---------------------------------------------------------------------------

func TestChargedDaysUnderTheDefaultConvention(t *testing.T) {
	conv := DefaultDayConvention() // issue day charged, return day not, minimum one day
	cases := []struct {
		name             string
		issued, returned string
		wantDays         int
	}{
		{"out on Monday, back on Tuesday, is one day", "2026-03-02", "2026-03-03", 1},
		{"same-day issue and return is a part day, charged as one", "2026-03-02", "2026-03-02", 1},
		{"ten days", "2026-03-01", "2026-03-11", 10},
		{"over a month end", "2026-01-25", "2026-02-05", 11},
		{"over a leap day", "2028-02-28", "2028-03-01", 2},
		{"the same span in a year with no leap day", "2027-02-28", "2027-03-01", 1},
		{"over a whole leap February", "2028-02-01", "2028-03-01", 29},
		{"over a whole ordinary February", "2027-02-01", "2027-03-01", 28},
		{"over a year end", "2026-12-28", "2027-01-04", 7},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			charge, err := HireCharge(hire(c.issued, c.returned, 1, 100, PerDay), MustParseDate("2030-01-01"), conv)
			if err != nil {
				t.Fatal(err)
			}
			if charge.Days != c.wantDays {
				t.Errorf("issued %s, returned %s: charged %d days, want %d (window %s to %s)",
					c.issued, c.returned, charge.Days, c.wantDays, charge.ChargeFrom, charge.ChargeTo)
			}
		})
	}
}

func TestEveryCombinationOfTheIssueAndReturnDayRules(t *testing.T) {
	// One span — out on the 1st, back on the 5th — under all four settings.
	cases := []struct {
		issueDay, returnDay bool
		wantDays            int
		wantFrom, wantTo    string
	}{
		{true, false, 4, "2026-03-01", "2026-03-04"},
		{true, true, 5, "2026-03-01", "2026-03-05"},
		{false, true, 4, "2026-03-02", "2026-03-05"},
		{false, false, 3, "2026-03-02", "2026-03-04"},
	}
	for _, c := range cases {
		conv := DayConvention{ChargeIssueDay: c.issueDay, ChargeReturnDay: c.returnDay, MinimumDays: 1, MonthBasis: MonthBasis30}
		charge, err := HireCharge(hire("2026-03-01", "2026-03-05", 1, 100, PerDay), MustParseDate("2030-01-01"), conv)
		if err != nil {
			t.Fatal(err)
		}
		if charge.Days != c.wantDays || charge.ChargeFrom.String() != c.wantFrom || charge.ChargeTo.String() != c.wantTo {
			t.Errorf("issueDay=%v returnDay=%v: got %d days (%s to %s), want %d (%s to %s)",
				c.issueDay, c.returnDay, charge.Days, charge.ChargeFrom, charge.ChargeTo, c.wantDays, c.wantFrom, c.wantTo)
		}
	}
}

func TestSameDayHireUnderEveryConventionStillChargesTheMinimum(t *testing.T) {
	for _, issueDay := range []bool{true, false} {
		for _, returnDay := range []bool{true, false} {
			conv := DayConvention{ChargeIssueDay: issueDay, ChargeReturnDay: returnDay, MinimumDays: 1, MonthBasis: MonthBasis30}
			charge, err := HireCharge(hire("2026-03-02", "2026-03-02", 10, 500, PerDay), MustParseDate("2030-01-01"), conv)
			if err != nil {
				t.Fatal(err)
			}
			want := 1
			if issueDay && returnDay {
				want = 1 // the single day is charged on its own merits
			}
			if charge.Days != want {
				t.Errorf("issueDay=%v returnDay=%v: a same-day hire charged %d days, want %d", issueDay, returnDay, charge.Days, want)
			}
			if charge.AmountMinor != Minor(10*500*want) {
				t.Errorf("issueDay=%v returnDay=%v: amount %s", issueDay, returnDay, charge.AmountMinor)
			}
		}
	}
}

func TestAMinimumHireLiftsAShortSpellAndSaysSo(t *testing.T) {
	conv := DefaultDayConvention()
	conv.MinimumDays = 7
	charge, err := HireCharge(hire("2026-03-01", "2026-03-03", 1, 100, PerDay), MustParseDate("2030-01-01"), conv)
	if err != nil {
		t.Fatal(err)
	}
	if charge.SpanDays != 2 {
		t.Fatalf("the spell ran %d charged days, want 2", charge.SpanDays)
	}
	if charge.Days != 7 || charge.FloorDays != 5 {
		t.Fatalf("got %d days billed with %d from the minimum hire, want 7 and 5", charge.Days, charge.FloorDays)
	}
	// And a spell longer than the minimum is untouched by it.
	charge, err = HireCharge(hire("2026-03-01", "2026-03-20", 1, 100, PerDay), MustParseDate("2030-01-01"), conv)
	if err != nil {
		t.Fatal(err)
	}
	if charge.Days != 19 || charge.FloorDays != 0 {
		t.Fatalf("got %d days with %d from the floor, want 19 and 0", charge.Days, charge.FloorDays)
	}
}

func TestAnOpenHireIsChargedToTheDateAskedAbout(t *testing.T) {
	conv := DefaultDayConvention()
	seg := hire("2026-03-01", "", 1, 100, PerDay)
	cases := map[string]int{
		"2026-03-01": 1, // issued today: the issue day is charged
		"2026-03-02": 2,
		"2026-03-31": 31,
	}
	for asOf, want := range cases {
		charge, err := HireCharge(seg, MustParseDate(asOf), conv)
		if err != nil {
			t.Fatal(err)
		}
		if charge.Days != want {
			t.Errorf("as of %s: %d days, want %d", asOf, charge.Days, want)
		}
	}
}

// ---------------------------------------------------------------------------
// What a month means
// ---------------------------------------------------------------------------

func TestAThirtyDayMonthIsExactlyThirtyDays(t *testing.T) {
	conv := DefaultDayConvention() // MonthBasis30
	// A monthly rate of 3000 paise over a 31-day January: 31/30 of the rate.
	charge, err := HireCharge(hire("2026-01-01", "2026-02-01", 1, 3000, PerMonth), MustParseDate("2030-01-01"), conv)
	if err != nil {
		t.Fatal(err)
	}
	if charge.Days != 31 || charge.AmountMinor != 3100 {
		t.Fatalf("got %d days and %s, want 31 days and 31.00", charge.Days, charge.AmountMinor)
	}
	// A leap February under the same basis is 29/30 of the rate.
	charge, err = HireCharge(hire("2028-02-01", "2028-03-01", 1, 3000, PerMonth), MustParseDate("2030-01-01"), conv)
	if err != nil {
		t.Fatal(err)
	}
	if charge.Days != 29 || charge.AmountMinor != 2900 {
		t.Fatalf("leap February on a 30-day basis: got %d days and %s, want 29 days and 29.00", charge.Days, charge.AmountMinor)
	}
}

func TestACalendarMonthIsAWholeMonthWhateverItsLength(t *testing.T) {
	conv := DefaultDayConvention()
	conv.MonthBasis = MonthBasisCalendar

	cases := []struct {
		name             string
		issued, returned string
		wantMonths       int
		wantResidual     int
		wantAmount       Minor
	}{
		{"a 31-day January is one month", "2026-01-01", "2026-02-01", 1, 0, 3000},
		{"a 28-day February is one month", "2027-02-01", "2027-03-01", 1, 0, 3000},
		{"a 29-day leap February is one month", "2028-02-01", "2028-03-01", 1, 0, 3000},
		// 31 January to 28 February: the clamped anniversary is 28 February,
		// and with the return day uncharged the spell ends on the 27th, which
		// is exactly one calendar month.
		{"the 31st to the end of February is one month", "2026-01-31", "2026-02-28", 1, 0, 3000},
		// 15 January to 1 March in a leap year: one month to 14 February, then
		// 15 days pro-rated over the 29 days of that February.
		{"a month and a bit, pro-rated over the month the bit falls in", "2028-01-15", "2028-03-01", 1, 15, 3000 + 1552},
		// No whole month at all: 11 days pro-rated over the 31 of January.
		{"a short hire over a month end", "2026-01-25", "2026-02-05", 0, 11, 1065},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			charge, err := HireCharge(hire(c.issued, c.returned, 1, 3000, PerMonth), MustParseDate("2030-01-01"), conv)
			if err != nil {
				t.Fatal(err)
			}
			if charge.WholeMonths != c.wantMonths || charge.ResidualDays != c.wantResidual {
				t.Errorf("%s to %s: %d whole months and %d residual days, want %d and %d (%s)",
					c.issued, c.returned, charge.WholeMonths, charge.ResidualDays, c.wantMonths, c.wantResidual, charge.Basis)
			}
			if charge.AmountMinor != c.wantAmount {
				t.Errorf("%s to %s: %s, want %s (%s)", c.issued, c.returned, charge.AmountMinor, c.wantAmount, charge.Basis)
			}
		})
	}
}

func TestTheTwoMonthBasesDisagreeAndThatIsThePoint(t *testing.T) {
	// A leap February: a whole monthly rate on the calendar basis, 29/30 of it
	// on the 30-day basis. The dealer picks; the bill prints which.
	seg := hire("2028-02-01", "2028-03-01", 1, 3000, PerMonth)
	thirty := DefaultDayConvention()
	calendar := DefaultDayConvention()
	calendar.MonthBasis = MonthBasisCalendar

	a, err := HireCharge(seg, MustParseDate("2030-01-01"), thirty)
	if err != nil {
		t.Fatal(err)
	}
	b, err := HireCharge(seg, MustParseDate("2030-01-01"), calendar)
	if err != nil {
		t.Fatal(err)
	}
	if a.AmountMinor == b.AmountMinor {
		t.Fatal("the two month bases produced the same figure; if they cannot differ the parameter is decoration")
	}
	if a.AmountMinor != 2900 || b.AmountMinor != 3000 {
		t.Fatalf("30-day basis %s, calendar basis %s", a.AmountMinor, b.AmountMinor)
	}
}

func TestAWeeklyRateDividesBySeven(t *testing.T) {
	conv := DefaultDayConvention()
	charge, err := HireCharge(hire("2026-03-01", "2026-03-11", 2, 700, PerWeek), MustParseDate("2030-01-01"), conv)
	if err != nil {
		t.Fatal(err)
	}
	// 2 x 700 x 10 / 7 = 2000 exactly.
	if charge.Days != 10 || charge.AmountMinor != 2000 {
		t.Fatalf("got %d days and %s, want 10 days and 20.00 (%s)", charge.Days, charge.AmountMinor, charge.Basis)
	}
}

// ---------------------------------------------------------------------------
// Billing a long hire month by month must add up to billing it once
// ---------------------------------------------------------------------------

func TestBillingAWindowAtATimeAddsUpToTheWholeHire(t *testing.T) {
	conv := DefaultDayConvention()
	asOf := MustParseDate("2030-01-01")
	seg := hire("2026-01-01", "2026-03-01", 20, 250, PerDay)

	whole, err := HireCharge(seg, asOf, conv)
	if err != nil {
		t.Fatal(err)
	}
	windows := [][2]string{
		{"2026-01-01", "2026-01-31"},
		{"2026-02-01", "2026-02-28"},
		{"2026-03-01", "2026-03-31"},
	}
	var days int
	var sum Minor
	for _, w := range windows {
		part, err := HireChargeIn(seg, MustParseDate(w[0]), MustParseDate(w[1]), asOf, conv)
		if err != nil {
			t.Fatal(err)
		}
		days += part.Days
		sum += part.AmountMinor
	}
	if days != whole.Days || sum != whole.AmountMinor {
		t.Fatalf("month by month: %d days and %s; all at once: %d days and %s", days, sum, whole.Days, whole.AmountMinor)
	}
	if whole.Days != 59 { // 31 in January + 28 in February, the return day uncharged
		t.Fatalf("the whole hire charged %d days, want 59", whole.Days)
	}
}

func TestAMinimumHireIsBilledOnceAndInTheWindowTheSpellEnds(t *testing.T) {
	conv := DefaultDayConvention()
	conv.MinimumDays = 7
	asOf := MustParseDate("2030-01-01")
	// Out and back on 31 January: nought charged days of its own, seven billed.
	seg := hire("2026-01-31", "2026-01-31", 1, 100, PerDay)

	january, err := HireChargeIn(seg, MustParseDate("2026-01-01"), MustParseDate("2026-01-31"), asOf, conv)
	if err != nil {
		t.Fatal(err)
	}
	february, err := HireChargeIn(seg, MustParseDate("2026-02-01"), MustParseDate("2026-02-28"), asOf, conv)
	if err != nil {
		t.Fatal(err)
	}
	if january.Days != 7 {
		t.Fatalf("January billed %d days, want the whole 7-day minimum", january.Days)
	}
	if february.Days != 0 {
		t.Fatalf("February billed %d days, want nought: the minimum hire is billed once", february.Days)
	}
}

func TestARateWithNoUnitIsRefusedRatherThanPricedAsZero(t *testing.T) {
	seg := hire("2026-03-01", "2026-03-05", 1, 100, "")
	if _, err := HireCharge(seg, MustParseDate("2030-01-01"), DefaultDayConvention()); err == nil {
		t.Fatal("an issue with no rate unit must fail loudly; a silent nought is a bill nobody notices is wrong")
	}
}

func TestConventionSentenceNamesEveryRule(t *testing.T) {
	conv := DayConvention{ChargeIssueDay: true, ChargeReturnDay: false, MinimumDays: 1, MonthBasis: MonthBasis30}
	got := conv.Sentence()
	for _, want := range []string{"issue day is charged", "part day counts as one full day", "month is 30 days"} {
		if !contains(got, want) {
			t.Errorf("the convention sentence %q does not mention %q", got, want)
		}
	}
	conv = DayConvention{ChargeIssueDay: false, ChargeReturnDay: true, MinimumDays: 7, MonthBasis: MonthBasisCalendar}
	got = conv.Sentence()
	for _, want := range []string{"return day is charged", "minimum hire of 7 days", "calendar month"} {
		if !contains(got, want) {
			t.Errorf("the convention sentence %q does not mention %q", got, want)
		}
	}
}

func contains(haystack, needle string) bool {
	return len(haystack) >= len(needle) && indexOf(haystack, needle) >= 0
}

func indexOf(haystack, needle string) int {
	for i := 0; i+len(needle) <= len(haystack); i++ {
		if haystack[i:i+len(needle)] == needle {
			return i
		}
	}
	return -1
}

func TestConventionValidationRefusesNonsense(t *testing.T) {
	bad := DayConvention{MinimumDays: -1, MonthBasis: MonthBasis30}
	if err := bad.Validate(); err == nil {
		t.Error("a negative minimum hire must be refused")
	}
	bad = DayConvention{MinimumDays: 100000, MonthBasis: MonthBasis30}
	if err := bad.Validate(); err == nil {
		t.Error("a minimum hire of 100000 days must be refused")
	}
	bad = DayConvention{MinimumDays: 1, MonthBasis: "fortnight"}
	if err := bad.Validate(); err == nil {
		t.Error("an unknown month basis must be refused, not defaulted")
	}
}
