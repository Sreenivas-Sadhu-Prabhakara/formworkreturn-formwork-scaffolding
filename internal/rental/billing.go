package rental

import (
	"errors"
	"fmt"
	"math"
	"sort"
	"strings"
)

// ---------------------------------------------------------------------------
// The hire charge
// ---------------------------------------------------------------------------
//
// This is the arithmetic both parties argue about, so every number it produces
// carries its own derivation: the first and last charged day, the raw calendar
// span, whether the minimum hire lifted it, the rate, the divisor, and one
// sentence of English saying how the amount was reached.

// Charge is the hire due on one spell of one segment, with its derivation.
type Charge struct {
	// ChargeFrom and ChargeTo are the first and last CHARGED days, after the
	// issue-day and return-day rules have been applied. ChargeTo before
	// ChargeFrom means the spell charged no days of its own and the minimum
	// hire is what is being billed.
	ChargeFrom Date `json:"chargeFrom"`
	ChargeTo   Date `json:"chargeTo"`

	// SpanDays is the charged days the spell actually ran, before the minimum
	// hire. Days is what is billed. FloorDays is the difference.
	SpanDays  int `json:"spanDays"`
	Days      int `json:"days"`
	FloorDays int `json:"floorDays"`

	Qty       int      `json:"qty"`
	RateMinor Minor    `json:"rateMinor"`
	RateUnit  RateUnit `json:"rateUnit"`

	// WholeMonths and ResidualDays are filled on a calendar-month basis only.
	WholeMonths  int `json:"wholeMonths"`
	ResidualDays int `json:"residualDays"`

	AmountMinor Minor  `json:"amountMinor"`
	Basis       string `json:"basis"`
}

// ErrTooLarge is returned rather than an overflowed amount.
var ErrTooLarge = errors.New("this line is larger than the tool can compute; check the quantity, the rate and the dates")

func mulChecked(a, b int64) (int64, error) {
	if a == 0 || b == 0 {
		return 0, nil
	}
	out := a * b
	if out/b != a || (a == -1 && b == math.MinInt64) || (b == -1 && a == math.MinInt64) {
		return 0, ErrTooLarge
	}
	return out, nil
}

// chargedWindow applies the day-counting convention to one segment and returns
// the first and last charged day.
//
//   - A spell that began as an issue starts on the issue day when the dealer
//     charges the issue day, and the day after when they do not.
//   - A spell that began as a transfer in starts on the transfer day: the
//     transfer day is charged ONCE, at the destination, whatever the
//     issue-day and return-day settings are.
//   - A spell closed by a return ends on the return day when the dealer
//     charges the return day, and the day before when they do not.
//   - A spell closed by a transfer out already ends the day before the
//     transfer, for the same reason.
//   - A spell still open ends on the date being asked about: the material is
//     out today, so today is charged.
func chargedWindow(seg Segment, asOf Date, conv DayConvention) (from, to Date) {
	from = seg.From
	if seg.Start == StartIssue && !conv.ChargeIssueDay {
		from = from.AddDays(1)
	}
	switch seg.End {
	case EndOpen:
		to = asOf
	case EndTransferOut:
		to = seg.To
	default: // returned, serviceable or damaged
		to = seg.To
		if !conv.ChargeReturnDay {
			to = to.AddDays(-1)
		}
	}
	return from, to
}

// HireCharge prices the whole of one spell, used for the outstanding board.
func HireCharge(seg Segment, asOf Date, conv DayConvention) (Charge, error) {
	return HireChargeIn(seg, Date{}, Date{}, asOf, conv)
}

// HireChargeIn prices the part of one spell that falls inside a billing window.
// A zero window means the whole spell.
//
// The minimum hire is applied in the window that contains the END of the
// spell, and nowhere else, because the length of a spell is only known once it
// has ended. Billing a hire month by month therefore adds up to exactly the
// same money as billing it once at the end.
func HireChargeIn(seg Segment, windowFrom, windowTo, asOf Date, conv DayConvention) (Charge, error) {
	conv = conv.Normalise()
	chargeFrom, chargeTo := chargedWindow(seg, asOf, conv)

	out := Charge{
		ChargeFrom: chargeFrom, ChargeTo: chargeTo,
		Qty: seg.Qty, RateMinor: seg.RateMinor, RateUnit: seg.RateUnit,
	}
	out.SpanDays = chargeFrom.DaysUntil(chargeTo) + 1
	if out.SpanDays < 0 {
		out.SpanDays = 0
	}

	// Clip to the billing window.
	billFrom, billTo := chargeFrom, chargeTo
	if !windowFrom.Zero() && windowFrom.After(billFrom) {
		billFrom = windowFrom
	}
	if !windowTo.Zero() && billTo.After(windowTo) {
		billTo = windowTo
	}
	days := billFrom.DaysUntil(billTo) + 1
	if days < 0 {
		days = 0
	}
	out.ChargeFrom, out.ChargeTo = billFrom, billTo

	// The minimum hire tops up the window holding the end of the spell.
	if out.SpanDays < conv.MinimumDays {
		anchor := chargeTo
		if out.SpanDays == 0 {
			anchor = chargeFrom
		}
		if seg.End == EndOpen {
			anchor = asOf
		}
		inWindow := (windowFrom.Zero() || !anchor.Before(windowFrom)) &&
			(windowTo.Zero() || !anchor.After(windowTo))
		if inWindow {
			out.FloorDays = conv.MinimumDays - out.SpanDays
			days += out.FloorDays
		}
	}
	out.Days = days
	if days == 0 {
		out.Basis = "no charged day of this hire falls in the billing window"
		return out, nil
	}

	// One division, at the end of the line, rounded half up away from zero.
	// Never one division per day added together: that is how twelve monthly
	// bills stop matching a year.
	qtyRate, err := mulChecked(int64(seg.Qty), int64(seg.RateMinor))
	if err != nil {
		return Charge{}, err
	}

	switch seg.RateUnit {
	case PerDay:
		amount, err := mulChecked(qtyRate, int64(days))
		if err != nil {
			return Charge{}, err
		}
		out.AmountMinor = Minor(amount)
		out.Basis = fmt.Sprintf("%d x %s a day x %d day%s", seg.Qty, seg.RateMinor, days, plural(days, "", "s"))

	case PerWeek:
		num, err := mulChecked(qtyRate, int64(days))
		if err != nil {
			return Charge{}, err
		}
		rounded, err := DivRoundHalfUp(num, WeekDays)
		if err != nil {
			return Charge{}, err
		}
		out.AmountMinor = Minor(rounded)
		out.Basis = fmt.Sprintf("%d x %s a week x %d day%s / %d", seg.Qty, seg.RateMinor, days, plural(days, "", "s"), WeekDays)

	case PerMonth:
		if conv.MonthBasis == MonthBasisCalendar {
			return calendarMonthCharge(out, qtyRate, billFrom, billTo, days, seg)
		}
		num, err := mulChecked(qtyRate, int64(days))
		if err != nil {
			return Charge{}, err
		}
		rounded, err := DivRoundHalfUp(num, 30)
		if err != nil {
			return Charge{}, err
		}
		out.AmountMinor = Minor(rounded)
		out.Basis = fmt.Sprintf("%d x %s a month x %d day%s / 30 (a month is 30 days)", seg.Qty, seg.RateMinor, days, plural(days, "", "s"))

	default:
		return Charge{}, fmt.Errorf("item %s was issued with no rate unit, so this tool cannot price it; correct the issue entry", seg.ItemCode)
	}
	return out, nil
}

// calendarMonthCharge prices a per-month rate on the calendar basis: one whole
// monthly rate for each whole calendar month from the first charged day, and
// the remainder pro-rated over the length of the month the remainder starts
// in — 29 days in a leap February, 31 in March.
func calendarMonthCharge(out Charge, qtyRate int64, billFrom, billTo Date, days int, seg Segment) (Charge, error) {
	// When the minimum hire is what is being billed there is no window to walk,
	// so those days are pro-rated over the month the hire started in.
	if billTo.Before(billFrom) {
		num, err := mulChecked(qtyRate, int64(days))
		if err != nil {
			return Charge{}, err
		}
		den := int64(billFrom.DaysInMonth())
		rounded, err := DivRoundHalfUp(num, den)
		if err != nil {
			return Charge{}, err
		}
		out.ResidualDays = days
		out.AmountMinor = Minor(rounded)
		out.Basis = fmt.Sprintf("minimum hire: %d x %s a month x %d day%s / %d days in %s",
			seg.Qty, seg.RateMinor, days, plural(days, "", "s"), den, billFrom.Time().Format("January 2006"))
		return out, nil
	}

	cursor := billFrom
	months := 0
	for {
		next := cursor.AddMonthsClamped(1)
		if next.AddDays(-1).After(billTo) {
			break
		}
		months++
		cursor = next
		if months > 12_000 { // a thousand years: a data error, not a hire
			return Charge{}, ErrTooLarge
		}
	}
	residual := cursor.DaysUntil(billTo) + 1
	if residual < 0 {
		residual = 0
	}
	// Floor days beyond the walked window are pro-rated with the residual.
	residual += out.FloorDays

	whole, err := mulChecked(qtyRate, int64(months))
	if err != nil {
		return Charge{}, err
	}
	total := whole
	den := int64(cursor.DaysInMonth())
	if residual > 0 {
		num, err := mulChecked(qtyRate, int64(residual))
		if err != nil {
			return Charge{}, err
		}
		rounded, err := DivRoundHalfUp(num, den)
		if err != nil {
			return Charge{}, err
		}
		total, err = addChecked(total, rounded)
		if err != nil {
			return Charge{}, err
		}
	}
	out.WholeMonths, out.ResidualDays = months, residual
	out.AmountMinor = Minor(total)

	parts := []string{}
	if months > 0 {
		parts = append(parts, fmt.Sprintf("%d whole calendar month%s at %d x %s", months, plural(months, "", "s"), seg.Qty, seg.RateMinor))
	}
	if residual > 0 {
		parts = append(parts, fmt.Sprintf("%d day%s at %d x %s / %d days in %s",
			residual, plural(residual, "", "s"), seg.Qty, seg.RateMinor, den, cursor.Time().Format("January 2006")))
	}
	out.Basis = strings.Join(parts, " + ")
	return out, nil
}

func addChecked(a, b int64) (int64, error) {
	out := a + b
	if (b > 0 && out < a) || (b < 0 && out > a) {
		return 0, ErrTooLarge
	}
	return out, nil
}

// ---------------------------------------------------------------------------
// Penalties: the dealer's own commercial terms
// ---------------------------------------------------------------------------
//
// A shortage penalty is NOT a statutory charge. It is a rate the dealer agreed
// with the contractor in their own hire agreement, and this tool computes what
// that agreement says and nothing more. It ships no rate, it suggests no rate,
// and where no rate and clause have been recorded it says so instead of
// producing a number — because a figure on a bill with nothing behind it is
// worse than a line saying "we have not agreed one".
//
// Nothing here establishes that any term is enforceable. That is a question
// for the agreement, and for whoever reads it.

// PenaltyReason is what a penalty line is for.
type PenaltyReason string

const (
	PenaltyShortage PenaltyReason = "shortage"
	PenaltyDamage   PenaltyReason = "damage"
)

// PenaltyLine is one shortage or damage charge with its whole basis attached:
// the rate, the quantity, and the clause of the dealer's agreement it came
// from. A line with Priced false carries no amount and says why.
type PenaltyLine struct {
	Reason   PenaltyReason `json:"reason"`
	ItemCode string        `json:"itemCode"`
	ItemName string        `json:"itemName"`
	Unit     string        `json:"unit"`
	SiteCode string        `json:"siteCode"`
	SiteName string        `json:"siteName"`

	Qty       int   `json:"qty"`
	RateMinor Minor `json:"rateMinor"`

	Clause      string `json:"clause"`
	Priced      bool   `json:"priced"`
	AmountMinor Minor  `json:"amountMinor"`
	Basis       string `json:"basis"`

	// IssuedOn and Challan tie the penalty back to the issue it arose from,
	// and for a damage line CloseID is the return that recorded the damage.
	IssuedOn Date   `json:"issuedOn"`
	Challan  string `json:"challan"`
	CloseID  string `json:"closeId"`
}

// penaltyFrom builds a priced or unpriced line from a term.
func (r *Register) penaltyFrom(reason PenaltyReason, seg Segment, term Term, qty int) (PenaltyLine, error) {
	item, _ := r.Item(seg.ItemCode)
	site, _ := r.Site(seg.SiteCode)
	unit := item.Unit
	if unit == "" {
		unit = "units"
	}
	line := PenaltyLine{
		Reason: reason, ItemCode: seg.ItemCode, ItemName: item.Name, Unit: unit,
		SiteCode: seg.SiteCode, SiteName: site.Name, Qty: qty,
		RateMinor: term.RateMinor, Clause: term.Clause,
		IssuedOn: seg.OriginIssuedOn, Challan: seg.Challan, CloseID: seg.CloseID,
	}
	if !term.Set() {
		line.Basis = fmt.Sprintf(
			"NOT PRICED. No %s rate and clause are recorded for %s. This tool ships no %s rate and will not invent one: enter the rate and the clause of your own hire agreement under Catalogue, or settle this %s off the bill.",
			reason, seg.ItemCode, reason, reason)
		return line, nil
	}
	amount, err := mulChecked(int64(qty), int64(term.RateMinor))
	if err != nil {
		return PenaltyLine{}, err
	}
	line.Priced = true
	line.AmountMinor = Minor(amount)
	what := "not returned"
	if reason == PenaltyDamage {
		what = "returned damaged"
	}
	line.Basis = fmt.Sprintf("%d %s %s x %s each, under %s", qty, unit, what, term.RateMinor, term.Clause)
	return line, nil
}

// ---------------------------------------------------------------------------
// The invoice
// ---------------------------------------------------------------------------

// HireLine is one hire line of an invoice: a spell of one item at one site.
type HireLine struct {
	ItemCode string `json:"itemCode"`
	ItemName string `json:"itemName"`
	Unit     string `json:"unit"`
	SiteCode string `json:"siteCode"`
	SiteName string `json:"siteName"`
	Challan  string `json:"challan"`
	IssueID  string `json:"issueId"`

	IssuedOn Date   `json:"issuedOn"`
	Status   string `json:"status"` // "returned", "returned damaged", "moved to another site", "STILL OUT"

	Charge Charge `json:"charge"`
}

// Invoice is a rental bill for one site over one window, derived entirely from
// the ledger. It is a working document produced by this tool: it is not a tax
// invoice until the dealer has confirmed the tax figures, and it is stamped
// DRAFT until they have.
type Invoice struct {
	Dealer   Dealer   `json:"dealer"`
	Currency Currency `json:"currency"`

	SiteCode   string `json:"siteCode"`
	SiteName   string `json:"siteName"`
	Contractor string `json:"contractor"`

	From Date `json:"from"`
	To   Date `json:"to"`
	AsOf Date `json:"asOf"`

	Convention         DayConvention `json:"convention"`
	ConventionSentence string        `json:"conventionSentence"`
	ReturnMatching     string        `json:"returnMatching"`
	RoundingNote       string        `json:"roundingNote"`

	HireLines []HireLine `json:"hireLines"`
	HireMinor Minor      `json:"hireMinor"`

	// ClaimShortage is off by default. With it off, material still out is
	// reported as still out and goes on accruing hire; with it on, the dealer
	// is calling the outstanding quantity a shortage and the bill carries the
	// penalty their own agreement provides for.
	ClaimShortage bool          `json:"claimShortage"`
	Penalties     []PenaltyLine `json:"penalties"`
	PenaltyMinor  Minor         `json:"penaltyMinor"`
	Unpriced      int           `json:"unpriced"`

	// StillOut is the quantity at this site that has no return recorded, shown
	// whether or not a shortage is being claimed. It is never reported as
	// returned and never left out of the bill silently.
	StillOut int `json:"stillOut"`

	SubtotalMinor Minor      `json:"subtotalMinor"`
	Tax           TaxProfile `json:"tax"`
	TaxMinor      Minor      `json:"taxMinor"`
	TotalMinor    Minor      `json:"totalMinor"`

	// Draft and DraftReasons: the invoice is a draft until the tax figures are
	// confirmed and every penalty on it has a rate and a clause behind it.
	Draft        bool     `json:"draft"`
	DraftReasons []string `json:"draftReasons"`
	Notes        []string `json:"notes"`
}

// Bill derives an invoice for one site over the window [from, to]. asOf is the
// date the register is read as of, and it is what an open hire is charged to.
//
// An empty site code bills every site on one document.
func (r *Register) Bill(siteCode string, from, to, asOf Date, claimShortage bool) (Invoice, error) {
	siteCode = normaliseCode(siteCode)
	if from.Zero() || to.Zero() {
		return Invoice{}, errors.New("a bill needs a window: a date to bill from and a date to bill to")
	}
	if to.Before(from) {
		return Invoice{}, fmt.Errorf("the window ends on %s, before it starts on %s", to, from)
	}
	if asOf.Zero() {
		asOf = to
	}
	if asOf.Before(to) {
		// Charging an open hire past the date the register has been read to
		// would invent days. Say so rather than silently shortening the window.
		return Invoice{}, fmt.Errorf("the register is being read as of %s, so it cannot bill up to %s", asOf, to)
	}
	site := Site{}
	if siteCode != "" {
		found, ok := r.Site(siteCode)
		if !ok {
			return Invoice{}, fmt.Errorf("there is no site %q in the catalogue", siteCode)
		}
		site = found
	}

	ledger, err := r.Replay(asOf)
	if err != nil {
		return Invoice{}, err
	}

	conv := r.Convention.Normalise()
	inv := Invoice{
		Dealer: r.Dealer, Currency: r.Currency,
		SiteCode: siteCode, SiteName: site.Name, Contractor: site.Contractor,
		From: from, To: to, AsOf: asOf,
		Convention: conv, ConventionSentence: conv.Sentence(),
		ReturnMatching: ReturnMatching,
		RoundingNote: fmt.Sprintf(
			"Every amount is in %s (%s). Each line is computed as one exact whole-number division and rounded half up away from zero, once, at the end of the line.",
			r.Currency.Minor, r.Currency.Code),
		ClaimShortage: claimShortage,
		HireLines:     []HireLine{},
		Penalties:     []PenaltyLine{},
		DraftReasons:  []string{},
		Notes:         []string{},
	}
	if siteCode == "" {
		inv.SiteName = "every site"
	}

	for _, seg := range ledger.Segments {
		if siteCode != "" && seg.SiteCode != siteCode {
			continue
		}
		charge, err := HireChargeIn(seg, from, to, asOf, conv)
		if err != nil {
			return Invoice{}, err
		}
		if charge.Days > 0 {
			item, _ := r.Item(seg.ItemCode)
			segSite, _ := r.Site(seg.SiteCode)
			inv.HireLines = append(inv.HireLines, HireLine{
				ItemCode: seg.ItemCode, ItemName: item.Name, Unit: item.Unit,
				SiteCode: seg.SiteCode, SiteName: segSite.Name,
				Challan: seg.Challan, IssueID: seg.OriginIssueID,
				IssuedOn: seg.OriginIssuedOn, Status: statusOf(seg), Charge: charge,
			})
			sum, err := addChecked(int64(inv.HireMinor), int64(charge.AmountMinor))
			if err != nil {
				return Invoice{}, err
			}
			inv.HireMinor = Minor(sum)
		}

		// Damage recorded by a return inside the window.
		if seg.End == EndDamaged && !seg.To.Before(from) && !seg.To.After(to) {
			line, err := r.penaltyFrom(PenaltyDamage, seg, seg.Damage, seg.Qty)
			if err != nil {
				return Invoice{}, err
			}
			inv.Penalties = append(inv.Penalties, line)
		}

		if seg.Open() {
			inv.StillOut += seg.Qty
			if claimShortage {
				line, err := r.penaltyFrom(PenaltyShortage, seg, seg.Shortage, seg.Qty)
				if err != nil {
					return Invoice{}, err
				}
				inv.Penalties = append(inv.Penalties, line)
			}
		}
	}

	sort.SliceStable(inv.HireLines, func(a, b int) bool {
		if inv.HireLines[a].SiteCode != inv.HireLines[b].SiteCode {
			return inv.HireLines[a].SiteCode < inv.HireLines[b].SiteCode
		}
		if inv.HireLines[a].ItemCode != inv.HireLines[b].ItemCode {
			return inv.HireLines[a].ItemCode < inv.HireLines[b].ItemCode
		}
		return inv.HireLines[a].IssuedOn.Before(inv.HireLines[b].IssuedOn)
	})

	for _, line := range inv.Penalties {
		if !line.Priced {
			inv.Unpriced++
			continue
		}
		sum, err := addChecked(int64(inv.PenaltyMinor), int64(line.AmountMinor))
		if err != nil {
			return Invoice{}, err
		}
		inv.PenaltyMinor = Minor(sum)
	}

	subtotal, err := addChecked(int64(inv.HireMinor), int64(inv.PenaltyMinor))
	if err != nil {
		return Invoice{}, err
	}
	inv.SubtotalMinor = Minor(subtotal)
	inv.Tax = r.Tax
	if r.Tax.RateBasisPoints > 0 {
		num, err := mulChecked(subtotal, r.Tax.RateBasisPoints)
		if err != nil {
			return Invoice{}, err
		}
		rounded, err := DivRoundHalfUp(num, 10000)
		if err != nil {
			return Invoice{}, err
		}
		inv.TaxMinor = Minor(rounded)
	}
	total, err := addChecked(int64(inv.SubtotalMinor), int64(inv.TaxMinor))
	if err != nil {
		return Invoice{}, err
	}
	inv.TotalMinor = Minor(total)

	inv.DraftReasons = append(inv.DraftReasons, r.Tax.Blockers()...)
	if inv.Unpriced > 0 {
		inv.DraftReasons = append(inv.DraftReasons, fmt.Sprintf(
			"%d penalty line%s on this bill %s no agreed rate and clause, so %s not been priced and %s NOT in the total. A shortage with no agreed term is still a shortage — settle it, do not ignore it.",
			inv.Unpriced, plural(inv.Unpriced, "", "s"), plural(inv.Unpriced, "has", "have"),
			plural(inv.Unpriced, "it has", "they have"), plural(inv.Unpriced, "it is", "they are")))
	}
	inv.Draft = len(inv.DraftReasons) > 0

	if inv.StillOut > 0 && !claimShortage {
		inv.Notes = append(inv.Notes, fmt.Sprintf(
			"%d unit%s at this site %s no return recorded and %s still out. Hire goes on accruing on %s. This bill does not treat %s as a shortage; tick \"claim the shortage\" to add the penalty your own agreement provides for.",
			inv.StillOut, plural(inv.StillOut, "", "s"), plural(inv.StillOut, "has", "have"),
			plural(inv.StillOut, "is", "are"), plural(inv.StillOut, "it", "them"), plural(inv.StillOut, "it", "them")))
	}
	if claimShortage && inv.StillOut > 0 {
		inv.Notes = append(inv.Notes, "A shortage is being claimed on material that has no return recorded. Hire for the same material is also on this bill up to the date above; decide which of the two your agreement provides for before you send it.")
	}
	inv.Notes = append(inv.Notes, "This tool computes a bill for the window you chose. It does not record which bills you have issued, so check your own sales register before billing the same window twice.")
	if len(inv.HireLines) == 0 && len(inv.Penalties) == 0 {
		inv.Notes = append(inv.Notes, "Nothing on the register falls in this window. That is not a finding that nothing was on hire: check the window, the site and whether the movements have been entered.")
	}
	return inv, nil
}

func statusOf(seg Segment) string {
	switch seg.End {
	case EndOpen:
		return "STILL OUT"
	case EndReturned:
		return "returned"
	case EndDamaged:
		return "returned damaged"
	case EndTransferOut:
		return "moved to another site"
	}
	return string(seg.End)
}
