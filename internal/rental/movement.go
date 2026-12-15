package rental

import (
	"fmt"
	"regexp"
	"sort"
	"strings"
	"time"
)

// Kind is what a movement records.
type Kind string

const (
	// KindIssue is material leaving the yard for a site. It carries the hire
	// rate and both penalty terms as they stood on the day it went out.
	KindIssue Kind = "issue"

	// KindReturn is material coming back, split between serviceable and
	// damaged. Damaged quantity never re-enters serviceable stock.
	KindReturn Kind = "return"

	// KindTransfer is material going from one site to another without coming
	// through the yard. The hire does not stop: the lots keep their original
	// issue date and rate and simply stand against the new site.
	KindTransfer Kind = "transfer"

	// KindCancel supersedes an earlier entry with nothing, for an entry made
	// twice or against the wrong site. It is not a delete: the original stays
	// in the file, visibly superseded, with the reason beside it.
	KindCancel Kind = "cancel"
)

// AllKinds is for the interface, which sets an explicit value on every option.
func AllKinds() []Kind { return []Kind{KindIssue, KindReturn, KindTransfer, KindCancel} }

// ParseKind refuses an unknown kind loudly.
func ParseKind(raw string) (Kind, error) {
	switch Kind(strings.TrimSpace(strings.ToLower(raw))) {
	case KindIssue:
		return KindIssue, nil
	case KindReturn:
		return KindReturn, nil
	case KindTransfer:
		return KindTransfer, nil
	case KindCancel:
		return KindCancel, nil
	}
	return "", fmt.Errorf("%q is not a movement this tool records: use issue, return, transfer or cancel", raw)
}

// Movement is one line of the register. The register is APPEND-ONLY: there is
// no edit path and no delete path anywhere in this tool, in the domain, in the
// API or in the interface. A mistake is corrected by appending a new entry
// that names and supersedes the old one, and both stay in the file.
//
// Two dates, never conflated:
//   - OnDate is the day the dealer asserts the movement happened — the date on
//     the challan or the gate pass. It is what the hire is counted from.
//   - RecordedAt is when this tool was told. It is set by the tool, not by the
//     form, and it is shown beside OnDate wherever they differ.
type Movement struct {
	ID         string    `json:"id"`
	Seq        int       `json:"seq"` // append order; the replay's tie-breaker
	Kind       Kind      `json:"kind"`
	OnDate     Date      `json:"onDate"`
	RecordedAt time.Time `json:"recordedAt"`

	ItemCode string `json:"itemCode"`
	SiteCode string `json:"siteCode"` // issue and return: the site. transfer: FROM.
	ToSite   string `json:"toSite"`   // transfer only: the destination.

	// Qty is the quantity issued, returned serviceable, or transferred.
	Qty int `json:"qty"`

	// DamagedQty is the part of a return that came back unserviceable. It
	// clears the outstanding balance — the material is back — and it is
	// counted into damaged stock, which this tool never adds to serviceable
	// stock and never issues again.
	DamagedQty int `json:"damagedQty"`

	// The terms as they stood at issue. Set on an issue only; the invoice
	// prices from these and not from the catalogue, so a rate changed in
	// August does not reprice material that went out in March.
	RateMinor Minor    `json:"rateMinor"`
	RateUnit  RateUnit `json:"rateUnit"`
	Shortage  Term     `json:"shortage"`
	Damage    Term     `json:"damage"`

	// Challan is the dealer's own delivery-challan or gate-pass number.
	Challan string `json:"challan"`

	// Photos are IDs in the local photo store — the condition of the material
	// as it left the yard, which is the evidence behind any later damage
	// claim. The photos never leave the machine.
	Photos []string `json:"photos"`

	Note string `json:"note"`

	// Supersedes is the ID of the entry this one corrects. Reason is why.
	Supersedes string `json:"supersedes"`
	Reason     string `json:"reason"`
}

// photoID is the shape the local photo store produces. Validating the shape
// stops anything that is not a name this tool generated — a path, a traversal,
// a URL — from reaching the file system.
var photoID = regexp.MustCompile(`^[0-9a-f]{32}\.(png|jpg|webp)$`)

// Dealer is who the invoice comes from. It is printed on the bill and nowhere
// else, and it never leaves the machine.
type Dealer struct {
	Name    string `json:"name"`
	Address string `json:"address"`
	TaxID   string `json:"taxId"` // GSTIN or TIN, the dealer's own, printed on the invoice
	Phone   string `json:"phone"`
}

// Register is everything this tool holds: the dealer's catalogue and terms,
// and the append-only movement ledger.
type Register struct {
	Dealer     Dealer        `json:"dealer"`
	Currency   Currency      `json:"currency"`
	Convention DayConvention `json:"convention"`
	Tax        TaxProfile    `json:"tax"`

	Items []Item `json:"items"`
	Sites []Site `json:"sites"`

	// Movements is append-only and never reordered. Seq is assigned on append
	// and is the tie-breaker when two movements share a date.
	Movements []Movement `json:"movements"`
	NextSeq   int        `json:"nextSeq"`
}

// New starts an empty register with the default conventions and an empty,
// unconfirmed tax profile.
func New() *Register {
	return &Register{
		Currency:   Currencies()[0],
		Convention: DefaultDayConvention(),
		Tax:        DefaultTaxProfile(),
		Items:      []Item{},
		Sites:      []Site{},
		Movements:  []Movement{},
		NextSeq:    1,
	}
}

// Normalise repairs a register loaded from a file written by an older build or
// edited by hand. It never changes a movement's quantities or dates: the
// ledger is the record, and a register whose movements do not replay is
// reported by Check rather than quietly fixed.
func (r *Register) Normalise() {
	if r.Items == nil {
		r.Items = []Item{}
	}
	if r.Sites == nil {
		r.Sites = []Site{}
	}
	if r.Movements == nil {
		r.Movements = []Movement{}
	}
	if r.Currency.Code == "" {
		r.Currency = Currencies()[0]
	}
	r.Convention = r.Convention.Normalise()
	if r.Tax.Label == "" {
		r.Tax.Label = "Tax"
	}
	for i := range r.Items {
		r.Items[i].Code = normaliseCode(r.Items[i].Code)
		if r.Items[i].RateUnit == "" {
			r.Items[i].RateUnit = PerDay
		}
	}
	for i := range r.Sites {
		r.Sites[i].Code = normaliseCode(r.Sites[i].Code)
	}
	for i := range r.Movements {
		r.Movements[i].ItemCode = normaliseCode(r.Movements[i].ItemCode)
		r.Movements[i].SiteCode = normaliseCode(r.Movements[i].SiteCode)
		r.Movements[i].ToSite = normaliseCode(r.Movements[i].ToSite)
		if r.Movements[i].Photos == nil {
			r.Movements[i].Photos = []string{}
		}
		if r.Movements[i].Seq >= r.NextSeq {
			r.NextSeq = r.Movements[i].Seq + 1
		}
	}
	if r.NextSeq < 1 {
		r.NextSeq = 1
	}
}

// ---------- the catalogue ----------

// Item finds an item by code. The second result is false when the code is not
// in the catalogue, and every caller surfaces that rather than treating an
// unknown item as a zero-rate one.
func (r *Register) Item(code string) (Item, bool) {
	want := normaliseCode(code)
	for _, item := range r.Items {
		if item.Code == want {
			return item, true
		}
	}
	return Item{}, false
}

// Site finds a site by code.
func (r *Register) Site(code string) (Site, bool) {
	want := normaliseCode(code)
	for _, site := range r.Sites {
		if site.Code == want {
			return site, true
		}
	}
	return Site{}, false
}

// PutItem adds or replaces a catalogue item. The catalogue is settings, not the
// ledger: it may be edited, and editing it cannot change a past bill because
// every issue carries its own copy of the terms.
func (r *Register) PutItem(in Item) (Item, error) {
	in.Code = normaliseCode(in.Code)
	in.Name = strings.TrimSpace(in.Name)
	in.Unit = strings.TrimSpace(in.Unit)
	if in.Unit == "" {
		in.Unit = "no."
	}
	unit, err := ParseRateUnit(string(in.RateUnit))
	if err != nil {
		return Item{}, err
	}
	in.RateUnit = unit
	if err := in.Validate(); err != nil {
		return Item{}, err
	}
	for i := range r.Items {
		if r.Items[i].Code == in.Code {
			r.Items[i] = in
			return in, nil
		}
	}
	r.Items = append(r.Items, in)
	sort.SliceStable(r.Items, func(a, b int) bool { return r.Items[a].Code < r.Items[b].Code })
	return in, nil
}

// PutSite adds or replaces a site.
func (r *Register) PutSite(in Site) (Site, error) {
	in.Code = normaliseCode(in.Code)
	in.Name = strings.TrimSpace(in.Name)
	if err := in.Validate(); err != nil {
		return Site{}, err
	}
	for i := range r.Sites {
		if r.Sites[i].Code == in.Code {
			r.Sites[i] = in
			return in, nil
		}
	}
	r.Sites = append(r.Sites, in)
	sort.SliceStable(r.Sites, func(a, b int) bool { return r.Sites[a].Code < r.Sites[b].Code })
	return in, nil
}

// RemoveItem and RemoveSite take a code out of the CATALOGUE only, and refuse
// while the ledger still references it. The ledger is never touched: material
// that went out stays on the register for ever.
func (r *Register) RemoveItem(code string) error {
	want := normaliseCode(code)
	for _, m := range r.Movements {
		if m.ItemCode == want {
			return fmt.Errorf("item %s appears on the register (entry %s) and cannot be removed from the catalogue; the ledger is append-only", want, m.ID)
		}
	}
	for i := range r.Items {
		if r.Items[i].Code == want {
			r.Items = append(r.Items[:i], r.Items[i+1:]...)
			return nil
		}
	}
	return fmt.Errorf("no item %s is in the catalogue", want)
}

// RemoveSite takes a site out of the catalogue, refusing while it is on the
// ledger.
func (r *Register) RemoveSite(code string) error {
	want := normaliseCode(code)
	for _, m := range r.Movements {
		if m.SiteCode == want || m.ToSite == want {
			return fmt.Errorf("site %s appears on the register (entry %s) and cannot be removed from the catalogue; the ledger is append-only", want, m.ID)
		}
	}
	for i := range r.Sites {
		if r.Sites[i].Code == want {
			r.Sites = append(r.Sites[:i], r.Sites[i+1:]...)
			return nil
		}
	}
	return fmt.Errorf("no site %s is in the catalogue", want)
}

// ---------- the ledger ----------

// Find returns the movement with this ID.
func (r *Register) Find(id string) (Movement, bool) {
	for _, m := range r.Movements {
		if m.ID == id {
			return m, true
		}
	}
	return Movement{}, false
}

// SupersededIDs is the set of entries that a later entry has replaced. They
// stay in the file and are shown struck through in the interface; the replay
// skips them.
func (r *Register) SupersededIDs() map[string]string {
	out := map[string]string{}
	for _, m := range r.Movements {
		if m.Supersedes != "" {
			out[m.Supersedes] = m.ID
		}
	}
	return out
}

// Effective is the ledger with superseded entries and the cancel markers
// themselves removed, in replay order: by asserted date, then by append
// sequence. Everything derived in this tool — every balance, every day count,
// every invoice line — comes from replaying this and from nothing else. There
// is no stored outstanding figure anywhere in the data file.
func (r *Register) Effective() []Movement {
	superseded := r.SupersededIDs()
	out := make([]Movement, 0, len(r.Movements))
	for _, m := range r.Movements {
		if _, gone := superseded[m.ID]; gone {
			continue
		}
		if m.Kind == KindCancel {
			continue
		}
		out = append(out, m)
	}
	sort.SliceStable(out, func(a, b int) bool {
		if !out[a].OnDate.Equal(out[b].OnDate) {
			return out[a].OnDate.Before(out[b].OnDate)
		}
		return out[a].Seq < out[b].Seq
	})
	return out
}

// Append validates a movement against the catalogue and against the whole
// ledger — by replaying it — and appends it only if the result reconciles.
// Nothing is half-applied: a refused entry leaves the register untouched.
//
// `today` is passed in rather than read here, so the rule that a movement
// cannot be dated in the future is testable.
func (r *Register) Append(in Movement, today Date) (Movement, error) {
	kind, err := ParseKind(string(in.Kind))
	if err != nil {
		return Movement{}, err
	}
	in.Kind = kind
	in.ItemCode = normaliseCode(in.ItemCode)
	in.SiteCode = normaliseCode(in.SiteCode)
	in.ToSite = normaliseCode(in.ToSite)
	in.Challan = strings.TrimSpace(in.Challan)
	in.Note = strings.TrimSpace(in.Note)
	in.Reason = strings.TrimSpace(in.Reason)
	in.Supersedes = strings.TrimSpace(in.Supersedes)
	if in.Photos == nil {
		in.Photos = []string{}
	}

	if err := r.validateCorrection(in); err != nil {
		return Movement{}, err
	}
	if err := r.validateShape(&in, today); err != nil {
		return Movement{}, err
	}

	in.ID = fmt.Sprintf("M-%04d", r.NextSeq)
	in.Seq = r.NextSeq
	in.RecordedAt = time.Now().UTC().Truncate(time.Second)

	// Replay the whole ledger with the candidate in it. A return bigger than
	// what is out, a transfer of material that is not there, a correction that
	// would take a past balance below nought: all refused here, before the
	// entry is kept, so the file on disk always reconciles.
	candidate := append(append([]Movement{}, r.Movements...), in)
	trial := *r
	trial.Movements = candidate
	if _, err := trial.Replay(today); err != nil {
		return Movement{}, err
	}

	r.Movements = candidate
	r.NextSeq++
	return in, nil
}

// validateCorrection checks the supersede link. A correction may only replace
// an entry that exists, that is not itself, and that nothing else has already
// replaced — otherwise two corrections of the same entry would both apply and
// the ledger would stop being a chain.
func (r *Register) validateCorrection(in Movement) error {
	if in.Supersedes == "" {
		if in.Kind == KindCancel {
			return fmt.Errorf("a cancellation has to name the entry it cancels")
		}
		return nil
	}
	target, ok := r.Find(in.Supersedes)
	if !ok {
		return fmt.Errorf("there is no entry %s on this register to correct", in.Supersedes)
	}
	if replacement, gone := r.SupersededIDs()[in.Supersedes]; gone {
		return fmt.Errorf("entry %s has already been corrected by %s; correct that one instead", in.Supersedes, replacement)
	}
	if in.Kind != KindCancel && in.Kind != target.Kind {
		return fmt.Errorf("entry %s is a %s; a correction has to be the same kind of entry, or a cancellation", target.ID, target.Kind)
	}
	if strings.TrimSpace(in.Reason) == "" {
		return fmt.Errorf("a correction has to say why, so the register shows the reason beside the entry it replaced")
	}
	return nil
}

// validateShape checks one movement on its own: real item, real site, a date
// that is not in the future, and quantities that make sense for its kind.
func (r *Register) validateShape(in *Movement, today Date) error {
	if in.Kind == KindCancel {
		// A cancellation carries no quantities of its own; it points at an
		// entry. Its date is the day the dealer noticed.
		if in.OnDate.Zero() {
			in.OnDate = today
		}
		if in.OnDate.After(today) {
			return fmt.Errorf("a cancellation cannot be dated %s, which is in the future", in.OnDate)
		}
		in.Qty, in.DamagedQty = 0, 0
		return nil
	}

	item, ok := r.Item(in.ItemCode)
	if !ok {
		return fmt.Errorf("there is no item %q in the catalogue — add it under Catalogue first, so the register never holds a code nothing can price", in.ItemCode)
	}
	if _, ok := r.Site(in.SiteCode); !ok {
		return fmt.Errorf("there is no site %q in the catalogue — add it under Catalogue first", in.SiteCode)
	}
	if in.OnDate.Zero() {
		return fmt.Errorf("a %s needs the date it happened — the date on the challan, not today", in.Kind)
	}
	if in.OnDate.After(today) {
		return fmt.Errorf("a %s cannot be dated %s, which is in the future; record it on the day it happens", in.Kind, in.OnDate)
	}
	if in.Qty < 0 || in.DamagedQty < 0 {
		return fmt.Errorf("a quantity cannot be negative")
	}
	if in.Qty > MaxQty || in.DamagedQty > MaxQty {
		return fmt.Errorf("a quantity of %d is larger than this tool will handle", max(in.Qty, in.DamagedQty))
	}
	for _, id := range in.Photos {
		if !photoID.MatchString(id) {
			return fmt.Errorf("%q is not a photo this tool stored", id)
		}
	}

	switch in.Kind {
	case KindIssue:
		if in.Qty < 1 {
			return fmt.Errorf("an issue needs a quantity of at least one")
		}
		if in.DamagedQty != 0 {
			return fmt.Errorf("an issue has no damaged quantity; material goes out serviceable or it does not go out")
		}
		in.ToSite = ""
		// Freeze the terms. A rate typed on the form wins — a one-off rate for
		// one site — and otherwise the catalogue's current rate is copied.
		if in.RateUnit == "" && in.RateMinor == 0 {
			in.RateMinor, in.RateUnit = item.RateMinor, item.RateUnit
		}
		unit, err := ParseRateUnit(string(in.RateUnit))
		if err != nil {
			return fmt.Errorf("issue of %s: %w", in.ItemCode, err)
		}
		in.RateUnit = unit
		if in.RateMinor < 0 || in.RateMinor > MaxMinor {
			return fmt.Errorf("issue of %s: the hire rate is outside what this tool will handle", in.ItemCode)
		}
		if in.Shortage == (Term{}) {
			in.Shortage = item.Shortage
		}
		if in.Damage == (Term{}) {
			in.Damage = item.Damage
		}
		if err := in.Shortage.Validate("shortage"); err != nil {
			return err
		}
		if err := in.Damage.Validate("damage"); err != nil {
			return err
		}
	case KindReturn:
		if in.Qty+in.DamagedQty < 1 {
			return fmt.Errorf("a return needs a quantity: serviceable, damaged, or both")
		}
		in.ToSite = ""
		in.RateMinor, in.RateUnit = 0, ""
		in.Shortage, in.Damage = Term{}, Term{}
	case KindTransfer:
		if in.Qty < 1 {
			return fmt.Errorf("a transfer needs a quantity of at least one")
		}
		if in.DamagedQty != 0 {
			return fmt.Errorf("a transfer has no damaged quantity; record the damage as a return at the site it came back to")
		}
		if _, ok := r.Site(in.ToSite); !ok {
			return fmt.Errorf("there is no site %q in the catalogue to transfer to", in.ToSite)
		}
		if in.ToSite == in.SiteCode {
			return fmt.Errorf("a transfer needs two different sites")
		}
		in.RateMinor, in.RateUnit = 0, ""
		in.Shortage, in.Damage = Term{}, Term{}
	}
	return nil
}
