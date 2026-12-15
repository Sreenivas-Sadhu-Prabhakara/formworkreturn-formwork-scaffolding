package rental

import (
	"strings"
	"testing"
)

// fixture builds a register with two items and two sites and nothing on the
// ledger. The terms are deliberately set on one item and left empty on the
// other, so the unpriced-penalty path is exercised everywhere.
func fixture(t *testing.T) *Register {
	t.Helper()
	r := New()
	if _, err := r.PutItem(Item{
		Code: "PROP-3M", Name: "Adjustable steel prop, 3 m", Unit: "no.",
		RateMinor: 250, RateUnit: PerDay, OwnedQty: 500,
		Shortage: Term{RateMinor: 120000, Clause: "clause 7(b), hire agreement dated 2026-04-01"},
		Damage:   Term{RateMinor: 30000, Clause: "clause 8(a), hire agreement dated 2026-04-01"},
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := r.PutItem(Item{
		Code: "PLY-12MM", Name: "Shuttering plywood, 12 mm", Unit: "sheet",
		RateMinor: 1500, RateUnit: PerMonth, OwnedQty: 200,
		// No shortage and no damage term: nothing has been agreed.
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := r.PutSite(Site{Code: "SITE-A", Name: "Whitefield tower B", Contractor: "Kumar Constructions"}); err != nil {
		t.Fatal(err)
	}
	if _, err := r.PutSite(Site{Code: "SITE-B", Name: "Hosur Road warehouse", Contractor: "Kumar Constructions"}); err != nil {
		t.Fatal(err)
	}
	return r
}

func issue(t *testing.T, r *Register, item, site string, qty int, on string) Movement {
	t.Helper()
	m, err := r.Append(Movement{
		Kind: KindIssue, ItemCode: item, SiteCode: site, Qty: qty,
		OnDate: MustParseDate(on), Challan: "CH/" + on,
	}, MustParseDate("2030-01-01"))
	if err != nil {
		t.Fatalf("issue %d %s to %s on %s: %v", qty, item, site, on, err)
	}
	return m
}

func ret(t *testing.T, r *Register, item, site string, qty, damaged int, on string) Movement {
	t.Helper()
	m, err := r.Append(Movement{
		Kind: KindReturn, ItemCode: item, SiteCode: site, Qty: qty, DamagedQty: damaged,
		OnDate: MustParseDate(on),
	}, MustParseDate("2030-01-01"))
	if err != nil {
		t.Fatalf("return %d+%d %s from %s on %s: %v", qty, damaged, item, site, on, err)
	}
	return m
}

func balanceOf(t *testing.T, r *Register, item, site, asOf string) Balance {
	t.Helper()
	ledger, err := r.Replay(MustParseDate(asOf))
	if err != nil {
		t.Fatalf("replay as of %s: %v", asOf, err)
	}
	for _, b := range ledger.Balances {
		if b.ItemCode == item && b.SiteCode == site {
			return b
		}
	}
	return Balance{ItemCode: item, SiteCode: site}
}

// ---------------------------------------------------------------------------
// Quantities reconcile at all times
// ---------------------------------------------------------------------------

func TestIssuedEqualsReturnedPlusDamagedPlusOutstanding(t *testing.T) {
	r := fixture(t)
	issue(t, r, "PROP-3M", "SITE-A", 100, "2026-03-01")
	ret(t, r, "PROP-3M", "SITE-A", 40, 0, "2026-03-10")
	ret(t, r, "PROP-3M", "SITE-A", 20, 5, "2026-03-20")

	b := balanceOf(t, r, "PROP-3M", "SITE-A", "2026-03-31")
	if b.Issued != 100 || b.ReturnedServiceable != 60 || b.ReturnedDamaged != 5 || b.Outstanding != 35 {
		t.Fatalf("got issued %d, returned %d, damaged %d, outstanding %d; want 100/60/5/35",
			b.Issued, b.ReturnedServiceable, b.ReturnedDamaged, b.Outstanding)
	}
	if !b.Reconciles() {
		t.Fatal("the balance does not reconcile")
	}
}

func TestThePartialReturnLeavesTheRestOutstandingNotReturned(t *testing.T) {
	r := fixture(t)
	issue(t, r, "PROP-3M", "SITE-A", 100, "2026-03-01")
	ret(t, r, "PROP-3M", "SITE-A", 40, 0, "2026-03-10")

	rows, err := r.Outstanding(MustParseDate("2026-03-15"))
	if err != nil {
		t.Fatal(err)
	}
	total := 0
	for _, row := range rows {
		total += row.Qty
	}
	if total != 60 {
		t.Fatalf("the board shows %d outstanding, want 60", total)
	}
	if len(rows) != 1 || rows[0].IssuedOn.String() != "2026-03-01" {
		t.Fatalf("the outstanding row must still carry the original issue date, got %+v", rows)
	}
	// 15 days out, charged under the default convention from the issue day up
	// to and including today.
	if rows[0].DaysOut != 14 || rows[0].DaysCharged != 15 {
		t.Fatalf("got %d calendar days out and %d charged, want 14 and 15", rows[0].DaysOut, rows[0].DaysCharged)
	}
}

func TestAnIssueWithNoReturnReadsAsOutstandingForever(t *testing.T) {
	r := fixture(t)
	issue(t, r, "PROP-3M", "SITE-A", 12, "2026-01-05")

	for _, asOf := range []string{"2026-01-05", "2026-06-05", "2029-01-05"} {
		rows, err := r.Outstanding(MustParseDate(asOf))
		if err != nil {
			t.Fatal(err)
		}
		if len(rows) != 1 || rows[0].Qty != 12 {
			t.Fatalf("as of %s the board shows %+v; material with no return recorded must never stop reading as outstanding", asOf, rows)
		}
	}
	b := balanceOf(t, r, "PROP-3M", "SITE-A", "2029-01-05")
	if b.ReturnedServiceable != 0 || b.Outstanding != 12 {
		t.Fatalf("got returned %d and outstanding %d; want 0 and 12", b.ReturnedServiceable, b.Outstanding)
	}
}

func TestAReturnLargerThanWhatIsOutIsRefused(t *testing.T) {
	r := fixture(t)
	issue(t, r, "PROP-3M", "SITE-A", 50, "2026-03-01")
	before := len(r.Movements)

	_, err := r.Append(Movement{
		Kind: KindReturn, ItemCode: "PROP-3M", SiteCode: "SITE-A", Qty: 60,
		OnDate: MustParseDate("2026-03-10"),
	}, MustParseDate("2030-01-01"))
	if err == nil {
		t.Fatal("a return of 60 against 50 outstanding was accepted; it must be refused")
	}
	if !strings.Contains(err.Error(), "50") || !strings.Contains(err.Error(), "60") {
		t.Errorf("the refusal must name both quantities, got: %v", err)
	}
	if len(r.Movements) != before {
		t.Fatal("a refused entry was still appended; nothing may be half-applied")
	}

	// Serviceable plus damaged is what counts against the outstanding, not
	// either one on its own.
	if _, err := r.Append(Movement{
		Kind: KindReturn, ItemCode: "PROP-3M", SiteCode: "SITE-A", Qty: 45, DamagedQty: 10,
		OnDate: MustParseDate("2026-03-10"),
	}, MustParseDate("2030-01-01")); err == nil {
		t.Fatal("45 serviceable plus 10 damaged against 50 outstanding was accepted")
	}
}

func TestAReturnFromASiteWithNothingOutSaysSoPlainly(t *testing.T) {
	r := fixture(t)
	issue(t, r, "PROP-3M", "SITE-A", 50, "2026-03-01")
	_, err := r.Append(Movement{
		Kind: KindReturn, ItemCode: "PROP-3M", SiteCode: "SITE-B", Qty: 1,
		OnDate: MustParseDate("2026-03-10"),
	}, MustParseDate("2030-01-01"))
	if err == nil || !strings.Contains(err.Error(), "nothing is outstanding") {
		t.Fatalf("a return from the wrong site must be refused with the reason, got: %v", err)
	}
}

func TestAReturnBeforeTheIssueIsRefused(t *testing.T) {
	r := fixture(t)
	issue(t, r, "PROP-3M", "SITE-A", 50, "2026-03-10")
	if _, err := r.Append(Movement{
		Kind: KindReturn, ItemCode: "PROP-3M", SiteCode: "SITE-A", Qty: 10,
		OnDate: MustParseDate("2026-03-01"),
	}, MustParseDate("2030-01-01")); err == nil {
		t.Fatal("a return dated before the issue was accepted; on that date nothing was out")
	}
}

// ---------------------------------------------------------------------------
// Damaged stock never re-enters serviceable inventory
// ---------------------------------------------------------------------------

func TestDamagedMaterialLeavesServiceableStockAndStaysOut(t *testing.T) {
	r := fixture(t)
	issue(t, r, "PROP-3M", "SITE-A", 100, "2026-03-01")
	ret(t, r, "PROP-3M", "SITE-A", 70, 30, "2026-03-20")

	stock, err := r.StockAt(MustParseDate("2026-03-31"))
	if err != nil {
		t.Fatal(err)
	}
	var props Stock
	for _, s := range stock {
		if s.ItemCode == "PROP-3M" {
			props = s
		}
	}
	if props.Out != 0 {
		t.Fatalf("%d still out, want nought: everything came back", props.Out)
	}
	if props.Damaged != 30 {
		t.Fatalf("%d damaged, want 30", props.Damaged)
	}
	// 500 owned, nothing out, 30 damaged: 470 serviceable, NOT 500.
	if !props.ServiceableKnown || props.Serviceable != 470 {
		t.Fatalf("%d serviceable (known %v), want 470: damaged material must not be counted back into serviceable stock",
			props.Serviceable, props.ServiceableKnown)
	}
}

func TestServiceableStockIsNotAConfidentNoughtWhenNobodyRecordedTheFleet(t *testing.T) {
	r := New()
	if _, err := r.PutItem(Item{Code: "SPAN", Name: "Span", Unit: "no.", RateMinor: 100, RateUnit: PerDay}); err != nil {
		t.Fatal(err)
	}
	stock, err := r.StockAt(Today())
	if err != nil {
		t.Fatal(err)
	}
	if stock[0].ServiceableKnown {
		t.Fatal("with no owned quantity recorded, serviceable stock must report itself unknown rather than nought")
	}
}

func TestMoreOutThanOwnedIsSurfacedNotClamped(t *testing.T) {
	r := fixture(t)
	issue(t, r, "PROP-3M", "SITE-A", 400, "2026-03-01")
	issue(t, r, "PROP-3M", "SITE-B", 150, "2026-03-02") // 550 out of 500 owned
	stock, err := r.StockAt(MustParseDate("2026-03-05"))
	if err != nil {
		t.Fatal(err)
	}
	for _, s := range stock {
		if s.ItemCode != "PROP-3M" {
			continue
		}
		if !s.OverIssued || s.Serviceable != -50 {
			t.Fatalf("got serviceable %d, overIssued %v; more out than owned must be reported, not hidden", s.Serviceable, s.OverIssued)
		}
	}
}

// ---------------------------------------------------------------------------
// Transfers between sites
// ---------------------------------------------------------------------------

func TestATransferMovesTheBalanceAndKeepsTheHireRunning(t *testing.T) {
	r := fixture(t)
	issue(t, r, "PROP-3M", "SITE-A", 60, "2026-03-01")
	if _, err := r.Append(Movement{
		Kind: KindTransfer, ItemCode: "PROP-3M", SiteCode: "SITE-A", ToSite: "SITE-B", Qty: 25,
		OnDate: MustParseDate("2026-03-11"),
	}, MustParseDate("2030-01-01")); err != nil {
		t.Fatal(err)
	}

	a := balanceOf(t, r, "PROP-3M", "SITE-A", "2026-03-20")
	b := balanceOf(t, r, "PROP-3M", "SITE-B", "2026-03-20")
	if a.Outstanding != 35 || a.TransferredOut != 25 || !a.Reconciles() {
		t.Fatalf("site A: outstanding %d, transferred out %d, reconciles %v", a.Outstanding, a.TransferredOut, a.Reconciles())
	}
	if b.Outstanding != 25 || b.TransferredIn != 25 || b.Issued != 0 || !b.Reconciles() {
		t.Fatalf("site B: outstanding %d, transferred in %d, issued %d, reconciles %v", b.Outstanding, b.TransferredIn, b.Issued, b.Reconciles())
	}

	// The material at site B is still out since the ORIGINAL issue date: a
	// transfer moves material, it does not restart the hire.
	rows, err := r.Outstanding(MustParseDate("2026-03-20"))
	if err != nil {
		t.Fatal(err)
	}
	for _, row := range rows {
		if row.IssuedOn.String() != "2026-03-01" {
			t.Fatalf("site %s reads as out since %s; a transfer must not reset the issue date", row.SiteCode, row.IssuedOn)
		}
	}
}

func TestATransferDayIsChargedOnceAtTheDestination(t *testing.T) {
	r := fixture(t)
	issue(t, r, "PROP-3M", "SITE-A", 10, "2026-03-01")
	if _, err := r.Append(Movement{
		Kind: KindTransfer, ItemCode: "PROP-3M", SiteCode: "SITE-A", ToSite: "SITE-B", Qty: 10,
		OnDate: MustParseDate("2026-03-11"),
	}, MustParseDate("2030-01-01")); err != nil {
		t.Fatal(err)
	}
	ret(t, r, "PROP-3M", "SITE-B", 10, 0, "2026-03-21")

	ledger, err := r.Replay(MustParseDate("2026-03-31"))
	if err != nil {
		t.Fatal(err)
	}
	days := map[string]int{}
	for _, seg := range ledger.Segments {
		charge, err := HireCharge(seg, MustParseDate("2026-03-31"), r.Convention)
		if err != nil {
			t.Fatal(err)
		}
		days[seg.SiteCode] += charge.Days
	}
	// 1 to 21 March with the return day uncharged is 20 days, split 10 and 10:
	// the 11th is charged at site B and not at site A.
	if days["SITE-A"] != 10 || days["SITE-B"] != 10 {
		t.Fatalf("site A %d days, site B %d days; want 10 and 10, with the transfer day charged once", days["SITE-A"], days["SITE-B"])
	}
}

func TestATransferOfMaterialThatIsNotThereIsRefused(t *testing.T) {
	r := fixture(t)
	issue(t, r, "PROP-3M", "SITE-A", 10, "2026-03-01")
	if _, err := r.Append(Movement{
		Kind: KindTransfer, ItemCode: "PROP-3M", SiteCode: "SITE-A", ToSite: "SITE-B", Qty: 11,
		OnDate: MustParseDate("2026-03-11"),
	}, MustParseDate("2030-01-01")); err == nil {
		t.Fatal("transferring 11 of 10 was accepted")
	}
	if _, err := r.Append(Movement{
		Kind: KindTransfer, ItemCode: "PROP-3M", SiteCode: "SITE-A", ToSite: "SITE-A", Qty: 5,
		OnDate: MustParseDate("2026-03-11"),
	}, MustParseDate("2030-01-01")); err == nil {
		t.Fatal("a transfer to the same site was accepted")
	}
}

// ---------------------------------------------------------------------------
// FIFO
// ---------------------------------------------------------------------------

func TestAReturnClearsTheOldestIssueFirst(t *testing.T) {
	r := fixture(t)
	issue(t, r, "PROP-3M", "SITE-A", 10, "2026-03-01")
	issue(t, r, "PROP-3M", "SITE-A", 10, "2026-03-11")
	ret(t, r, "PROP-3M", "SITE-A", 10, 0, "2026-03-21")

	rows, err := r.Outstanding(MustParseDate("2026-03-31"))
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 1 || rows[0].IssuedOn.String() != "2026-03-11" {
		t.Fatalf("after clearing the oldest lot, what is left must be the 11 March one, got %+v", rows)
	}
	// And the days charged for the returned lot run from 1 March, not 11 March.
	ledger, err := r.Replay(MustParseDate("2026-03-31"))
	if err != nil {
		t.Fatal(err)
	}
	for _, seg := range ledger.Segments {
		if seg.End != EndReturned {
			continue
		}
		charge, err := HireCharge(seg, MustParseDate("2026-03-31"), r.Convention)
		if err != nil {
			t.Fatal(err)
		}
		if charge.Days != 20 {
			t.Fatalf("the returned lot was charged %d days, want 20 (1 to 21 March, the return day uncharged)", charge.Days)
		}
	}
}

func TestOneReturnSplitsAcrossTwoIssueLots(t *testing.T) {
	r := fixture(t)
	issue(t, r, "PROP-3M", "SITE-A", 10, "2026-03-01")
	issue(t, r, "PROP-3M", "SITE-A", 10, "2026-03-11")
	ret(t, r, "PROP-3M", "SITE-A", 15, 0, "2026-03-21")

	ledger, err := r.Replay(MustParseDate("2026-03-31"))
	if err != nil {
		t.Fatal(err)
	}
	closed := map[int]int{} // qty -> charged days
	for _, seg := range ledger.Segments {
		if seg.End != EndReturned {
			continue
		}
		charge, err := HireCharge(seg, MustParseDate("2026-03-31"), r.Convention)
		if err != nil {
			t.Fatal(err)
		}
		closed[seg.Qty] = charge.Days
	}
	if closed[10] != 20 || closed[5] != 10 {
		t.Fatalf("got %v; want the whole 1 March lot at 20 days and five of the 11 March lot at 10 days", closed)
	}
}

// ---------------------------------------------------------------------------
// Append-only and corrections
// ---------------------------------------------------------------------------

func TestTheRegisterHasNoEditAndNoDeletePath(t *testing.T) {
	r := fixture(t)
	m := issue(t, r, "PROP-3M", "SITE-A", 10, "2026-03-01")

	// The catalogue refuses to drop an item or a site the ledger references,
	// which is the only route that could orphan an entry.
	if err := r.RemoveItem("PROP-3M"); err == nil {
		t.Error("an item on the ledger was removed from the catalogue")
	}
	if err := r.RemoveSite("SITE-A"); err == nil {
		t.Error("a site on the ledger was removed from the catalogue")
	}
	if _, ok := r.Find(m.ID); !ok {
		t.Fatal("the entry vanished")
	}
	if len(r.Movements) != 1 {
		t.Fatalf("%d entries on the ledger, want 1", len(r.Movements))
	}
}

func TestACorrectionIsANewEntryThatSupersedesTheOld(t *testing.T) {
	r := fixture(t)
	wrong := issue(t, r, "PROP-3M", "SITE-A", 100, "2026-03-01") // should have been 10

	fixed, err := r.Append(Movement{
		Kind: KindIssue, ItemCode: "PROP-3M", SiteCode: "SITE-A", Qty: 10,
		OnDate: MustParseDate("2026-03-01"), Supersedes: wrong.ID,
		Reason: "the challan says 10, the entry said 100",
	}, MustParseDate("2030-01-01"))
	if err != nil {
		t.Fatal(err)
	}

	// Both entries are still in the file.
	if len(r.Movements) != 2 {
		t.Fatalf("%d entries, want 2: a correction adds, it does not replace", len(r.Movements))
	}
	if r.SupersededIDs()[wrong.ID] != fixed.ID {
		t.Fatal("the original is not marked as superseded by the correction")
	}
	// Only the correction counts.
	b := balanceOf(t, r, "PROP-3M", "SITE-A", "2026-03-05")
	if b.Issued != 10 || b.Outstanding != 10 {
		t.Fatalf("issued %d, outstanding %d; want 10 and 10", b.Issued, b.Outstanding)
	}
}

func TestACorrectionNeedsAReasonAndAValidTarget(t *testing.T) {
	r := fixture(t)
	m := issue(t, r, "PROP-3M", "SITE-A", 100, "2026-03-01")

	if _, err := r.Append(Movement{
		Kind: KindIssue, ItemCode: "PROP-3M", SiteCode: "SITE-A", Qty: 10,
		OnDate: MustParseDate("2026-03-01"), Supersedes: m.ID,
	}, MustParseDate("2030-01-01")); err == nil {
		t.Error("a correction with no reason was accepted")
	}
	if _, err := r.Append(Movement{
		Kind: KindIssue, ItemCode: "PROP-3M", SiteCode: "SITE-A", Qty: 10,
		OnDate: MustParseDate("2026-03-01"), Supersedes: "M-9999", Reason: "x",
	}, MustParseDate("2030-01-01")); err == nil {
		t.Error("a correction of an entry that does not exist was accepted")
	}
	if _, err := r.Append(Movement{
		Kind: KindReturn, ItemCode: "PROP-3M", SiteCode: "SITE-A", Qty: 10,
		OnDate: MustParseDate("2026-03-02"), Supersedes: m.ID, Reason: "x",
	}, MustParseDate("2030-01-01")); err == nil {
		t.Error("a return was accepted as the correction of an issue")
	}

	// One correction, then a second against the same original: refused, so a
	// ledger can never have two live replacements for one entry.
	if _, err := r.Append(Movement{
		Kind: KindIssue, ItemCode: "PROP-3M", SiteCode: "SITE-A", Qty: 10,
		OnDate: MustParseDate("2026-03-01"), Supersedes: m.ID, Reason: "first correction",
	}, MustParseDate("2030-01-01")); err != nil {
		t.Fatal(err)
	}
	if _, err := r.Append(Movement{
		Kind: KindIssue, ItemCode: "PROP-3M", SiteCode: "SITE-A", Qty: 20,
		OnDate: MustParseDate("2026-03-01"), Supersedes: m.ID, Reason: "second correction",
	}, MustParseDate("2030-01-01")); err == nil {
		t.Error("two corrections of the same entry were both accepted")
	}
}

func TestACorrectionThatWouldBreakTheBalanceIsRefused(t *testing.T) {
	r := fixture(t)
	big := issue(t, r, "PROP-3M", "SITE-A", 100, "2026-03-01")
	ret(t, r, "PROP-3M", "SITE-A", 80, 0, "2026-03-10")

	// Correcting the issue down to 50 would leave 80 returned against 50
	// issued. The whole ledger is replayed before the correction is kept, so
	// it is refused.
	if _, err := r.Append(Movement{
		Kind: KindIssue, ItemCode: "PROP-3M", SiteCode: "SITE-A", Qty: 50,
		OnDate: MustParseDate("2026-03-01"), Supersedes: big.ID, Reason: "wrong quantity",
	}, MustParseDate("2030-01-01")); err == nil {
		t.Fatal("a correction that would make the register not reconcile was accepted")
	}
	b := balanceOf(t, r, "PROP-3M", "SITE-A", "2026-03-31")
	if b.Issued != 100 || b.Outstanding != 20 {
		t.Fatalf("the refused correction changed the register: issued %d, outstanding %d", b.Issued, b.Outstanding)
	}
}

func TestACancellationRemovesAnEntryFromTheReplayWithoutDeletingIt(t *testing.T) {
	r := fixture(t)
	issue(t, r, "PROP-3M", "SITE-A", 10, "2026-03-01")
	twice := issue(t, r, "PROP-3M", "SITE-A", 10, "2026-03-01") // entered twice

	if _, err := r.Append(Movement{
		Kind: KindCancel, Supersedes: twice.ID, Reason: "the same challan was entered twice",
		OnDate: MustParseDate("2026-03-02"),
	}, MustParseDate("2030-01-01")); err != nil {
		t.Fatal(err)
	}
	if len(r.Movements) != 3 {
		t.Fatalf("%d entries, want 3: a cancellation is an entry of its own", len(r.Movements))
	}
	b := balanceOf(t, r, "PROP-3M", "SITE-A", "2026-03-05")
	if b.Issued != 10 {
		t.Fatalf("issued %d, want 10", b.Issued)
	}
	if _, err := r.Append(Movement{Kind: KindCancel, Reason: "no target", OnDate: MustParseDate("2026-03-02")},
		MustParseDate("2030-01-01")); err == nil {
		t.Error("a cancellation with no target was accepted")
	}
}

// ---------------------------------------------------------------------------
// Validation at the boundary
// ---------------------------------------------------------------------------

func TestAnEntryAgainstAnUnknownItemOrSiteIsRefusedLoudly(t *testing.T) {
	r := fixture(t)
	_, err := r.Append(Movement{
		Kind: KindIssue, ItemCode: "— not allocated —", SiteCode: "SITE-A", Qty: 1,
		OnDate: MustParseDate("2026-03-01"),
	}, MustParseDate("2030-01-01"))
	if err == nil {
		t.Fatal("an issue against an item that is not in the catalogue was accepted; a dropdown's placeholder label must never become a stored code")
	}
	if !strings.Contains(err.Error(), "catalogue") {
		t.Errorf("the refusal should point at the catalogue, got %v", err)
	}
	if _, err := r.Append(Movement{
		Kind: KindIssue, ItemCode: "PROP-3M", SiteCode: "Every site", Qty: 1,
		OnDate: MustParseDate("2026-03-01"),
	}, MustParseDate("2030-01-01")); err == nil {
		t.Fatal("an issue against a site that is not in the catalogue was accepted")
	}
}

func TestAnEntryCannotBeDatedInTheFuture(t *testing.T) {
	r := fixture(t)
	if _, err := r.Append(Movement{
		Kind: KindIssue, ItemCode: "PROP-3M", SiteCode: "SITE-A", Qty: 1,
		OnDate: MustParseDate("2026-03-02"),
	}, MustParseDate("2026-03-01")); err == nil {
		t.Fatal("an issue dated tomorrow was accepted")
	}
	// But a movement dated yesterday is fine: the dealer is recording
	// yesterday's gate pass today, and the two dates are stored separately.
	m, err := r.Append(Movement{
		Kind: KindIssue, ItemCode: "PROP-3M", SiteCode: "SITE-A", Qty: 1,
		OnDate: MustParseDate("2026-02-28"),
	}, MustParseDate("2026-03-01"))
	if err != nil {
		t.Fatal(err)
	}
	if m.OnDate.String() != "2026-02-28" {
		t.Fatalf("the asserted date was changed to %s", m.OnDate)
	}
	if m.RecordedAt.IsZero() {
		t.Fatal("the recording time was not set; the asserted date and the recording time are separate fields")
	}
}

func TestAnEntryWithNoDateIsRefusedRatherThanDatedToday(t *testing.T) {
	r := fixture(t)
	if _, err := r.Append(Movement{
		Kind: KindIssue, ItemCode: "PROP-3M", SiteCode: "SITE-A", Qty: 1,
	}, MustParseDate("2026-03-01")); err == nil {
		t.Fatal("an issue with no date was accepted and silently dated today")
	}
}

func TestQuantityAndPhotoValidation(t *testing.T) {
	r := fixture(t)
	bad := []Movement{
		{Kind: KindIssue, ItemCode: "PROP-3M", SiteCode: "SITE-A", Qty: 0, OnDate: MustParseDate("2026-03-01")},
		{Kind: KindIssue, ItemCode: "PROP-3M", SiteCode: "SITE-A", Qty: -5, OnDate: MustParseDate("2026-03-01")},
		{Kind: KindIssue, ItemCode: "PROP-3M", SiteCode: "SITE-A", Qty: MaxQty + 1, OnDate: MustParseDate("2026-03-01")},
		{Kind: KindIssue, ItemCode: "PROP-3M", SiteCode: "SITE-A", Qty: 1, DamagedQty: 1, OnDate: MustParseDate("2026-03-01")},
		{Kind: KindIssue, ItemCode: "PROP-3M", SiteCode: "SITE-A", Qty: 1, OnDate: MustParseDate("2026-03-01"), Photos: []string{"../../etc/passwd"}},
		{Kind: KindReturn, ItemCode: "PROP-3M", SiteCode: "SITE-A", Qty: 0, DamagedQty: 0, OnDate: MustParseDate("2026-03-01")},
		{Kind: "scrap", ItemCode: "PROP-3M", SiteCode: "SITE-A", Qty: 1, OnDate: MustParseDate("2026-03-01")},
	}
	for i, m := range bad {
		if _, err := r.Append(m, MustParseDate("2030-01-01")); err == nil {
			t.Errorf("case %d (%s qty %d damaged %d) was accepted", i, m.Kind, m.Qty, m.DamagedQty)
		}
	}
}

func TestAnIssueFreezesTheTermsAsTheyStoodThatDay(t *testing.T) {
	r := fixture(t)
	m := issue(t, r, "PROP-3M", "SITE-A", 10, "2026-03-01")
	if m.RateMinor != 250 || m.RateUnit != PerDay {
		t.Fatalf("the issue did not take the catalogue rate, got %s per %s", m.RateMinor, m.RateUnit)
	}
	if m.Shortage.RateMinor != 120000 {
		t.Fatal("the issue did not take the catalogue's shortage term")
	}

	// Raise the rate today. The March issue keeps the March rate.
	item, _ := r.Item("PROP-3M")
	item.RateMinor = 400
	item.Shortage = Term{RateMinor: 200000, Clause: "clause 7(b) as revised 2026-04-01"}
	if _, err := r.PutItem(item); err != nil {
		t.Fatal(err)
	}
	stored, _ := r.Find(m.ID)
	if stored.RateMinor != 250 || stored.Shortage.RateMinor != 120000 {
		t.Fatalf("changing the catalogue repriced a past issue: rate %s, shortage %s", stored.RateMinor, stored.Shortage.RateMinor)
	}
	// And a new issue takes the new terms.
	fresh := issue(t, r, "PROP-3M", "SITE-A", 5, "2026-05-01")
	if fresh.RateMinor != 400 || fresh.Shortage.RateMinor != 200000 {
		t.Fatalf("a new issue did not take the revised terms: rate %s, shortage %s", fresh.RateMinor, fresh.Shortage.RateMinor)
	}
}

func TestATermNeedsItsClause(t *testing.T) {
	r := fixture(t)
	_, err := r.PutItem(Item{
		Code: "JACK", Name: "Base jack", Unit: "no.", RateMinor: 100, RateUnit: PerDay,
		Shortage: Term{RateMinor: 50000}, // a rate with nothing behind it
	})
	if err == nil {
		t.Fatal("a shortage rate with no clause was accepted; every penalty this tool computes has to show the term it came from")
	}
}

func TestReplayAsOfAnEarlierDateGivesThatDaysPicture(t *testing.T) {
	r := fixture(t)
	issue(t, r, "PROP-3M", "SITE-A", 100, "2026-03-01")
	ret(t, r, "PROP-3M", "SITE-A", 100, 0, "2026-03-20")

	before := balanceOf(t, r, "PROP-3M", "SITE-A", "2026-03-10")
	if before.Outstanding != 100 || before.ReturnedServiceable != 0 {
		t.Fatalf("as of 10 March: outstanding %d, returned %d; want 100 and 0", before.Outstanding, before.ReturnedServiceable)
	}
	after := balanceOf(t, r, "PROP-3M", "SITE-A", "2026-03-25")
	if after.Outstanding != 0 || after.ReturnedServiceable != 100 {
		t.Fatalf("as of 25 March: outstanding %d, returned %d; want 0 and 100", after.Outstanding, after.ReturnedServiceable)
	}
	// Before anything happened at all.
	empty := balanceOf(t, r, "PROP-3M", "SITE-A", "2026-01-01")
	if empty.Issued != 0 || empty.Outstanding != 0 {
		t.Fatalf("as of 1 January, before the issue: %+v", empty)
	}
}
