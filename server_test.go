package main

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/sreenivas-sadhu-prabhakara/formworkreturn-formwork-scaffolding/internal/rental"
)

func testServer(t *testing.T) (*Server, *Store) {
	t.Helper()
	dir := t.TempDir()
	store, err := OpenStore(filepath.Join(dir, "register.json"))
	if err != nil {
		t.Fatal(err)
	}
	ui := fstest.MapFS{"index.html": &fstest.MapFile{Data: []byte("<!DOCTYPE html><title>x</title>")}}
	return NewServer(store, OpenPhotoStore(store.Path()), ui), store
}

func doOn(t *testing.T, s *Server, method, target string, body any) *httptest.ResponseRecorder {
	t.Helper()
	var reader *bytes.Reader
	if body != nil {
		raw, err := json.Marshal(body)
		if err != nil {
			t.Fatal(err)
		}
		reader = bytes.NewReader(raw)
	} else {
		reader = bytes.NewReader(nil)
	}
	req := httptest.NewRequest(method, target, reader)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	rec := httptest.NewRecorder()
	s.ServeHTTP(rec, req)
	return rec
}

func decode[T any](t *testing.T, rec *httptest.ResponseRecorder) T {
	t.Helper()
	var out T
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatalf("could not read the response %q: %v", rec.Body.String(), err)
	}
	return out
}

// seed puts one item and one site in the catalogue through the API.
func seed(t *testing.T, s *Server) {
	t.Helper()
	if rec := doOn(t, s, "PUT", "/api/item", map[string]any{
		"code": "prop-3m", "name": "Adjustable steel prop, 3 m", "unit": "no.",
		"rateMinor": 250, "rateUnit": "day", "ownedQty": 500,
		"shortage": map[string]any{"rateMinor": 120000, "clause": "clause 7(b) of our hire agreement"},
		"damage":   map[string]any{"rateMinor": 30000, "clause": "clause 8(a) of our hire agreement"},
	}); rec.Code != http.StatusOK {
		t.Fatalf("PUT item: %d %s", rec.Code, rec.Body)
	}
	if rec := doOn(t, s, "PUT", "/api/site", map[string]any{
		"code": "site-a", "name": "Whitefield tower B", "contractor": "Kumar Constructions",
	}); rec.Code != http.StatusOK {
		t.Fatalf("PUT site: %d %s", rec.Code, rec.Body)
	}
}

func TestStateReportsTheConventionAndTheTaxBlockers(t *testing.T) {
	s, _ := testServer(t)
	rec := doOn(t, s, "GET", "/api/state", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
	out := decode[stateResponse](t, rec)
	if out.Sentence == "" {
		t.Error("the state does not carry the day-counting convention in words")
	}
	if len(out.TaxDraft) == 0 {
		t.Error("an empty tax profile reported no blockers; the interface has to show the bill is a draft")
	}
	if out.DataFile == "" || out.PhotoDir == "" {
		t.Error("the interface is not told where the register and the photographs live")
	}
	if len(out.RateUnits) != 3 {
		t.Errorf("rate units %v", out.RateUnits)
	}
}

func TestTheWholeFlowOverTheAPI(t *testing.T) {
	s, _ := testServer(t)
	seed(t, s)

	// Issue, then a partial return.
	rec := doOn(t, s, "POST", "/api/movement", map[string]any{
		"kind": "issue", "itemCode": "PROP-3M", "siteCode": "SITE-A", "qty": 100,
		"onDate": "2026-03-01", "challan": "CH/2026/418",
	})
	if rec.Code != http.StatusOK {
		t.Fatalf("issue: %d %s", rec.Code, rec.Body)
	}
	saved := decode[rental.Movement](t, rec)
	if saved.ID != "M-0001" || saved.RateMinor != 250 {
		t.Fatalf("the issue came back as %+v", saved)
	}

	if rec := doOn(t, s, "POST", "/api/movement", map[string]any{
		"kind": "return", "itemCode": "PROP-3M", "siteCode": "SITE-A", "qty": 90, "damagedQty": 3,
		"onDate": "2026-03-21",
	}); rec.Code != http.StatusOK {
		t.Fatalf("return: %d %s", rec.Code, rec.Body)
	}

	// The outstanding board.
	rec = doOn(t, s, "GET", "/api/outstanding?asOf=2026-03-31", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("outstanding: %d %s", rec.Code, rec.Body)
	}
	board := decode[outstandingResponse](t, rec)
	if board.Total != 7 {
		t.Fatalf("outstanding total %d, want 7", board.Total)
	}
	if board.Entries != 2 {
		t.Fatalf("the board was derived from %d entries, want 2 — an empty board with no entries is a different answer", board.Entries)
	}

	// Stock: damaged material is out of serviceable.
	rec = doOn(t, s, "GET", "/api/stock?asOf=2026-03-31", nil)
	stock := decode[struct {
		Rows []rental.Stock `json:"rows"`
	}](t, rec)
	if len(stock.Rows) != 1 || stock.Rows[0].Damaged != 3 || stock.Rows[0].Serviceable != 490 {
		t.Fatalf("stock came back as %+v", stock.Rows)
	}

	// The bill.
	rec = doOn(t, s, "GET", "/api/bill?site=SITE-A&from=2026-03-01&to=2026-03-31&asOf=2026-03-31&claimShortage=true", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("bill: %d %s", rec.Code, rec.Body)
	}
	inv := decode[rental.Invoice](t, rec)
	if !inv.Draft {
		t.Error("the bill is not a draft with the tax figures unconfirmed")
	}
	if inv.StillOut != 7 {
		t.Errorf("stillOut %d, want 7", inv.StillOut)
	}
	var shortage *rental.PenaltyLine
	for i := range inv.Penalties {
		if inv.Penalties[i].Reason == rental.PenaltyShortage {
			shortage = &inv.Penalties[i]
		}
	}
	if shortage == nil || shortage.AmountMinor != 840000 {
		t.Fatalf("the shortage line came back as %+v", shortage)
	}

	// And the CSVs.
	rec = doOn(t, s, "GET", "/api/ledger.csv", nil)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "CH/2026/418") {
		t.Fatalf("ledger export: %d %s", rec.Code, rec.Body.String()[:min(200, rec.Body.Len())])
	}
	rec = doOn(t, s, "GET", "/api/bill.csv?site=SITE-A&from=2026-03-01&to=2026-03-31&asOf=2026-03-31", nil)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "DRAFT") {
		t.Fatalf("bill export: %d", rec.Code)
	}
	if !strings.Contains(rec.Header().Get("Content-Disposition"), "DRAFT") {
		t.Error("a draft bill downloads without DRAFT in the filename")
	}
	if strings.Contains(rec.Header().Get("Content-Disposition"), "SITE-A") {
		t.Error("the site code is in the download filename; a customer's name must not leak through a file name")
	}
}

func TestAnUnknownSelectionIsRefusedServerSide(t *testing.T) {
	s, _ := testServer(t)
	seed(t, s)

	// The classic bug: a placeholder <option> with no value submits its own
	// label. Whatever the form sends, the server validates it against the
	// catalogue.
	for _, bad := range []map[string]any{
		{"kind": "issue", "itemCode": "— pick an item —", "siteCode": "SITE-A", "qty": 1, "onDate": "2026-03-01"},
		{"kind": "issue", "itemCode": "PROP-3M", "siteCode": "— pick a site —", "qty": 1, "onDate": "2026-03-01"},
		{"kind": "issue", "itemCode": "PROP-3M", "siteCode": "SITE-A", "qty": 1, "onDate": "2026-03-01", "rateUnit": "fortnight"},
		{"kind": "scrap", "itemCode": "PROP-3M", "siteCode": "SITE-A", "qty": 1, "onDate": "2026-03-01"},
		{"kind": "issue", "itemCode": "PROP-3M", "siteCode": "SITE-A", "qty": 1, "onDate": "not-a-date"},
	} {
		rec := doOn(t, s, "POST", "/api/movement", bad)
		if rec.Code == http.StatusOK {
			t.Errorf("the server accepted %v", bad)
		}
	}

	// Settings reject an unknown currency and an unknown month basis.
	if rec := doOn(t, s, "PUT", "/api/settings", map[string]any{"currency": "USD"}); rec.Code == http.StatusOK {
		t.Error("the server accepted an unknown currency")
	}
	if rec := doOn(t, s, "PUT", "/api/settings", map[string]any{
		"convention": map[string]any{"chargeIssueDay": true, "minimumDays": 1, "monthBasis": "fortnight"},
	}); rec.Code == http.StatusOK {
		t.Error("the server accepted an unknown month basis")
	}
}

func TestSettingsSaveTheConventionAndTheTaxProfile(t *testing.T) {
	s, _ := testServer(t)
	rec := doOn(t, s, "PUT", "/api/settings", map[string]any{
		"currency": "PHP",
		"convention": map[string]any{
			"chargeIssueDay": true, "chargeReturnDay": true, "minimumDays": 7, "monthBasis": "calendar",
		},
		"tax": map[string]any{
			"label": "VAT", "code": "entered from our own filing", "rateBasisPoints": 1200,
			"source": "checked 2026-03-28", "confirmed": true,
		},
	})
	if rec.Code != http.StatusOK {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
	out := decode[stateResponse](t, rec)
	if out.Currency.Code != "PHP" || out.Currency.Minor != "centavos" {
		t.Errorf("currency %+v", out.Currency)
	}
	if out.Convention.MinimumDays != 7 || out.Convention.MonthBasis != rental.MonthBasisCalendar {
		t.Errorf("convention %+v", out.Convention)
	}
	if len(out.TaxDraft) != 0 {
		t.Errorf("the confirmed profile still blocks: %v", out.TaxDraft)
	}
	if !strings.Contains(out.Sentence, "both the issue day and the return day") {
		t.Errorf("the saved convention does not read back in words: %q", out.Sentence)
	}
}

func TestTheDaysExplorerAnswersTheBoundaryQuestions(t *testing.T) {
	s, _ := testServer(t)
	type answer struct {
		Charge   rental.Charge `json:"charge"`
		StillOut bool          `json:"stillOut"`
	}
	cases := []struct {
		query    string
		wantDays int
	}{
		{"issuedOn=2026-03-02&returnedOn=2026-03-02", 1}, // same day
		{"issuedOn=2026-03-01&returnedOn=2026-03-11", 10},
		{"issuedOn=2028-02-28&returnedOn=2028-03-01", 2}, // over a leap day
		{"issuedOn=2026-01-25&returnedOn=2026-02-05", 11},
		{"issuedOn=2026-03-01&asOf=2026-03-10", 10}, // still out
	}
	for _, c := range cases {
		rec := doOn(t, s, "GET", "/api/days?qty=1&rate=2.50&rateUnit=day&"+c.query, nil)
		if rec.Code != http.StatusOK {
			t.Fatalf("%s: %d %s", c.query, rec.Code, rec.Body)
		}
		got := decode[answer](t, rec)
		if got.Charge.Days != c.wantDays {
			t.Errorf("%s: %d days, want %d", c.query, got.Charge.Days, c.wantDays)
		}
		if got.Charge.Basis == "" {
			t.Errorf("%s: no basis given", c.query)
		}
	}
	// A return before the issue, and a missing issue date, are refused.
	if rec := doOn(t, s, "GET", "/api/days?issuedOn=2026-03-10&returnedOn=2026-03-01", nil); rec.Code == http.StatusOK {
		t.Error("a return dated before the issue was priced")
	}
	if rec := doOn(t, s, "GET", "/api/days?returnedOn=2026-03-01", nil); rec.Code == http.StatusOK {
		t.Error("a hire with no issue date was priced")
	}
}

func TestAnItemOnTheLedgerCannotBeDroppedFromTheCatalogue(t *testing.T) {
	s, _ := testServer(t)
	seed(t, s)
	if rec := doOn(t, s, "POST", "/api/movement", map[string]any{
		"kind": "issue", "itemCode": "PROP-3M", "siteCode": "SITE-A", "qty": 1, "onDate": "2026-03-01",
	}); rec.Code != http.StatusOK {
		t.Fatal(rec.Body)
	}
	if rec := doOn(t, s, "DELETE", "/api/item?code=PROP-3M", nil); rec.Code != http.StatusConflict {
		t.Errorf("deleting an item on the ledger returned %d, want 409", rec.Code)
	}
	if rec := doOn(t, s, "DELETE", "/api/site?code=SITE-A", nil); rec.Code != http.StatusConflict {
		t.Errorf("deleting a site on the ledger returned %d, want 409", rec.Code)
	}
}

func TestThereIsNoEditOrDeleteRouteForTheLedger(t *testing.T) {
	s, _ := testServer(t)
	seed(t, s)
	if rec := doOn(t, s, "POST", "/api/movement", map[string]any{
		"kind": "issue", "itemCode": "PROP-3M", "siteCode": "SITE-A", "qty": 1, "onDate": "2026-03-01",
	}); rec.Code != http.StatusOK {
		t.Fatal(rec.Body)
	}
	for _, attempt := range []struct{ method, path string }{
		{"PUT", "/api/movement"},
		{"DELETE", "/api/movement?id=M-0001"},
		{"PATCH", "/api/movement"},
	} {
		rec := doOn(t, s, attempt.method, attempt.path, map[string]any{"qty": 99})
		if rec.Code == http.StatusOK {
			t.Errorf("%s %s succeeded; the ledger is append-only and has no edit or delete route", attempt.method, attempt.path)
		}
	}
}

func TestPhotographsAreStoredLocallyWithOpaqueNames(t *testing.T) {
	s, store := testServer(t)
	seed(t, s)

	// A one-pixel PNG.
	png := []byte{
		0x89, 'P', 'N', 'G', 0x0d, 0x0a, 0x1a, 0x0a,
		0, 0, 0, 0x0d, 'I', 'H', 'D', 'R',
		0, 0, 0, 1, 0, 0, 0, 1, 8, 6, 0, 0, 0, 0x1f, 0x15, 0xc4, 0x89,
		0, 0, 0, 0x0a, 'I', 'D', 'A', 'T', 0x78, 0x9c, 0x63, 0, 1, 0, 0, 5, 0, 1,
		0x0d, 0x0a, 0x2d, 0xb4, 0, 0, 0, 0, 'I', 'E', 'N', 'D', 0xae, 0x42, 0x60, 0x82,
	}
	req := httptest.NewRequest("POST", "/api/photo", bytes.NewReader(png))
	rec := httptest.NewRecorder()
	s.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("upload: %d %s", rec.Code, rec.Body)
	}
	id := decode[map[string]string](t, rec)["id"]
	if len(id) != 36 || !strings.HasSuffix(id, ".png") {
		t.Fatalf("the photograph was named %q; names must be opaque hex with nothing about the customer in them", id)
	}

	// It is readable back, and the folder is owner-only.
	rec = doOn(t, s, "GET", "/api/photo/"+id, nil)
	if rec.Code != http.StatusOK || rec.Header().Get("Content-Type") != "image/png" {
		t.Fatalf("read back: %d %s", rec.Code, rec.Header().Get("Content-Type"))
	}
	info, err := os.Stat(OpenPhotoStore(store.Path()).Dir())
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0o700 {
		t.Fatalf("the photo folder is mode %v, want 0700", info.Mode().Perm())
	}

	// It can be attached to an issue; a name the store did not produce cannot.
	if rec := doOn(t, s, "POST", "/api/movement", map[string]any{
		"kind": "issue", "itemCode": "PROP-3M", "siteCode": "SITE-A", "qty": 1,
		"onDate": "2026-03-01", "photos": []string{id},
	}); rec.Code != http.StatusOK {
		t.Fatalf("attaching a photograph: %d %s", rec.Code, rec.Body)
	}
	if rec := doOn(t, s, "POST", "/api/movement", map[string]any{
		"kind": "issue", "itemCode": "PROP-3M", "siteCode": "SITE-A", "qty": 1,
		"onDate": "2026-03-01", "photos": []string{"../../../etc/passwd"},
	}); rec.Code == http.StatusOK {
		t.Error("a path was accepted as a photograph reference")
	}
	for _, bad := range []string{"../../etc/passwd", "x.png", "0123.png", strings.Repeat("g", 32) + ".png"} {
		if rec := doOn(t, s, "GET", "/api/photo/"+bad, nil); rec.Code == http.StatusOK {
			t.Errorf("the photo store served %q", bad)
		}
	}

	// Anything that is not an image is refused whatever it claims to be.
	req = httptest.NewRequest("POST", "/api/photo", strings.NewReader("#!/bin/sh\nrm -rf /\n"))
	req.Header.Set("Content-Type", "image/png")
	rec = httptest.NewRecorder()
	s.ServeHTTP(rec, req)
	if rec.Code == http.StatusOK {
		t.Error("a shell script labelled image/png was stored as a photograph")
	}
}

func TestEveryResponseSetsTheProtectiveHeaders(t *testing.T) {
	s, _ := testServer(t)
	rec := doOn(t, s, "GET", "/api/state", nil)
	for header, want := range map[string]string{
		"X-Content-Type-Options": "nosniff",
		"Referrer-Policy":        "no-referrer",
		"Cache-Control":          "no-store",
	} {
		if got := rec.Header().Get(header); got != want {
			t.Errorf("%s = %q, want %q", header, got, want)
		}
	}
}
