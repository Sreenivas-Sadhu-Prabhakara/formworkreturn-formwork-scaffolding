package rental

import (
	"strings"
	"testing"
)

func bill(t *testing.T, r *Register, site, from, to, asOf string, claim bool) Invoice {
	t.Helper()
	inv, err := r.Bill(site, MustParseDate(from), MustParseDate(to), MustParseDate(asOf), claim)
	if err != nil {
		t.Fatalf("bill %s %s..%s: %v", site, from, to, err)
	}
	return inv
}

// ---------------------------------------------------------------------------
// The hire bill
// ---------------------------------------------------------------------------

func TestABillPricesEveryHireLineAndShowsItsDerivation(t *testing.T) {
	r := fixture(t)
	issue(t, r, "PROP-3M", "SITE-A", 100, "2026-03-01")
	ret(t, r, "PROP-3M", "SITE-A", 40, 0, "2026-03-11")

	inv := bill(t, r, "SITE-A", "2026-03-01", "2026-03-31", "2026-03-31", false)
	if len(inv.HireLines) != 2 {
		t.Fatalf("%d hire lines, want 2: the part that came back and the part still out", len(inv.HireLines))
	}
	// 40 back after 10 charged days at 250 paise = 100000; 60 still out for
	// 31 days at 250 = 465000.
	var returned, out *HireLine
	for i := range inv.HireLines {
		if inv.HireLines[i].Status == "STILL OUT" {
			out = &inv.HireLines[i]
		} else {
			returned = &inv.HireLines[i]
		}
	}
	if returned == nil || out == nil {
		t.Fatalf("expected one returned line and one still-out line, got %+v", inv.HireLines)
	}
	if returned.Charge.Days != 10 || returned.Charge.AmountMinor != 100000 {
		t.Errorf("the returned line: %d days, %s (%s)", returned.Charge.Days, returned.Charge.AmountMinor, returned.Charge.Basis)
	}
	if out.Charge.Days != 31 || out.Charge.AmountMinor != 465000 {
		t.Errorf("the still-out line: %d days, %s (%s)", out.Charge.Days, out.Charge.AmountMinor, out.Charge.Basis)
	}
	if inv.HireMinor != 565000 {
		t.Errorf("hire total %s, want 5650.00", inv.HireMinor)
	}
	for _, line := range inv.HireLines {
		if line.Charge.Basis == "" {
			t.Error("a hire line carries no basis; every number on the bill has to show how it was reached")
		}
	}
	if inv.ConventionSentence == "" || !strings.Contains(inv.ConventionSentence, "issue day") {
		t.Errorf("the bill does not state the day-counting convention: %q", inv.ConventionSentence)
	}
	if !strings.Contains(inv.ReturnMatching, "FIFO") {
		t.Errorf("the bill does not state the return-matching rule: %q", inv.ReturnMatching)
	}
	if !strings.Contains(inv.RoundingNote, "half up") {
		t.Errorf("the bill does not state the rounding mode: %q", inv.RoundingNote)
	}
}

func TestMaterialStillOutIsReportedAsStillOutAndNeverAsReturned(t *testing.T) {
	r := fixture(t)
	issue(t, r, "PROP-3M", "SITE-A", 25, "2026-03-01")

	inv := bill(t, r, "SITE-A", "2026-03-01", "2026-03-31", "2026-03-31", false)
	if inv.StillOut != 25 {
		t.Fatalf("stillOut %d, want 25", inv.StillOut)
	}
	if inv.HireLines[0].Status != "STILL OUT" {
		t.Fatalf("status %q, want STILL OUT", inv.HireLines[0].Status)
	}
	joined := strings.Join(inv.Notes, " ")
	if !strings.Contains(joined, "no return recorded") {
		t.Errorf("the bill does not say the material has no return recorded: %v", inv.Notes)
	}
	// With no shortage claimed, no penalty is asserted.
	if len(inv.Penalties) != 0 {
		t.Errorf("a shortage was charged without being claimed: %+v", inv.Penalties)
	}
}

func TestAnEmptyWindowDoesNotReadAsNothingWasOnHire(t *testing.T) {
	r := fixture(t)
	issue(t, r, "PROP-3M", "SITE-A", 25, "2026-03-01")
	ret(t, r, "PROP-3M", "SITE-A", 25, 0, "2026-03-05")

	inv := bill(t, r, "SITE-A", "2026-06-01", "2026-06-30", "2026-06-30", false)
	if len(inv.HireLines) != 0 {
		t.Fatalf("%d lines in a window with nothing in it", len(inv.HireLines))
	}
	joined := strings.Join(inv.Notes, " ")
	if !strings.Contains(joined, "not a finding") {
		t.Errorf("an empty bill must say it is not a finding that nothing was on hire, got %v", inv.Notes)
	}
}

func TestABillRefusesAnImpossibleWindow(t *testing.T) {
	r := fixture(t)
	if _, err := r.Bill("SITE-A", MustParseDate("2026-03-31"), MustParseDate("2026-03-01"), MustParseDate("2026-03-31"), false); err == nil {
		t.Error("a window that ends before it starts was accepted")
	}
	if _, err := r.Bill("SITE-A", Date{}, MustParseDate("2026-03-01"), MustParseDate("2026-03-31"), false); err == nil {
		t.Error("a window with no start was accepted")
	}
	if _, err := r.Bill("SITE-A", MustParseDate("2026-03-01"), MustParseDate("2026-03-31"), MustParseDate("2026-03-10"), false); err == nil {
		t.Error("a bill reading the register as of the 10th was allowed to bill to the 31st, which would invent days")
	}
	if _, err := r.Bill("NOWHERE", MustParseDate("2026-03-01"), MustParseDate("2026-03-31"), MustParseDate("2026-03-31"), false); err == nil {
		t.Error("a bill for a site that is not in the catalogue was produced")
	}
}

// ---------------------------------------------------------------------------
// Penalties are the dealer's own terms, and show their basis
// ---------------------------------------------------------------------------

func TestAShortagePenaltyShowsRateQuantityAndTheClauseItCameFrom(t *testing.T) {
	r := fixture(t)
	issue(t, r, "PROP-3M", "SITE-A", 100, "2026-03-01")
	ret(t, r, "PROP-3M", "SITE-A", 93, 0, "2026-03-20")

	inv := bill(t, r, "SITE-A", "2026-03-01", "2026-03-31", "2026-03-31", true)
	var short *PenaltyLine
	for i := range inv.Penalties {
		if inv.Penalties[i].Reason == PenaltyShortage {
			short = &inv.Penalties[i]
		}
	}
	if short == nil {
		t.Fatal("no shortage line on a bill where seven props never came back")
	}
	if short.Qty != 7 || short.RateMinor != 120000 || !short.Priced {
		t.Fatalf("got qty %d, rate %s, priced %v; want 7 at 1200.00", short.Qty, short.RateMinor, short.Priced)
	}
	if short.AmountMinor != 840000 {
		t.Fatalf("amount %s, want 8400.00", short.AmountMinor)
	}
	for _, want := range []string{"7", "1200.00", "clause 7(b)"} {
		if !strings.Contains(short.Basis, want) {
			t.Errorf("the basis %q does not state %q", short.Basis, want)
		}
	}
	if !strings.Contains(short.Clause, "hire agreement") {
		t.Errorf("the penalty does not name the term it came from: %q", short.Clause)
	}
}

func TestAShortageWithNoAgreedTermIsNotPricedAndNotIgnored(t *testing.T) {
	r := fixture(t)
	// Plywood ships with no shortage term: nothing has been agreed.
	issue(t, r, "PLY-12MM", "SITE-A", 50, "2026-03-01")
	ret(t, r, "PLY-12MM", "SITE-A", 44, 0, "2026-03-20")

	inv := bill(t, r, "SITE-A", "2026-03-01", "2026-03-31", "2026-03-31", true)
	if len(inv.Penalties) != 1 {
		t.Fatalf("%d penalty lines, want 1", len(inv.Penalties))
	}
	line := inv.Penalties[0]
	if line.Priced || line.AmountMinor != 0 {
		t.Fatalf("a shortage with no agreed term was priced at %s; this tool ships no shortage rate and must not invent one", line.AmountMinor)
	}
	if line.Qty != 6 {
		t.Fatalf("quantity short %d, want 6 — the shortage is still reported", line.Qty)
	}
	if !strings.Contains(line.Basis, "NOT PRICED") {
		t.Errorf("the line does not say it is unpriced: %q", line.Basis)
	}
	if inv.Unpriced != 1 {
		t.Fatalf("unpriced count %d, want 1", inv.Unpriced)
	}
	if inv.PenaltyMinor != 0 {
		t.Fatalf("an unpriced penalty leaked into the total: %s", inv.PenaltyMinor)
	}
	if !inv.Draft {
		t.Fatal("a bill with an unpriced penalty on it must be a draft")
	}
	joined := strings.Join(inv.DraftReasons, " ")
	if !strings.Contains(joined, "no agreed rate") {
		t.Errorf("the draft reasons do not explain the unpriced penalty: %v", inv.DraftReasons)
	}
}

func TestDamagedMaterialIsChargedUnderItsOwnTermNotTheShortageTerm(t *testing.T) {
	r := fixture(t)
	issue(t, r, "PROP-3M", "SITE-A", 100, "2026-03-01")
	ret(t, r, "PROP-3M", "SITE-A", 90, 10, "2026-03-20")

	inv := bill(t, r, "SITE-A", "2026-03-01", "2026-03-31", "2026-03-31", false)
	if len(inv.Penalties) != 1 {
		t.Fatalf("%d penalty lines, want 1 damage line", len(inv.Penalties))
	}
	line := inv.Penalties[0]
	if line.Reason != PenaltyDamage || line.Qty != 10 || line.RateMinor != 30000 {
		t.Fatalf("got %s %d at %s; want a damage line of 10 at 300.00", line.Reason, line.Qty, line.RateMinor)
	}
	if line.AmountMinor != 300000 {
		t.Fatalf("amount %s, want 3000.00", line.AmountMinor)
	}
	if !strings.Contains(line.Basis, "clause 8(a)") {
		t.Errorf("the damage line does not name its clause: %q", line.Basis)
	}
	if !strings.Contains(line.Basis, "damaged") {
		t.Errorf("the damage line does not say what it is for: %q", line.Basis)
	}
}

func TestDamageOutsideTheWindowIsNotOnThisBill(t *testing.T) {
	r := fixture(t)
	issue(t, r, "PROP-3M", "SITE-A", 100, "2026-03-01")
	ret(t, r, "PROP-3M", "SITE-A", 90, 10, "2026-04-20")

	march := bill(t, r, "SITE-A", "2026-03-01", "2026-03-31", "2026-04-30", false)
	if len(march.Penalties) != 0 {
		t.Fatalf("March's bill carries April's damage: %+v", march.Penalties)
	}
	april := bill(t, r, "SITE-A", "2026-04-01", "2026-04-30", "2026-04-30", false)
	if len(april.Penalties) != 1 {
		t.Fatalf("April's bill has %d penalty lines, want 1", len(april.Penalties))
	}
}

// ---------------------------------------------------------------------------
// Tax: unconfirmed figures block the bill
// ---------------------------------------------------------------------------

func TestABillIsADraftUntilTheTaxFiguresAreConfirmed(t *testing.T) {
	r := fixture(t)
	issue(t, r, "PROP-3M", "SITE-A", 10, "2026-03-01")
	ret(t, r, "PROP-3M", "SITE-A", 10, 0, "2026-03-11")

	inv := bill(t, r, "SITE-A", "2026-03-01", "2026-03-31", "2026-03-31", false)
	if !inv.Draft {
		t.Fatal("a bill built on an empty, unconfirmed tax profile must be a draft")
	}
	joined := strings.Join(inv.DraftReasons, " ")
	for _, want := range []string{"SAC", "check the current rules", "rate is nought"} {
		if !strings.Contains(joined, want) {
			t.Errorf("the draft reasons do not mention %q: %v", want, inv.DraftReasons)
		}
	}
	if inv.TaxMinor != 0 {
		t.Fatalf("tax of %s was charged on an empty profile; this tool asserts no rate", inv.TaxMinor)
	}
	if inv.TotalMinor != inv.SubtotalMinor {
		t.Fatal("the total differs from the subtotal with no tax rate set")
	}
}

func TestOnceTheDealerConfirmsTheFiguresTheBillStopsBeingADraft(t *testing.T) {
	r := fixture(t)
	r.Tax = TaxProfile{
		Label: "GST", Code: "the code our accountant gave us", RateBasisPoints: 1800,
		Source:    "confirmed with our accountant on 2026-03-28 against the current notification",
		Confirmed: true,
	}
	if err := r.Tax.Validate(); err != nil {
		t.Fatal(err)
	}
	issue(t, r, "PROP-3M", "SITE-A", 10, "2026-03-01")
	ret(t, r, "PROP-3M", "SITE-A", 10, 0, "2026-03-11")

	inv := bill(t, r, "SITE-A", "2026-03-01", "2026-03-31", "2026-03-31", false)
	if inv.Draft {
		t.Fatalf("still a draft after the figures were confirmed: %v", inv.DraftReasons)
	}
	// 10 props x 250 paise x 10 days = 25000; 18% of that is 4500.
	if inv.SubtotalMinor != 25000 || inv.TaxMinor != 4500 || inv.TotalMinor != 29500 {
		t.Fatalf("subtotal %s, tax %s, total %s; want 250.00, 45.00, 295.00", inv.SubtotalMinor, inv.TaxMinor, inv.TotalMinor)
	}
	if inv.Tax.Code != "the code our accountant gave us" || inv.Tax.Source == "" {
		t.Error("the bill does not carry the code and the source the dealer entered")
	}
}

func TestTaxIsRoundedHalfUpOnce(t *testing.T) {
	r := fixture(t)
	r.Tax = TaxProfile{Label: "VAT", Code: "entered by the dealer", RateBasisPoints: 50,
		Source: "the dealer's own note", Confirmed: true}
	// One prop for one day at 1 paise a day: a subtotal of 1 paise, and half a
	// basis point of tax, which rounds up to 1.
	item, _ := r.Item("PROP-3M")
	item.RateMinor = 1
	if _, err := r.PutItem(item); err != nil {
		t.Fatal(err)
	}
	issue(t, r, "PROP-3M", "SITE-A", 100, "2026-03-01")
	ret(t, r, "PROP-3M", "SITE-A", 100, 0, "2026-03-03")

	inv := bill(t, r, "SITE-A", "2026-03-01", "2026-03-31", "2026-03-31", false)
	// 100 x 1 x 2 days = 200 paise; 0.5% of 200 = 1 paise exactly.
	if inv.SubtotalMinor != 200 || inv.TaxMinor != 1 {
		t.Fatalf("subtotal %s, tax %s", inv.SubtotalMinor, inv.TaxMinor)
	}
}

func TestTaxProfileValidationRefusesTheClassicTypo(t *testing.T) {
	if err := (TaxProfile{RateBasisPoints: 180000}).Validate(); err == nil {
		t.Error("a rate of 1800% was accepted")
	}
	if err := (TaxProfile{RateBasisPoints: -1}).Validate(); err == nil {
		t.Error("a negative rate was accepted")
	}
	if err := (TaxProfile{RateBasisPoints: 1800, Confirmed: true}).Validate(); err == nil {
		t.Error("the figures were confirmed with no source recorded")
	}
	// 18 typed where 1800 belongs is a valid shape — it is 0.18% — so the tool
	// cannot refuse it. It is caught by the dealer reading the percentage the
	// interface prints back.
	if got := BasisPointsPercent(18); got != "0.18" {
		t.Errorf("BasisPointsPercent(18) = %q; the interface has to print this back so the typo is visible", got)
	}
}

func TestBlockersAreEmptyOnlyWhenTheDealerHasConfirmed(t *testing.T) {
	full := TaxProfile{Label: "GST", Code: "x", RateBasisPoints: 1800, Source: "y", Confirmed: true}
	if len(full.Blockers()) != 0 {
		t.Fatalf("a confirmed profile still blocks: %v", full.Blockers())
	}
	for _, p := range []TaxProfile{
		{Code: "x", RateBasisPoints: 1800, Source: "y"},       // not confirmed
		{RateBasisPoints: 1800, Source: "y", Confirmed: true}, // no code
		{Code: "x", Source: "y", Confirmed: true},             // no rate
		{Code: "x", RateBasisPoints: 1800, Confirmed: true},   // no source
	} {
		if len(p.Blockers()) == 0 {
			t.Errorf("profile %+v reported no blockers", p)
		}
	}
}

// ---------------------------------------------------------------------------
// Billing a whole hire month by month
// ---------------------------------------------------------------------------

func TestBillingASiteMonthByMonthAddsUpToTheWholeHire(t *testing.T) {
	r := fixture(t)
	issue(t, r, "PROP-3M", "SITE-A", 200, "2026-01-05")
	ret(t, r, "PROP-3M", "SITE-A", 80, 0, "2026-02-10")
	ret(t, r, "PROP-3M", "SITE-A", 120, 0, "2026-03-15")

	whole := bill(t, r, "SITE-A", "2026-01-01", "2026-03-31", "2026-03-31", false)
	var sum Minor
	for _, w := range [][2]string{
		{"2026-01-01", "2026-01-31"},
		{"2026-02-01", "2026-02-28"},
		{"2026-03-01", "2026-03-31"},
	} {
		sum += bill(t, r, "SITE-A", w[0], w[1], "2026-03-31", false).HireMinor
	}
	if sum != whole.HireMinor {
		t.Fatalf("month by month %s, all at once %s", sum, whole.HireMinor)
	}
	// 80 props from 5 January to 10 February is 36 charged days; 120 from
	// 5 January to 15 March is 69.
	if whole.HireMinor != Minor(80*250*36+120*250*69) {
		t.Fatalf("hire %s, want %s", whole.HireMinor, Minor(80*250*36+120*250*69))
	}
}

func TestABillForEverySiteCoversAllOfThem(t *testing.T) {
	r := fixture(t)
	issue(t, r, "PROP-3M", "SITE-A", 10, "2026-03-01")
	issue(t, r, "PROP-3M", "SITE-B", 20, "2026-03-01")

	all := bill(t, r, "", "2026-03-01", "2026-03-31", "2026-03-31", false)
	if all.StillOut != 30 {
		t.Fatalf("stillOut %d across every site, want 30", all.StillOut)
	}
	a := bill(t, r, "SITE-A", "2026-03-01", "2026-03-31", "2026-03-31", false)
	b := bill(t, r, "SITE-B", "2026-03-01", "2026-03-31", "2026-03-31", false)
	if a.HireMinor+b.HireMinor != all.HireMinor {
		t.Fatalf("site A %s plus site B %s does not equal every site %s", a.HireMinor, b.HireMinor, all.HireMinor)
	}
}
