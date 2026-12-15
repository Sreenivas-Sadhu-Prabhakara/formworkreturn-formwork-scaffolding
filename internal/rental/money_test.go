package rental

import "testing"

func TestDivRoundHalfUpAwayFromZero(t *testing.T) {
	cases := []struct {
		num, den, want int64
	}{
		{15, 30, 1},   // exactly a half rounds up, not to even
		{45, 30, 2},   // 1.5 -> 2
		{75, 30, 3},   // 2.5 -> 3
		{14, 30, 0},   // 0.466
		{16, 30, 1},   // 0.533
		{700, 30, 23}, // 23.33
		{1000, 7, 143},
		{-15, 30, -1}, // away from zero
		{-45, 30, -2},
		{-14, 30, 0},
		{100, 1, 100},
		{0, 30, 0},
	}
	for _, c := range cases {
		got, err := DivRoundHalfUp(c.num, c.den)
		if err != nil {
			t.Fatalf("%d/%d: %v", c.num, c.den, err)
		}
		if got != c.want {
			t.Errorf("%d/%d: got %d, want %d (half up away from zero)", c.num, c.den, got, c.want)
		}
	}
	if _, err := DivRoundHalfUp(1, 0); err == nil {
		t.Fatal("dividing by nought days must be an error, not a zero amount")
	}
}

func TestParseMinorIsExactAndRefusesSubMinorPrecision(t *testing.T) {
	cases := []struct {
		raw  string
		want Minor
	}{
		{"0", 0},
		{"", 0},
		{"1", 100},
		{"1.5", 150},
		{"1.05", 105},
		{"1250", 125000},
		{"1,250.50", 125050},
		{"₹1,250.50", 125050},
		{"₱  99.99", 9999},
		{"0.01", 1},
		{"-2.50", -250},
	}
	for _, c := range cases {
		got, err := ParseMinor(c.raw)
		if err != nil {
			t.Fatalf("ParseMinor(%q): %v", c.raw, err)
		}
		if got != c.want {
			t.Errorf("ParseMinor(%q) = %d, want %d", c.raw, got, c.want)
		}
	}
	for _, raw := range []string{"12.345", "abc", "1.2.3", "99999999999999999999"} {
		if _, err := ParseMinor(raw); err == nil {
			t.Errorf("ParseMinor(%q) was accepted; a rate this tool cannot hold exactly must be refused at the form", raw)
		}
	}
}

func TestMinorPrintsTwoPlaces(t *testing.T) {
	cases := map[Minor]string{0: "0.00", 1: "0.01", 100: "1.00", 12345: "123.45", -250: "-2.50", 1000000: "10000.00"}
	for in, want := range cases {
		if got := in.String(); got != want {
			t.Errorf("Minor(%d) printed %q, want %q", in, got, want)
		}
	}
}

func TestBasisPointsPercent(t *testing.T) {
	cases := map[int64]string{0: "0", 1800: "18", 1250: "12.5", 500: "5", 1205: "12.05", 10000: "100"}
	for in, want := range cases {
		if got := BasisPointsPercent(in); got != want {
			t.Errorf("BasisPointsPercent(%d) = %q, want %q", in, got, want)
		}
	}
}

func TestParseCurrencyRefusesAnythingElse(t *testing.T) {
	if _, err := ParseCurrency("USD"); err == nil {
		t.Fatal("an unknown currency must be refused, not defaulted; a register billed in the wrong money is worse than one that will not open")
	}
	c, err := ParseCurrency("php")
	if err != nil || c.Minor != "centavos" {
		t.Fatalf("got %+v %v", c, err)
	}
}
