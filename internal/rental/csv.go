package rental

import (
	"encoding/csv"
	"fmt"
	"io"
	"strconv"
)

// The two exports below are this tool's OWN working layouts, for a
// spreadsheet and for the dealer's own records. Neither is a prescribed form
// and neither is produced to any published specification: there is no
// statutory layout for a hire register or a rental bill in either market that
// this tool claims to follow. Check anything you file against the form you are
// filing it on.

// WriteLedgerCSV writes the whole append-only register, superseded entries
// included and marked, so the file on disk and the spreadsheet say the same
// thing. Balances are not exported: they are derived, and exporting a derived
// figure beside the movements it came from is how the two stop agreeing.
func WriteLedgerCSV(w io.Writer, r *Register) error {
	out := csv.NewWriter(w)
	if err := out.Write([]string{
		"entry", "kind", "on_date_asserted", "recorded_at_utc", "item", "site", "to_site",
		"qty", "damaged_qty", "rate_minor", "rate_unit", "shortage_rate_minor", "shortage_clause",
		"damage_rate_minor", "damage_clause", "challan", "photos", "note",
		"supersedes", "superseded_by", "reason",
	}); err != nil {
		return err
	}
	superseded := r.SupersededIDs()
	for _, m := range r.Movements {
		recorded := ""
		if !m.RecordedAt.IsZero() {
			recorded = m.RecordedAt.Format("2006-01-02T15:04:05Z")
		}
		if err := out.Write([]string{
			m.ID, string(m.Kind), m.OnDate.String(), recorded,
			m.ItemCode, m.SiteCode, m.ToSite,
			strconv.Itoa(m.Qty), strconv.Itoa(m.DamagedQty),
			strconv.FormatInt(int64(m.RateMinor), 10), string(m.RateUnit),
			strconv.FormatInt(int64(m.Shortage.RateMinor), 10), m.Shortage.Clause,
			strconv.FormatInt(int64(m.Damage.RateMinor), 10), m.Damage.Clause,
			m.Challan, strconv.Itoa(len(m.Photos)), m.Note,
			m.Supersedes, superseded[m.ID], m.Reason,
		}); err != nil {
			return err
		}
	}
	out.Flush()
	return out.Error()
}

// WriteInvoiceCSV writes one bill as rows a dealer can paste into their own
// invoice template, each line carrying the derivation of its own number.
func WriteInvoiceCSV(w io.Writer, inv Invoice) error {
	out := csv.NewWriter(w)
	write := func(row ...string) error { return out.Write(row) }

	if inv.Draft {
		if err := write("DRAFT", "this bill is a draft and is not a tax invoice"); err != nil {
			return err
		}
		for _, reason := range inv.DraftReasons {
			if err := write("DRAFT", reason); err != nil {
				return err
			}
		}
	}
	if err := write("window", inv.From.String(), "to", inv.To.String(), "read as of", inv.AsOf.String()); err != nil {
		return err
	}
	if err := write("site", inv.SiteCode, inv.SiteName, "contractor", inv.Contractor); err != nil {
		return err
	}
	if err := write("day counting", inv.ConventionSentence); err != nil {
		return err
	}
	if err := write("return matching", inv.ReturnMatching); err != nil {
		return err
	}
	if err := write("amounts in", inv.Currency.Minor+" ("+inv.Currency.Code+"), rounded half up away from zero"); err != nil {
		return err
	}
	if err := write(); err != nil {
		return err
	}

	if err := write("line", "item", "name", "site", "challan", "issued_on", "status",
		"charge_from", "charge_to", "span_days", "charged_days", "minimum_hire_days",
		"qty", "rate_minor", "rate_unit", "amount_minor", "amount", "basis"); err != nil {
		return err
	}
	for i, line := range inv.HireLines {
		c := line.Charge
		if err := write("hire", line.ItemCode, line.ItemName, line.SiteCode, line.Challan,
			line.IssuedOn.String(), line.Status,
			c.ChargeFrom.String(), c.ChargeTo.String(),
			strconv.Itoa(c.SpanDays), strconv.Itoa(c.Days), strconv.Itoa(c.FloorDays),
			strconv.Itoa(c.Qty), strconv.FormatInt(int64(c.RateMinor), 10), string(c.RateUnit),
			strconv.FormatInt(int64(c.AmountMinor), 10), c.AmountMinor.String(), c.Basis); err != nil {
			return err
		}
		_ = i
	}
	for _, p := range inv.Penalties {
		amount := p.AmountMinor.String()
		if !p.Priced {
			amount = "NOT PRICED"
		}
		if err := write(string(p.Reason), p.ItemCode, p.ItemName, p.SiteCode, p.Challan,
			p.IssuedOn.String(), "", "", "", "", "", "",
			strconv.Itoa(p.Qty), strconv.FormatInt(int64(p.RateMinor), 10), "per "+p.Unit,
			strconv.FormatInt(int64(p.AmountMinor), 10), amount, p.Basis); err != nil {
			return err
		}
	}

	if err := write(); err != nil {
		return err
	}
	totals := [][2]string{
		{"hire", inv.HireMinor.String()},
		{"penalties priced", inv.PenaltyMinor.String()},
		{"penalties not priced", strconv.Itoa(inv.Unpriced)},
		{"subtotal", inv.SubtotalMinor.String()},
		{fmt.Sprintf("%s %s%% (%s)", inv.Tax.Label, BasisPointsPercent(inv.Tax.RateBasisPoints), labelOrNone(inv.Tax.Code)), inv.TaxMinor.String()},
		{"total", inv.TotalMinor.String()},
		{"still out, no return recorded", strconv.Itoa(inv.StillOut)},
	}
	for _, t := range totals {
		if err := write(t[0], t[1]); err != nil {
			return err
		}
	}
	for _, note := range inv.Notes {
		if err := write("note", note); err != nil {
			return err
		}
	}
	out.Flush()
	return out.Error()
}

func labelOrNone(code string) string {
	if code == "" {
		return "no code entered — check current rules"
	}
	return code
}
