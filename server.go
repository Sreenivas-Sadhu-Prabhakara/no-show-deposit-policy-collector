package main

import (
	"encoding/json"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"strconv"
	"time"

	"github.com/sreenivas-sadhu-prabhakara/no-show-deposit-policy-collector/internal/deposit"
)

const maxBodyBytes = 1 << 20

// Server wires the local web interface and the JSON API over one Store. It is
// same-origin and makes no outbound request of any kind.
type Server struct {
	store *Store
	ui    fs.FS
	mux   *http.ServeMux
	now   func() time.Time
}

// NewServer builds the router.
func NewServer(store *Store, ui fs.FS) *Server {
	s := &Server{store: store, ui: ui, mux: http.NewServeMux(), now: time.Now}
	s.mux.Handle("GET /", http.FileServerFS(ui))
	s.mux.HandleFunc("GET /api/state", s.handleState)
	s.mux.HandleFunc("GET /api/receipt", s.handleReceipt)
	s.mux.HandleFunc("PUT /api/payee", s.handlePayee)
	s.mux.HandleFunc("POST /api/{action}", s.handleAction)
	return s
}

func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Referrer-Policy", "no-referrer")
	w.Header().Set("Cache-Control", "no-store")
	s.mux.ServeHTTP(w, r)
}

type policyView struct {
	Policy     deposit.Policy `json:"policy"`
	Code       string         `json:"code"`
	Lines      []string       `json:"lines"`
	Seq        int            `json:"seq"`
	RecordedAt string         `json:"recordedAt"`
	Withdrawn  string         `json:"withdrawn,omitempty"`
}

type chainView struct {
	OK  bool   `json:"ok"`
	At  int    `json:"at"`
	Why string `json:"why,omitempty"`
}

type stateResponse struct {
	Today    string          `json:"today"`
	DataFile string          `json:"dataFile"`
	Payee    deposit.Payee   `json:"payee"`
	Chain    chainView       `json:"chain"`
	Policies []policyView    `json:"policies"`
	Bookings []deposit.View  `json:"bookings"`
	Entries  []deposit.Entry `json:"entries"`
}

func (s *Server) handleState(w http.ResponseWriter, r *http.Request) {
	now := s.now()
	out := stateResponse{Today: now.Format("2006-01-02"), DataFile: s.store.Path(), Policies: []policyView{}, Bookings: []deposit.View{}, Entries: []deposit.Entry{}}
	s.store.Read(func(d *Data) {
		out.Payee = d.Payee
		at, why := d.Ledger.Verify()
		out.Chain = chainView{OK: at < 0, At: at + 1, Why: why}
		withdrawn := map[int]string{}
		for _, e := range d.Ledger.Entries {
			if e.Kind == deposit.KindVoid {
				withdrawn[e.Void.Target] = e.Void.Reason
			}
		}
		for _, e := range d.Ledger.Entries {
			if e.Kind == deposit.KindPolicy {
				out.Policies = append(out.Policies, policyView{Policy: *e.Policy, Code: e.Policy.Code(), Lines: e.Policy.Lines(), Seq: e.Seq, RecordedAt: e.RecordedAt, Withdrawn: withdrawn[e.Seq]})
			}
		}
		out.Bookings = append(out.Bookings, d.Ledger.Views(now)...)
		out.Entries = append(out.Entries, d.Ledger.Entries...)
	})
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) handleReceipt(w http.ResponseWriter, r *http.Request) {
	no, err := strconv.Atoi(r.URL.Query().Get("no"))
	if err != nil {
		writeError(w, http.StatusBadRequest, fmt.Errorf("give a receipt number"))
		return
	}
	var out deposit.ReceiptView
	s.store.Read(func(d *Data) { out, err = d.Ledger.Receipt(no, s.now()) })
	if err != nil {
		writeError(w, http.StatusNotFound, err)
		return
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) handlePayee(w http.ResponseWriter, r *http.Request) {
	var p deposit.Payee
	if err := decodeBody(r, &p); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	if err := p.Validate(); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	kept := 0
	err := s.store.Write(func(d *Data) error {
		for _, e := range d.Ledger.Entries {
			if e.Kind == deposit.KindBooking && e.Booking.Payee != p {
				kept++
			}
		}
		d.Payee = p
		return nil
	})
	if err != nil {
		writeError(w, http.StatusInternalServerError, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "keptOld": kept})
}

// action is the body of every POST that appends to the register.
type action struct {
	// policy
	Name            string         `json:"name"`
	Currency        string         `json:"currency"`
	DepositMode     string         `json:"depositMode"`
	DepositFixed    string         `json:"depositFixed"`
	DepositPct      int            `json:"depositPct"`
	Tiers           []deposit.Tier `json:"tiers"`
	LateRefundPct   int            `json:"lateRefundPct"`
	NoShowRefundPct int            `json:"noShowRefundPct"`
	Extra           string         `json:"extra"`
	// booking
	deposit.BookingInput
	// events
	Ref       string `json:"ref"`
	On        string `json:"on"`
	Channel   string `json:"channel"`
	Code      string `json:"code"`
	Words     string `json:"words"`
	Amount    string `json:"amount"`
	Method    string `json:"method"`
	Reference string `json:"reference"`
	Outcome   string `json:"outcome"`
	Payment   int    `json:"payment"`
	Target    int    `json:"target"`
	Reason    string `json:"reason"`
}

func (s *Server) handleAction(w http.ResponseWriter, r *http.Request) {
	var a action
	if err := decodeBody(r, &a); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	now := s.now()
	var added deposit.Entry
	err := s.store.Write(func(d *Data) error {
		l := &d.Ledger
		var err error
		switch r.PathValue("action") {
		case "policy":
			p := deposit.Policy{Name: a.Name, Currency: a.Currency, DepositMode: a.DepositMode, DepositPct: a.DepositPct,
				Tiers: a.Tiers, LateRefundPct: a.LateRefundPct, NoShowRefundPct: a.NoShowRefundPct, Extra: a.Extra}
			if a.DepositMode == deposit.DepositFixed {
				if p.DepositFixed, err = deposit.ParseAmount(a.DepositFixed); err != nil {
					return fmt.Errorf("deposit: %w", err)
				}
			}
			added, err = l.AddPolicy(p, now)
		case "booking":
			added, err = l.AddBooking(a.BookingInput, d.Payee, now)
		case "sent":
			added, err = l.MarkSent(a.Ref, a.Channel, a.On, now)
		case "consent":
			added, err = l.AddConsent(a.Ref, a.Code, a.Channel, a.Words, a.On, now)
		case "payment":
			added, err = l.AddPayment(a.Ref, a.Amount, a.Method, a.Reference, a.On, now)
		case "receipt":
			added, err = l.IssueReceipt(a.Payment, now)
		case "outcome":
			added, err = l.SetOutcome(a.Ref, a.Outcome, a.On, now)
		case "refund":
			added, err = l.AddRefund(a.Ref, a.Amount, a.Method, a.Reference, a.On, now)
		case "void":
			added, err = l.VoidEntry(a.Target, a.Reason, now)
		default:
			return errUnknown
		}
		return err
	})
	switch {
	case err == errUnknown:
		writeError(w, http.StatusNotFound, err)
	case err != nil:
		writeError(w, http.StatusBadRequest, err)
	default:
		writeJSON(w, http.StatusOK, added)
	}
}

var errUnknown = fmt.Errorf("unknown action")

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
