package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/sreenivas-sadhu-prabhakara/formworkreturn-formwork-scaffolding/internal/rental"
)

func tempStore(t *testing.T) *Store {
	t.Helper()
	path := filepath.Join(t.TempDir(), "register.json")
	store, err := OpenStore(path)
	if err != nil {
		t.Fatal(err)
	}
	return store
}

func TestAnAbsentDataFileIsAnEmptyRegisterAndNothingIsWritten(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "register.json")
	if _, err := OpenStore(path); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatal("opening the tool created the data file; looking at it must leave nothing behind")
	}
}

func TestTheRegisterRoundTripsThroughTheFile(t *testing.T) {
	store := tempStore(t)
	if err := store.Write(func(r *rental.Register) error {
		if _, err := r.PutItem(rental.Item{Code: "PROP-3M", Name: "Prop", Unit: "no.", RateMinor: 250, RateUnit: rental.PerDay}); err != nil {
			return err
		}
		if _, err := r.PutSite(rental.Site{Code: "SITE-A", Name: "Site A"}); err != nil {
			return err
		}
		_, err := r.Append(rental.Movement{
			Kind: rental.KindIssue, ItemCode: "PROP-3M", SiteCode: "SITE-A", Qty: 40,
			OnDate: rental.MustParseDate("2026-03-01"),
		}, rental.MustParseDate("2030-01-01"))
		return err
	}); err != nil {
		t.Fatal(err)
	}

	info, err := os.Stat(store.Path())
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0o600 {
		t.Fatalf("the data file is mode %v; a dealer's customers and sites are readable by the owner and nobody else", info.Mode().Perm())
	}

	reopened, err := OpenStore(store.Path())
	if err != nil {
		t.Fatal(err)
	}
	reopened.Read(func(r *rental.Register) {
		if len(r.Movements) != 1 || r.Movements[0].Qty != 40 {
			t.Fatalf("the ledger did not survive the round trip: %+v", r.Movements)
		}
		if r.NextSeq != 2 {
			t.Fatalf("the next entry number came back as %d, want 2", r.NextSeq)
		}
		rows, err := r.Outstanding(rental.MustParseDate("2026-03-10"))
		if err != nil {
			t.Fatal(err)
		}
		if len(rows) != 1 || rows[0].Qty != 40 {
			t.Fatalf("the balance did not replay after reloading: %+v", rows)
		}
	})
}

func TestNoBalanceIsStoredInTheFile(t *testing.T) {
	store := tempStore(t)
	if err := store.Write(func(r *rental.Register) error {
		if _, err := r.PutItem(rental.Item{Code: "P", Name: "Prop", Unit: "no.", RateMinor: 1, RateUnit: rental.PerDay}); err != nil {
			return err
		}
		if _, err := r.PutSite(rental.Site{Code: "S", Name: "Site"}); err != nil {
			return err
		}
		_, err := r.Append(rental.Movement{
			Kind: rental.KindIssue, ItemCode: "P", SiteCode: "S", Qty: 5,
			OnDate: rental.MustParseDate("2026-03-01"),
		}, rental.MustParseDate("2030-01-01"))
		return err
	}); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(store.Path())
	if err != nil {
		t.Fatal(err)
	}
	var shape map[string]json.RawMessage
	if err := json.Unmarshal(raw, &shape); err != nil {
		t.Fatal(err)
	}
	for _, forbidden := range []string{"outstanding", "balances", "balance", "total"} {
		if _, found := shape[forbidden]; found {
			t.Errorf("the data file holds a %q field; every balance in this tool is derived by replaying the ledger", forbidden)
		}
	}
	for _, want := range []string{"movements", "items", "sites", "convention", "tax"} {
		if _, found := shape[want]; !found {
			t.Errorf("the data file has no %q", want)
		}
	}
}

func TestARefusedWriteSavesNothing(t *testing.T) {
	store := tempStore(t)
	err := store.Write(func(r *rental.Register) error {
		_, err := r.PutItem(rental.Item{Code: "", Name: "no code"})
		return err
	})
	if err == nil {
		t.Fatal("an item with no code was accepted")
	}
	if _, err := os.Stat(store.Path()); !os.IsNotExist(err) {
		t.Fatal("a refused write created the data file")
	}
}

func TestARegisterThatDoesNotReconcileFailsAtStartup(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "broken.json")
	// A hand-edited file: 10 returned against 5 issued.
	broken := `{
	  "items": [{"code":"P","name":"Prop","unit":"no.","rateMinor":100,"rateUnit":"day"}],
	  "sites": [{"code":"S","name":"Site"}],
	  "movements": [
	    {"id":"M-0001","seq":1,"kind":"issue","onDate":"2026-03-01","itemCode":"P","siteCode":"S","qty":5,"rateMinor":100,"rateUnit":"day"},
	    {"id":"M-0002","seq":2,"kind":"return","onDate":"2026-03-05","itemCode":"P","siteCode":"S","qty":10}
	  ],
	  "nextSeq": 3
	}`
	if err := os.WriteFile(path, []byte(broken), 0o600); err != nil {
		t.Fatal(err)
	}
	_, err := OpenStore(path)
	if err == nil {
		t.Fatal("a register that does not reconcile opened quietly; it must fail loudly rather than show balances that do not add up")
	}
	if !strings.Contains(err.Error(), "reconcile") {
		t.Errorf("the failure does not say what is wrong: %v", err)
	}
}

func TestAMalformedDataFileFailsRatherThanStartingEmpty(t *testing.T) {
	path := filepath.Join(t.TempDir(), "junk.json")
	if err := os.WriteFile(path, []byte("{not json"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := OpenStore(path); err == nil {
		t.Fatal("a corrupt data file opened as an empty register; that silently loses a dealer's whole ledger")
	}
}
