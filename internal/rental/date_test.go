package rental

import (
	"encoding/json"
	"testing"
	"time"
)

func TestParseDateRejectsDaysThatDoNotExist(t *testing.T) {
	for _, raw := range []string{"2027-02-29", "2026-02-30", "2026-13-01", "2026-04-31", "26-01-01", "2026/01/01"} {
		if _, err := ParseDate(raw); err == nil {
			t.Fatalf("ParseDate(%q) was accepted; a date that does not exist must be refused, not normalised into the next month", raw)
		}
	}
	if _, err := ParseDate("2028-02-29"); err != nil {
		t.Fatalf("2028-02-29 is a real leap day and must parse: %v", err)
	}
	empty, err := ParseDate("  ")
	if err != nil || !empty.Zero() {
		t.Fatalf("an empty date means not recorded, got %v %v", empty, err)
	}
}

func TestDaysUntilCrossesALeapDayExactly(t *testing.T) {
	cases := []struct {
		from, to string
		want     int
	}{
		{"2028-02-28", "2028-03-01", 2}, // through 29 February
		{"2027-02-28", "2027-03-01", 1}, // no leap day
		{"2028-01-01", "2029-01-01", 366},
		{"2027-01-01", "2028-01-01", 365},
		{"2026-03-14", "2026-03-14", 0},
	}
	for _, c := range cases {
		got := MustParseDate(c.from).DaysUntil(MustParseDate(c.to))
		if got != c.want {
			t.Errorf("%s to %s: got %d days, want %d", c.from, c.to, got, c.want)
		}
	}
}

func TestDaysInMonthKnowsFebruary(t *testing.T) {
	cases := map[string]int{
		"2028-02-10": 29, // leap year
		"2027-02-10": 28,
		"2026-01-31": 31,
		"2026-04-05": 30,
		"2100-02-01": 28, // a century that is not a leap year
		"2000-02-01": 29, // a century that is
	}
	for raw, want := range cases {
		if got := MustParseDate(raw).DaysInMonth(); got != want {
			t.Errorf("%s: got %d days in the month, want %d", raw, got, want)
		}
	}
}

func TestAddMonthsClampsRatherThanSpilling(t *testing.T) {
	cases := []struct{ from, want string }{
		{"2026-01-31", "2026-02-28"}, // not 3 March
		{"2028-01-31", "2028-02-29"}, // leap February
		{"2026-01-30", "2026-02-28"},
		{"2026-03-31", "2026-04-30"},
		{"2026-01-15", "2026-02-15"},
		{"2026-12-31", "2027-01-31"},
	}
	for _, c := range cases {
		if got := MustParseDate(c.from).AddMonthsClamped(1).String(); got != c.want {
			t.Errorf("%s plus one month: got %s, want %s", c.from, got, c.want)
		}
	}
}

func TestDateRoundTripsThroughJSONAsAnISOString(t *testing.T) {
	raw, err := json.Marshal(NewDate(2026, time.March, 14))
	if err != nil || string(raw) != `"2026-03-14"` {
		t.Fatalf("marshalled to %s (%v); the interface's date input needs the ISO string", raw, err)
	}
	raw, _ = json.Marshal(Date{})
	if string(raw) != `""` {
		t.Fatalf("the zero date marshalled to %s; it must be empty, not 0000-00-00", raw)
	}
	var back Date
	if err := json.Unmarshal([]byte(`{"year":2026,"month":3,"day":14}`), &back); err != nil {
		t.Fatalf("a date written by an older build must still load: %v", err)
	}
	if back.String() != "2026-03-14" {
		t.Fatalf("got %s from the object form", back)
	}
	if err := json.Unmarshal([]byte(`"2027-02-29"`), &back); err == nil {
		t.Fatal("a data file holding an impossible date must fail loudly, not load as 1 March")
	}
}
