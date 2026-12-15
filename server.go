package main

import (
	"encoding/json"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"strings"

	"github.com/sreenivas-sadhu-prabhakara/formworkreturn-formwork-scaffolding/internal/rental"
)

// maxBodyBytes caps every JSON request body. The interface never sends
// anything large; photographs go through their own endpoint with its own cap.
const maxBodyBytes = 1 << 20 // 1 MiB

// Server wires the local web interface and the JSON API over one Store.
// Everything is same-origin: the interface is served from the binary and talks
// to /api on the same loopback address. There is no other origin involved and
// no outbound request of any kind.
type Server struct {
	store  *Store
	photos *PhotoStore
	ui     fs.FS
	mux    *http.ServeMux
}

// NewServer builds the router.
func NewServer(store *Store, photos *PhotoStore, ui fs.FS) *Server {
	s := &Server{store: store, photos: photos, ui: ui, mux: http.NewServeMux()}
	s.routes()
	return s
}

func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	// A local tool still sets the headers that stop a stray page in another
	// tab from reading a dealer's customers.
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Referrer-Policy", "no-referrer")
	w.Header().Set("Cache-Control", "no-store")
	s.mux.ServeHTTP(w, r)
}

func (s *Server) routes() {
	s.mux.Handle("GET /", http.FileServerFS(s.ui))

	s.mux.HandleFunc("GET /api/state", s.handleState)
	s.mux.HandleFunc("GET /api/outstanding", s.handleOutstanding)
	s.mux.HandleFunc("GET /api/stock", s.handleStock)
	s.mux.HandleFunc("GET /api/ledger", s.handleLedger)
	s.mux.HandleFunc("GET /api/bill", s.handleBill)
	s.mux.HandleFunc("GET /api/days", s.handleDays)
	s.mux.HandleFunc("GET /api/ledger.csv", s.handleLedgerCSV)
	s.mux.HandleFunc("GET /api/bill.csv", s.handleBillCSV)
	s.mux.HandleFunc("GET /api/photo/{id}", s.handlePhoto)

	s.mux.HandleFunc("POST /api/movement", s.handleAppend)
	s.mux.HandleFunc("POST /api/photo", s.handleUploadPhoto)
	s.mux.HandleFunc("PUT /api/item", s.handlePutItem)
	s.mux.HandleFunc("DELETE /api/item", s.handleDeleteItem)
	s.mux.HandleFunc("PUT /api/site", s.handlePutSite)
	s.mux.HandleFunc("DELETE /api/site", s.handleDeleteSite)
	s.mux.HandleFunc("PUT /api/settings", s.handlePutSettings)
}

// ---------- reads ----------

type stateResponse struct {
	Today      Date                 `json:"today"`
	DataFile   string               `json:"dataFile"`
	PhotoDir   string               `json:"photoDir"`
	Dealer     rental.Dealer        `json:"dealer"`
	Currency   rental.Currency      `json:"currency"`
	Currencies []rental.Currency    `json:"currencies"`
	Convention rental.DayConvention `json:"convention"`
	Sentence   string               `json:"conventionSentence"`
	Matching   string               `json:"returnMatching"`
	Tax        rental.TaxProfile    `json:"tax"`
	TaxDraft   []string             `json:"taxBlockers"`
	Items      []rental.Item        `json:"items"`
	Sites      []rental.Site        `json:"sites"`
	Movements  []rental.Movement    `json:"movements"`
	Superseded map[string]string    `json:"superseded"`
	RateUnits  []rental.RateUnit    `json:"rateUnits"`
	Defaults   rental.DayConvention `json:"defaults"`
	// Trouble is set when the ledger will not replay. Nothing derived is
	// shown while it is set: a broken register reports itself loudly rather
	// than displaying balances that do not add up.
	Trouble string `json:"trouble"`
}

// Date is an alias so the response type reads plainly.
type Date = rental.Date

func (s *Server) handleState(w http.ResponseWriter, r *http.Request) {
	asOf, err := asOfParam(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	out := stateResponse{
		Today: rental.Today(), DataFile: s.store.Path(), PhotoDir: s.photos.Dir(),
		Currencies: rental.Currencies(), Matching: rental.ReturnMatching,
		RateUnits: rental.AllRateUnits(), Defaults: rental.DefaultDayConvention(),
		Items: []rental.Item{}, Sites: []rental.Site{}, Movements: []rental.Movement{},
	}
	s.store.Read(func(reg *rental.Register) {
		out.Dealer, out.Currency, out.Convention, out.Tax = reg.Dealer, reg.Currency, reg.Convention, reg.Tax
		out.Sentence = reg.Convention.Sentence()
		out.TaxDraft = reg.Tax.Blockers()
		out.Items = append(out.Items, reg.Items...)
		out.Sites = append(out.Sites, reg.Sites...)
		out.Movements = append(out.Movements, reg.Movements...)
		out.Superseded = reg.SupersededIDs()
		if _, err := reg.Replay(asOf); err != nil {
			out.Trouble = err.Error()
		}
	})
	if out.TaxDraft == nil {
		out.TaxDraft = []string{}
	}
	writeJSON(w, http.StatusOK, out)
}

type outstandingResponse struct {
	AsOf  Date                    `json:"asOf"`
	Site  string                  `json:"site"`
	Rows  []rental.OutstandingRow `json:"rows"`
	Total int                     `json:"totalUnits"`
	// Entries is how many movements the answer was derived from. An empty
	// board with nought entries means nothing has been issued; an empty board
	// with entries means everything came back. The two are different answers
	// and the interface says which one it is.
	Entries int `json:"entries"`
}

func (s *Server) handleOutstanding(w http.ResponseWriter, r *http.Request) {
	asOf, err := asOfParam(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	site := normalise(r.URL.Query().Get("site"))
	out := outstandingResponse{AsOf: asOf, Site: site, Rows: []rental.OutstandingRow{}}
	var fail error
	s.store.Read(func(reg *rental.Register) {
		rows, err := reg.Outstanding(asOf)
		if err != nil {
			fail = err
			return
		}
		for _, row := range rows {
			if site != "" && row.SiteCode != site {
				continue
			}
			out.Rows = append(out.Rows, row)
			out.Total += row.Qty
		}
		out.Entries = len(reg.Effective())
	})
	if fail != nil {
		writeError(w, http.StatusConflict, fail)
		return
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) handleStock(w http.ResponseWriter, r *http.Request) {
	asOf, err := asOfParam(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	out := struct {
		AsOf Date           `json:"asOf"`
		Rows []rental.Stock `json:"rows"`
		Note string         `json:"note"`
	}{AsOf: asOf, Rows: []rental.Stock{},
		Note: "Material returned damaged is counted out of serviceable stock and this tool never puts it back. A repaired item re-enters by raising the owned quantity, which is your decision to make."}
	var fail error
	s.store.Read(func(reg *rental.Register) {
		rows, err := reg.StockAt(asOf)
		if err != nil {
			fail = err
			return
		}
		out.Rows = append(out.Rows, rows...)
	})
	if fail != nil {
		writeError(w, http.StatusConflict, fail)
		return
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) handleLedger(w http.ResponseWriter, r *http.Request) {
	asOf, err := asOfParam(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	var out rental.Ledger
	var fail error
	s.store.Read(func(reg *rental.Register) {
		out, fail = reg.Replay(asOf)
	})
	if fail != nil {
		writeError(w, http.StatusConflict, fail)
		return
	}
	writeJSON(w, http.StatusOK, out)
}

// bill reads the window from the query and derives the invoice.
func (s *Server) bill(r *http.Request) (rental.Invoice, error) {
	query := r.URL.Query()
	from, err := rental.ParseDate(query.Get("from"))
	if err != nil {
		return rental.Invoice{}, err
	}
	to, err := rental.ParseDate(query.Get("to"))
	if err != nil {
		return rental.Invoice{}, err
	}
	asOf, err := asOfParam(r)
	if err != nil {
		return rental.Invoice{}, err
	}
	claim := query.Get("claimShortage") == "true"

	var out rental.Invoice
	var fail error
	s.store.Read(func(reg *rental.Register) {
		out, fail = reg.Bill(query.Get("site"), from, to, asOf, claim)
	})
	return out, fail
}

func (s *Server) handleBill(w http.ResponseWriter, r *http.Request) {
	inv, err := s.bill(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	writeJSON(w, http.StatusOK, inv)
}

// handleDays prices one hypothetical hire, so the dealer can see exactly what
// their own day-counting convention does to a span before they quote it. It is
// the boundary explorer: same-day in and out, a return on the issue date, a
// hire over a month end, a hire over a leap day.
func (s *Server) handleDays(w http.ResponseWriter, r *http.Request) {
	query := r.URL.Query()
	issued, err := rental.ParseDate(query.Get("issuedOn"))
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	if issued.Zero() {
		writeError(w, http.StatusBadRequest, fmt.Errorf("a hire needs an issue date"))
		return
	}
	returned, err := rental.ParseDate(query.Get("returnedOn"))
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	if !returned.Zero() && returned.Before(issued) {
		writeError(w, http.StatusBadRequest, fmt.Errorf("a return on %s is before the issue on %s", returned, issued))
		return
	}
	qty, err := intParam(query.Get("qty"), 1)
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	rate, err := rental.ParseMinor(query.Get("rate"))
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	unit, err := rental.ParseRateUnit(orDefault(query.Get("rateUnit"), string(rental.PerDay)))
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	asOf, err := asOfParam(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}

	seg := rental.Segment{
		ItemCode: "—", Qty: qty, From: issued, OriginIssuedOn: issued,
		Start: rental.StartIssue, End: rental.EndOpen,
		RateMinor: rate, RateUnit: unit,
	}
	if !returned.Zero() {
		seg.To, seg.End = returned, rental.EndReturned
	}
	var charge rental.Charge
	var conv rental.DayConvention
	var fail error
	s.store.Read(func(reg *rental.Register) {
		conv = reg.Convention
		charge, fail = rental.HireCharge(seg, asOf, conv)
	})
	if fail != nil {
		writeError(w, http.StatusBadRequest, fail)
		return
	}
	writeJSON(w, http.StatusOK, struct {
		Charge     rental.Charge        `json:"charge"`
		Convention rental.DayConvention `json:"convention"`
		Sentence   string               `json:"conventionSentence"`
		StillOut   bool                 `json:"stillOut"`
	}{charge, conv, conv.Sentence(), returned.Zero()})
}

func (s *Server) handleLedgerCSV(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	w.Header().Set("Content-Disposition", `attachment; filename="hire-register.csv"`)
	// The status line goes out with the first byte, so a write that fails
	// part-way can only stop. Nothing is lost: an export does not touch the
	// data file and the dealer simply downloads it again.
	s.store.Read(func(reg *rental.Register) {
		_ = rental.WriteLedgerCSV(w, reg)
	})
}

func (s *Server) handleBillCSV(w http.ResponseWriter, r *http.Request) {
	inv, err := s.bill(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	name := "rental-bill.csv"
	if inv.Draft {
		name = "rental-bill-DRAFT.csv"
	}
	// The site code is the dealer's own and could name a customer, so it does
	// not go in the filename.
	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	w.Header().Set("Content-Disposition", `attachment; filename="`+name+`"`)
	_ = rental.WriteInvoiceCSV(w, inv)
}

func (s *Server) handlePhoto(w http.ResponseWriter, r *http.Request) {
	raw, contentType, err := s.photos.Open(r.PathValue("id"))
	if err != nil {
		writeError(w, http.StatusNotFound, err)
		return
	}
	w.Header().Set("Content-Type", contentType)
	w.Header().Set("Content-Security-Policy", "default-src 'none'; sandbox")
	_, _ = w.Write(raw)
}

// ---------- writes ----------

func (s *Server) handleAppend(w http.ResponseWriter, r *http.Request) {
	var in rental.Movement
	if err := decodeBody(r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	var saved rental.Movement
	if err := s.store.Write(func(reg *rental.Register) error {
		var err error
		saved, err = reg.Append(in, rental.Today())
		return err
	}); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	writeJSON(w, http.StatusOK, saved)
}

func (s *Server) handleUploadPhoto(w http.ResponseWriter, r *http.Request) {
	raw, err := io.ReadAll(http.MaxBytesReader(w, r.Body, MaxPhotoBytes+1))
	if err != nil {
		writeError(w, http.StatusRequestEntityTooLarge, fmt.Errorf("that photograph is too large: %w", err))
		return
	}
	id, err := s.photos.Save(raw)
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"id": id})
}

func (s *Server) handlePutItem(w http.ResponseWriter, r *http.Request) {
	var in rental.Item
	if err := decodeBody(r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	var saved rental.Item
	if err := s.store.Write(func(reg *rental.Register) error {
		var err error
		saved, err = reg.PutItem(in)
		return err
	}); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	writeJSON(w, http.StatusOK, saved)
}

func (s *Server) handleDeleteItem(w http.ResponseWriter, r *http.Request) {
	code := r.URL.Query().Get("code")
	if err := s.store.Write(func(reg *rental.Register) error { return reg.RemoveItem(code) }); err != nil {
		writeError(w, http.StatusConflict, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"removed": normalise(code)})
}

func (s *Server) handlePutSite(w http.ResponseWriter, r *http.Request) {
	var in rental.Site
	if err := decodeBody(r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	var saved rental.Site
	if err := s.store.Write(func(reg *rental.Register) error {
		var err error
		saved, err = reg.PutSite(in)
		return err
	}); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	writeJSON(w, http.StatusOK, saved)
}

func (s *Server) handleDeleteSite(w http.ResponseWriter, r *http.Request) {
	code := r.URL.Query().Get("code")
	if err := s.store.Write(func(reg *rental.Register) error { return reg.RemoveSite(code) }); err != nil {
		writeError(w, http.StatusConflict, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"removed": normalise(code)})
}

type settingsRequest struct {
	Dealer     *rental.Dealer        `json:"dealer"`
	Currency   *string               `json:"currency"`
	Convention *rental.DayConvention `json:"convention"`
	Tax        *rental.TaxProfile    `json:"tax"`
}

func (s *Server) handlePutSettings(w http.ResponseWriter, r *http.Request) {
	var in settingsRequest
	if err := decodeBody(r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	if err := s.store.Write(func(reg *rental.Register) error {
		if in.Convention != nil {
			conv := in.Convention.Normalise()
			if err := conv.Validate(); err != nil {
				return err
			}
			reg.Convention = conv
		}
		if in.Tax != nil {
			if err := in.Tax.Validate(); err != nil {
				return err
			}
			reg.Tax = *in.Tax
		}
		if in.Currency != nil {
			currency, err := rental.ParseCurrency(*in.Currency)
			if err != nil {
				return err
			}
			reg.Currency = currency
		}
		if in.Dealer != nil {
			reg.Dealer = *in.Dealer
		}
		reg.Normalise()
		return nil
	}); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	s.handleState(w, r)
}

// ---------- plumbing ----------

// asOfParam reads the day the register is being read as of. The interface
// normally leaves it off and gets today, but it can be set back to see the
// register as it stood then — balances, outstanding and all.
func asOfParam(r *http.Request) (rental.Date, error) {
	raw := r.URL.Query().Get("asOf")
	if strings.TrimSpace(raw) == "" {
		return rental.Today(), nil
	}
	parsed, err := rental.ParseDate(raw)
	if err != nil {
		return rental.Date{}, err
	}
	if parsed.Zero() {
		return rental.Today(), nil
	}
	return parsed, nil
}

func intParam(raw string, fallback int) (int, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return fallback, nil
	}
	var out int
	if _, err := fmt.Sscanf(raw, "%d", &out); err != nil {
		return 0, fmt.Errorf("%q is not a whole number", raw)
	}
	if out < 0 {
		return 0, fmt.Errorf("%q cannot be negative", raw)
	}
	return out, nil
}

func orDefault(raw, fallback string) string {
	if strings.TrimSpace(raw) == "" {
		return fallback
	}
	return raw
}

func normalise(raw string) string {
	return strings.ToUpper(strings.Join(strings.Fields(strings.TrimSpace(raw)), " "))
}

func decodeBody(r *http.Request, target any) error {
	decoder := json.NewDecoder(io.LimitReader(r.Body, maxBodyBytes))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(target); err != nil {
		return fmt.Errorf("could not read the request: %w", err)
	}
	return nil
}

func writeJSON(w http.ResponseWriter, status int, payload any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	encoder := json.NewEncoder(w)
	encoder.SetEscapeHTML(true)
	_ = encoder.Encode(payload)
}

func writeError(w http.ResponseWriter, status int, err error) {
	writeJSON(w, status, map[string]string{"error": err.Error()})
}
