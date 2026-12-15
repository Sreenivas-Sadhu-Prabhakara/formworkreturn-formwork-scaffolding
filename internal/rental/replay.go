package rental

import (
	"fmt"
	"sort"
)

// ---------------------------------------------------------------------------
// Replaying the ledger
// ---------------------------------------------------------------------------
//
// Nothing in this tool stores an outstanding quantity. Every balance, every
// day count and every invoice line is derived here, by walking the append-only
// ledger in date order and matching returns against open issues first in,
// first out. The data file holds movements and the catalogue, and nothing
// else that could drift out of step with them.
//
// The invariant the whole tool rests on, per item per site:
//
//	issued + transferred in = returned serviceable + returned damaged
//	                          + transferred out + outstanding
//
// Replay refuses any ledger that breaks it, and Append replays a candidate
// entry before keeping it, so a register that does not reconcile never
// reaches the disk.

// StartKind and EndKind say how a spell of hire began and ended. They are what
// the day-counting convention is applied to, and they are why a transfer day
// is charged exactly once.
type StartKind string

const (
	StartIssue      StartKind = "issue"
	StartTransferIn StartKind = "transfer-in"
)

// EndKind is how a spell ended.
type EndKind string

const (
	EndOpen        EndKind = "open"
	EndReturned    EndKind = "returned"
	EndDamaged     EndKind = "returned-damaged"
	EndTransferOut EndKind = "transfer-out"
)

// Segment is a quantity of one item standing at one site over one spell of
// days. It is the unit the hire bill is built from: a partial return splits an
// issue into one segment that came back and one that is still out, and a
// transfer splits it into a spell at each site.
type Segment struct {
	ItemCode string `json:"itemCode"`
	SiteCode string `json:"siteCode"`
	Qty      int    `json:"qty"`

	// From is the first day of this spell at this site. To is the day it
	// ended, zero while the material is still out.
	From  Date      `json:"from"`
	To    Date      `json:"to"`
	Start StartKind `json:"start"`
	End   EndKind   `json:"end"`

	// OriginIssuedOn and OriginIssueID are the issue the material came out on
	// originally, which a transfer does not reset: "out since 3 March" stays
	// true after the props move from one site to another.
	OriginIssuedOn Date   `json:"originIssuedOn"`
	OriginIssueID  string `json:"originIssueId"`

	// CloseID is the return or transfer that ended the spell.
	CloseID string `json:"closeId"`

	// The terms frozen at the original issue.
	RateMinor Minor    `json:"rateMinor"`
	RateUnit  RateUnit `json:"rateUnit"`
	Shortage  Term     `json:"shortage"`
	Damage    Term     `json:"damage"`
	Challan   string   `json:"challan"`
}

// Open reports whether the material in this segment is still out.
func (s Segment) Open() bool { return s.End == EndOpen }

// lot is an open parcel inside the replay. It is not serialised: it exists for
// the length of one replay and then the derived segments are what is kept.
type lot struct {
	qty      int
	from     Date      // the start of the current spell at the current site
	start    StartKind //
	origin   Date      // the original issue date
	originID string    //
	rate     Minor
	unit     RateUnit
	shortage Term
	damage   Term
	challan  string
}

// Balance is the reconciliation of one item at one site.
type Balance struct {
	ItemCode string `json:"itemCode"`
	SiteCode string `json:"siteCode"`

	Issued              int `json:"issued"`
	TransferredIn       int `json:"transferredIn"`
	TransferredOut      int `json:"transferredOut"`
	ReturnedServiceable int `json:"returnedServiceable"`
	ReturnedDamaged     int `json:"returnedDamaged"`
	Outstanding         int `json:"outstanding"`

	// OldestOpen is the original issue date of the longest standing open lot,
	// and DaysOut is how many days that is as of the date asked about. Both
	// are empty when nothing is outstanding.
	OldestOpen Date `json:"oldestOpen"`
	DaysOut    int  `json:"daysOut"`
}

// Reconciles is the invariant, checked on every balance the tool produces.
func (b Balance) Reconciles() bool {
	return b.Issued+b.TransferredIn ==
		b.ReturnedServiceable+b.ReturnedDamaged+b.TransferredOut+b.Outstanding
}

// Ledger is the whole derived picture as of one date.
type Ledger struct {
	AsOf     Date      `json:"asOf"`
	Segments []Segment `json:"segments"`
	Balances []Balance `json:"balances"`
}

// Replay walks the effective ledger and derives every segment and balance as
// of the given date. Movements dated after asOf are ignored, so asking about
// an earlier date gives the register as it stood then rather than today's
// numbers with an earlier heading.
//
// It returns an error, rather than a best guess, for a ledger that does not
// reconcile: a return bigger than what is out, a transfer of material that is
// not there, or a movement against an item or site that is not in the
// catalogue. A failure here is reported loudly everywhere it surfaces.
func (r *Register) Replay(asOf Date) (Ledger, error) {
	out := Ledger{AsOf: asOf, Segments: []Segment{}, Balances: []Balance{}}
	open := map[string][]lot{}      // item\nsite -> FIFO queue of open lots
	totals := map[string]*Balance{} // item\nsite -> running counts
	keys := make([]string, 0, 16)   //
	key := func(item, site string) string { return item + "\n" + site }

	balance := func(item, site string) *Balance {
		k := key(item, site)
		if b, ok := totals[k]; ok {
			return b
		}
		b := &Balance{ItemCode: item, SiteCode: site}
		totals[k] = b
		keys = append(keys, k)
		return b
	}

	for _, m := range r.Effective() {
		if m.OnDate.After(asOf) {
			continue
		}
		if _, ok := r.Item(m.ItemCode); !ok {
			return Ledger{}, fmt.Errorf("entry %s is against item %q, which is not in the catalogue — the register cannot be reconciled until that is put right", m.ID, m.ItemCode)
		}
		if _, ok := r.Site(m.SiteCode); !ok {
			return Ledger{}, fmt.Errorf("entry %s is against site %q, which is not in the catalogue — the register cannot be reconciled until that is put right", m.ID, m.SiteCode)
		}

		switch m.Kind {
		case KindIssue:
			k := key(m.ItemCode, m.SiteCode)
			open[k] = append(open[k], lot{
				qty: m.Qty, from: m.OnDate, start: StartIssue,
				origin: m.OnDate, originID: m.ID,
				rate: m.RateMinor, unit: m.RateUnit,
				shortage: m.Shortage, damage: m.Damage, challan: m.Challan,
			})
			balance(m.ItemCode, m.SiteCode).Issued += m.Qty

		case KindReturn:
			b := balance(m.ItemCode, m.SiteCode)
			// Serviceable first, then damaged, both oldest lot first. Which
			// of the returned units were the damaged ones is not recorded on
			// a challan, so the tool states its rule rather than guessing a
			// different one each time.
			segs, err := r.consume(open, m, m.Qty, EndReturned, asOf)
			if err != nil {
				return Ledger{}, err
			}
			out.Segments = append(out.Segments, segs...)
			b.ReturnedServiceable += m.Qty

			segs, err = r.consume(open, m, m.DamagedQty, EndDamaged, asOf)
			if err != nil {
				return Ledger{}, err
			}
			out.Segments = append(out.Segments, segs...)
			b.ReturnedDamaged += m.DamagedQty

		case KindTransfer:
			if _, ok := r.Site(m.ToSite); !ok {
				return Ledger{}, fmt.Errorf("entry %s transfers to site %q, which is not in the catalogue", m.ID, m.ToSite)
			}
			// Closing the spell at the origin on the day BEFORE the transfer
			// means the transfer day is charged once, at the destination,
			// whatever the issue-day and return-day settings are.
			segs, err := r.consume(open, m, m.Qty, EndTransferOut, asOf)
			if err != nil {
				return Ledger{}, err
			}
			out.Segments = append(out.Segments, segs...)
			balance(m.ItemCode, m.SiteCode).TransferredOut += m.Qty

			// The lots stand at the new site from the transfer date, carrying
			// their original issue date and their original terms: the hire
			// did not stop and the rate did not change.
			dest := key(m.ItemCode, m.ToSite)
			for _, seg := range segs {
				open[dest] = append(open[dest], lot{
					qty: seg.Qty, from: m.OnDate, start: StartTransferIn,
					origin: seg.OriginIssuedOn, originID: seg.OriginIssueID,
					rate: seg.RateMinor, unit: seg.RateUnit,
					shortage: seg.Shortage, damage: seg.Damage, challan: seg.Challan,
				})
			}
			balance(m.ItemCode, m.ToSite).TransferredIn += m.Qty
		}
	}

	// Whatever is still in a queue is outstanding: still out, never returned.
	for _, k := range keys {
		for _, l := range open[k] {
			b := totals[k]
			b.Outstanding += l.qty
			if b.OldestOpen.Zero() || l.origin.Before(b.OldestOpen) {
				b.OldestOpen = l.origin
				b.DaysOut = l.origin.DaysUntil(asOf)
			}
			out.Segments = append(out.Segments, Segment{
				ItemCode: b.ItemCode, SiteCode: b.SiteCode, Qty: l.qty,
				From: l.from, Start: l.start, End: EndOpen,
				OriginIssuedOn: l.origin, OriginIssueID: l.originID,
				RateMinor: l.rate, RateUnit: l.unit,
				Shortage: l.shortage, Damage: l.damage, Challan: l.challan,
			})
		}
	}

	sort.Strings(keys)
	for _, k := range keys {
		b := *totals[k]
		if !b.Reconciles() {
			// Unreachable while every path into the ledger goes through
			// Append, which replays first. It is checked anyway, because the
			// one thing this tool must never do is print a balance that does
			// not add up.
			return Ledger{}, fmt.Errorf("item %s at site %s does not reconcile: %d issued and %d transferred in against %d returned, %d damaged, %d transferred out and %d outstanding",
				b.ItemCode, b.SiteCode, b.Issued, b.TransferredIn, b.ReturnedServiceable, b.ReturnedDamaged, b.TransferredOut, b.Outstanding)
		}
		out.Balances = append(out.Balances, b)
	}

	sort.SliceStable(out.Segments, func(a, c int) bool {
		if out.Segments[a].ItemCode != out.Segments[c].ItemCode {
			return out.Segments[a].ItemCode < out.Segments[c].ItemCode
		}
		if out.Segments[a].SiteCode != out.Segments[c].SiteCode {
			return out.Segments[a].SiteCode < out.Segments[c].SiteCode
		}
		return out.Segments[a].From.Before(out.Segments[c].From)
	})
	return out, nil
}

// consume takes qty units off the front of the FIFO queue for one item at one
// site and returns the segments that closing them produced. A quantity bigger
// than what is open is REFUSED, naming both numbers: a return of more than
// went out is a bookkeeping error and the tool will not absorb it into a
// negative balance.
func (r *Register) consume(open map[string][]lot, m Movement, qty int, end EndKind, asOf Date) ([]Segment, error) {
	if qty == 0 {
		return nil, nil
	}
	k := m.ItemCode + "\n" + m.SiteCode
	available := 0
	for _, l := range open[k] {
		available += l.qty
	}
	if qty > available {
		verb := "returned"
		if end == EndTransferOut {
			verb = "transferred"
		}
		item, _ := r.Item(m.ItemCode)
		unit := item.Unit
		if unit == "" {
			unit = "units"
		}
		if available == 0 {
			return nil, fmt.Errorf("entry %s (%s) %s %d %s of %s from site %s, where nothing is outstanding — check the site and the item before recording it",
				m.ID, m.OnDate, verb, qty, unit, m.ItemCode, m.SiteCode)
		}
		return nil, fmt.Errorf("entry %s (%s) %s %d %s of %s from site %s, where only %d %s %s outstanding on that date — a %s larger than what is out is refused",
			m.ID, m.OnDate, verb, qty, unit, m.ItemCode, m.SiteCode, available, unit, plural(available, "is", "are"), m.Kind)
	}

	// The spell at the origin ends the day before a transfer, and on the day
	// of a return.
	to := m.OnDate
	if end == EndTransferOut {
		to = m.OnDate.AddDays(-1)
	}

	var segs []Segment
	left := qty
	for left > 0 {
		l := &open[k][0]
		take := l.qty
		if take > left {
			take = left
		}
		segs = append(segs, Segment{
			ItemCode: m.ItemCode, SiteCode: m.SiteCode, Qty: take,
			From: l.from, To: to, Start: l.start, End: end,
			OriginIssuedOn: l.origin, OriginIssueID: l.originID,
			CloseID:   m.ID,
			RateMinor: l.rate, RateUnit: l.unit,
			Shortage: l.shortage, Damage: l.damage, Challan: l.challan,
		})
		l.qty -= take
		left -= take
		if l.qty == 0 {
			open[k] = open[k][1:]
		}
	}
	return segs, nil
}

func plural(n int, one, many string) string {
	if n == 1 {
		return one
	}
	return many
}

// ---------------------------------------------------------------------------
// Stock
// ---------------------------------------------------------------------------

// Stock is one item's fleet position: how many are out, how many came back
// damaged, and — only where the dealer recorded how many they own — how many
// are serviceable in the yard.
//
// Damaged material NEVER counts as serviceable. It left the serviceable fleet
// when it came back damaged and nothing in this tool puts it back; a repaired
// prop re-enters by the dealer raising the owned quantity, which is a decision
// with a person behind it.
type Stock struct {
	ItemCode string `json:"itemCode"`
	Name     string `json:"name"`
	Unit     string `json:"unit"`

	Owned         int  `json:"owned"`
	OwnedRecorded bool `json:"ownedRecorded"`

	Out     int `json:"out"`     // outstanding at sites
	Damaged int `json:"damaged"` // returned damaged, cumulative

	// Serviceable is owned less out less damaged. It is only meaningful when
	// the dealer has recorded how many they own, and ServiceableKnown says so
	// rather than this reading as a confident nought.
	Serviceable      int  `json:"serviceable"`
	ServiceableKnown bool `json:"serviceableKnown"`

	// OverIssued is true when more is out and damaged than the dealer says
	// they own, which means the owned figure or the ledger is wrong. It is
	// surfaced, never silently clamped.
	OverIssued bool `json:"overIssued"`
}

// StockAt derives the fleet position for every catalogue item as of a date.
func (r *Register) StockAt(asOf Date) ([]Stock, error) {
	ledger, err := r.Replay(asOf)
	if err != nil {
		return nil, err
	}
	out := make([]Stock, 0, len(r.Items))
	for _, item := range r.Items {
		s := Stock{
			ItemCode: item.Code, Name: item.Name, Unit: item.Unit,
			Owned: item.OwnedQty, OwnedRecorded: item.OwnedQty > 0,
		}
		for _, b := range ledger.Balances {
			if b.ItemCode != item.Code {
				continue
			}
			s.Out += b.Outstanding
			s.Damaged += b.ReturnedDamaged
		}
		if s.OwnedRecorded {
			s.Serviceable = s.Owned - s.Out - s.Damaged
			s.ServiceableKnown = true
			if s.Serviceable < 0 {
				s.OverIssued = true
			}
		}
		out = append(out, s)
	}
	return out, nil
}

// OutstandingRow is one line of the board the dealer looks at every morning:
// what is still out, where, since when, and how many days of hire it has run
// up. Material with no return recorded appears here — it is never counted as
// returned and never quietly disappears.
type OutstandingRow struct {
	ItemCode    string `json:"itemCode"`
	ItemName    string `json:"itemName"`
	Unit        string `json:"unit"`
	SiteCode    string `json:"siteCode"`
	SiteName    string `json:"siteName"`
	Qty         int    `json:"qty"`
	IssuedOn    Date   `json:"issuedOn"`
	DaysOut     int    `json:"daysOut"`     // calendar days since the ORIGINAL issue
	DaysCharged int    `json:"daysCharged"` // this spell, under the dealer's own convention
	// ViaTransfer and SpellFrom explain the commonest reason those two counts
	// differ: material that arrived here from another site is charged at this
	// site only from the day it arrived, while it has been out since the
	// original issue. Unexplained, the row looks like an error.
	ViaTransfer bool     `json:"viaTransfer"`
	SpellFrom   Date     `json:"spellFrom"`
	Challan     string   `json:"challan"`
	IssueID     string   `json:"issueId"`
	RateMinor   Minor    `json:"rateMinor"`
	RateUnit    RateUnit `json:"rateUnit"`
	HireMinor   Minor    `json:"hireMinor"` // hire accrued so far on this lot
	// ShortageTerm is the dealer's own term, if there is one. Where there is
	// none, the board says so rather than showing a figure.
	ShortageSet       bool   `json:"shortageSet"`
	ShortageRateMinor Minor  `json:"shortageRateMinor"`
	ShortageClause    string `json:"shortageClause"`
}

// Outstanding is every open segment as a row, worst first — longest out at the
// top, because that is the one to telephone about.
func (r *Register) Outstanding(asOf Date) ([]OutstandingRow, error) {
	ledger, err := r.Replay(asOf)
	if err != nil {
		return nil, err
	}
	out := []OutstandingRow{}
	for _, seg := range ledger.Segments {
		if !seg.Open() {
			continue
		}
		item, _ := r.Item(seg.ItemCode)
		site, _ := r.Site(seg.SiteCode)
		charge, err := HireCharge(seg, asOf, r.Convention)
		if err != nil {
			return nil, err
		}
		out = append(out, OutstandingRow{
			ItemCode: seg.ItemCode, ItemName: item.Name, Unit: item.Unit,
			SiteCode: seg.SiteCode, SiteName: site.Name, Qty: seg.Qty,
			IssuedOn: seg.OriginIssuedOn, DaysOut: seg.OriginIssuedOn.DaysUntil(asOf),
			DaysCharged: charge.Days, Challan: seg.Challan, IssueID: seg.OriginIssueID,
			ViaTransfer: seg.Start == StartTransferIn, SpellFrom: seg.From,
			RateMinor: seg.RateMinor, RateUnit: seg.RateUnit, HireMinor: charge.AmountMinor,
			ShortageSet:       seg.Shortage.Set(),
			ShortageRateMinor: seg.Shortage.RateMinor,
			ShortageClause:    seg.Shortage.Clause,
		})
	}
	sort.SliceStable(out, func(a, b int) bool {
		if out[a].IssuedOn != out[b].IssuedOn {
			return out[a].IssuedOn.Before(out[b].IssuedOn)
		}
		if out[a].SiteCode != out[b].SiteCode {
			return out[a].SiteCode < out[b].SiteCode
		}
		return out[a].ItemCode < out[b].ItemCode
	})
	return out, nil
}
