package rental

import (
	"encoding/csv"
	"strings"
	"testing"
)

func TestLedgerCSVCarriesSupersededEntriesAndMarksThem(t *testing.T) {
	r := fixture(t)
	wrong := issue(t, r, "PROP-3M", "SITE-A", 100, "2026-03-01")
	if _, err := r.Append(Movement{
		Kind: KindIssue, ItemCode: "PROP-3M", SiteCode: "SITE-A", Qty: 10,
		OnDate: MustParseDate("2026-03-01"), Supersedes: wrong.ID, Reason: "the challan says 10",
	}, MustParseDate("2030-01-01")); err != nil {
		t.Fatal(err)
	}

	var out strings.Builder
	if err := WriteLedgerCSV(&out, r); err != nil {
		t.Fatal(err)
	}
	rows, err := csv.NewReader(strings.NewReader(out.String())).ReadAll()
	if err != nil {
		t.Fatalf("the export is not valid CSV: %v", err)
	}
	if len(rows) != 3 {
		t.Fatalf("%d rows (header plus entries), want 3: a correction adds a row and keeps the original", len(rows))
	}
	header := rows[0]
	idx := map[string]int{}
	for i, name := range header {
		idx[name] = i
	}
	for _, want := range []string{"on_date_asserted", "recorded_at_utc", "supersedes", "superseded_by", "reason"} {
		if _, ok := idx[want]; !ok {
			t.Errorf("the export has no %q column", want)
		}
	}
	// The original row names its replacement.
	if rows[1][idx["superseded_by"]] == "" {
		t.Error("the superseded entry is not marked in the export")
	}
	if rows[2][idx["supersedes"]] != wrong.ID {
		t.Error("the correction does not name what it replaced")
	}
	// No balance is exported: it is derived, and a derived figure printed
	// beside the movements it came from is two numbers that can disagree.
	if strings.Contains(strings.ToLower(out.String()), "outstanding") {
		t.Error("the ledger export carries a balance; balances are derived, not stored or exported")
	}
}

func TestInvoiceCSVStampsADraftAndNamesEveryBasis(t *testing.T) {
	r := fixture(t)
	issue(t, r, "PROP-3M", "SITE-A", 100, "2026-03-01")
	ret(t, r, "PROP-3M", "SITE-A", 93, 0, "2026-03-20")
	inv := bill(t, r, "SITE-A", "2026-03-01", "2026-03-31", "2026-03-31", true)

	var out strings.Builder
	if err := WriteInvoiceCSV(&out, inv); err != nil {
		t.Fatal(err)
	}
	text := out.String()
	if _, err := csv.NewReader(strings.NewReader(text)).ReadAll(); err == nil {
		// A ragged CSV is fine for a human-readable bill, but it must at least
		// be parseable with variable field counts.
		t.Log("the export parses with a fixed field count")
	}
	reader := csv.NewReader(strings.NewReader(text))
	reader.FieldsPerRecord = -1
	if _, err := reader.ReadAll(); err != nil {
		t.Fatalf("the export is not valid CSV: %v", err)
	}
	for _, want := range []string{"DRAFT", "day counting", "return matching", "rounded half up", "clause 7(b)", "shortage"} {
		if !strings.Contains(text, want) {
			t.Errorf("the bill export does not contain %q", want)
		}
	}
}

func TestInvoiceCSVSaysWhenAPenaltyIsNotPriced(t *testing.T) {
	r := fixture(t)
	issue(t, r, "PLY-12MM", "SITE-A", 50, "2026-03-01")
	ret(t, r, "PLY-12MM", "SITE-A", 44, 0, "2026-03-20")
	inv := bill(t, r, "SITE-A", "2026-03-01", "2026-03-31", "2026-03-31", true)

	var out strings.Builder
	if err := WriteInvoiceCSV(&out, inv); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), "NOT PRICED") {
		t.Error("an unpriced shortage does not say so in the export; a blank amount reads as nothing owed")
	}
	if !strings.Contains(out.String(), "no code entered") {
		t.Error("the export does not say the tax code was never entered")
	}
}
