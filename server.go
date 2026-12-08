package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"strconv"
	"strings"

	"github.com/sreenivas-sadhu-prabhakara/baki-reminder-autopilot/internal/baki"
	"github.com/sreenivas-sadhu-prabhakara/baki-reminder-autopilot/internal/qr"
)

// maxBodyBytes caps every request body. Settings with every template in five
// languages are a few kilobytes.
const maxBodyBytes = 1 << 20

// Server wires the local web interface and the JSON API over one Store.
// Everything is same-origin and on loopback; there is no outbound request.
type Server struct {
	store *Store
	ui    fs.FS
	mux   *http.ServeMux
}

// NewServer builds the router.
func NewServer(store *Store, ui fs.FS) *Server {
	s := &Server{store: store, ui: ui, mux: http.NewServeMux()}
	s.routes()
	return s
}

func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Referrer-Policy", "no-referrer")
	w.Header().Set("Cache-Control", "no-store")
	s.mux.ServeHTTP(w, r)
}

func (s *Server) routes() {
	s.mux.Handle("GET /", http.FileServerFS(s.ui))

	s.mux.HandleFunc("GET /api/state", s.handleState)
	s.mux.HandleFunc("GET /api/outbox", s.handleOutbox)
	s.mux.HandleFunc("GET /api/outbox.csv", s.handleOutboxCSV)
	s.mux.HandleFunc("GET /api/templates", s.handleTemplates)
	s.mux.HandleFunc("GET /api/qr.svg", s.handleQR)
	s.mux.HandleFunc("GET /api/qr.png", s.handleQR)

	s.mux.HandleFunc("PUT /api/settings", s.handlePutSettings)
	s.mux.HandleFunc("PUT /api/customer", s.handlePutCustomer)
	s.mux.HandleFunc("DELETE /api/customer", s.handleDeleteCustomer)
	s.mux.HandleFunc("POST /api/entry", s.handleAddEntry)
	s.mux.HandleFunc("DELETE /api/entry", s.handleDeleteEntry)
	s.mux.HandleFunc("POST /api/nudge", s.handleNudge)
	s.mux.HandleFunc("DELETE /api/nudge", s.handleUndoNudge)
}

// ---------- reads ----------

type customerView struct {
	baki.Customer
	Aging   baki.Aging `json:"aging"`
	Plan    baki.Plan  `json:"plan"`
	Balance string     `json:"balance"`
}

type stateResponse struct {
	Today        baki.Date               `json:"today"`
	AsOf         baki.Date               `json:"asOf"`
	DataFile     string                  `json:"dataFile"`
	Settings     baki.Settings           `json:"settings"`
	MinBalance   string                  `json:"minBalance"`
	QRPh         *baki.QRPhInfo          `json:"qrPh"`
	Customers    []customerView          `json:"customers"`
	TotalOwed    string                  `json:"totalOwed"`
	Langs        []baki.LangInfo         `json:"langs"`
	Placeholders []string                `json:"placeholders"`
	Defaults     map[baki.Lang][3]string `json:"defaultTemplates"`
}

func (s *Server) handleState(w http.ResponseWriter, r *http.Request) {
	asOf, err := asOfParam(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	out := stateResponse{Today: baki.Today(), AsOf: asOf, DataFile: s.store.Path(), Customers: []customerView{},
		Langs: baki.Langs, Placeholders: baki.Placeholders, Defaults: baki.DefaultTemplates}
	s.store.Read(func(b *baki.Book) {
		out.Settings = b.Settings
		out.MinBalance = baki.Decimal(b.Settings.Cadence.MinBalanceMinor)
		if b.Settings.QRPh != "" {
			if info, err := baki.CheckQRPh(b.Settings.QRPh); err == nil {
				out.QRPh = &info
			}
		}
		var total int64
		for _, c := range b.Customers {
			a := c.Aging()
			if a.BalanceMinor > 0 {
				total += a.BalanceMinor
			}
			out.Customers = append(out.Customers, customerView{Customer: c, Aging: a,
				Plan: b.Settings.Cadence.Plan(c, asOf), Balance: baki.Format(a.BalanceMinor, b.Settings.Market)})
		}
		out.TotalOwed = baki.Format(total, b.Settings.Market)
	})
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) outbox(r *http.Request) (baki.Outbox, baki.Settings, error) {
	asOf, err := asOfParam(r)
	if err != nil {
		return baki.Outbox{}, baki.Settings{}, err
	}
	horizon := 7
	if raw := strings.TrimSpace(r.URL.Query().Get("horizon")); raw != "" {
		horizon, err = strconv.Atoi(raw)
		if err != nil || horizon < 0 || horizon > 60 {
			return baki.Outbox{}, baki.Settings{}, fmt.Errorf("%q is not a look-ahead of 0 to 60 days", raw)
		}
	}
	var out baki.Outbox
	var settings baki.Settings
	s.store.Read(func(b *baki.Book) {
		out = b.BuildOutbox(asOf, horizon)
		settings = b.Settings
	})
	return out, settings, nil
}

func (s *Server) handleOutbox(w http.ResponseWriter, r *http.Request) {
	out, _, err := s.outbox(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) handleOutboxCSV(w http.ResponseWriter, r *http.Request) {
	out, settings, err := s.outbox(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	w.Header().Set("Content-Disposition", `attachment; filename="reminders-`+out.AsOf.String()+`.csv"`)
	// An export changes nothing, so a write that fails part-way loses nothing.
	_ = baki.WriteOutboxCSV(w, out, settings)
}

type templateView struct {
	Stage       int           `json:"stage"`
	Template    string        `json:"template"`
	Own         bool          `json:"own"`
	DLT         string        `json:"dlt"`
	WhatsApp    string        `json:"whatsApp"`
	WAVariables []string      `json:"waVariables"`
	SampleWA    string        `json:"sampleWhatsApp"`
	SampleSMS   string        `json:"sampleSms"`
	SegmentsSMS baki.Segments `json:"segmentsSms"`
	DLTID       string        `json:"dltTemplateId"`
}

// handleTemplates shows, for one language, each stage's wording in the forms
// the owner needs: as sent, as registered on DLT, as submitted to WhatsApp,
// and a sample with what the SMS will cost in parts.
func (s *Server) handleTemplates(w http.ResponseWriter, r *http.Request) {
	lang := baki.Lang(r.URL.Query().Get("lang"))
	if _, ok := baki.LangByCode(lang); !ok {
		writeError(w, http.StatusBadRequest, fmt.Errorf("%q is not a language this tool has messages for", lang))
		return
	}
	var settings baki.Settings
	s.store.Read(func(b *baki.Book) { settings = b.Settings })

	sample := baki.Customer{Name: "Ramesh", Lang: lang, Channel: baki.WhatsApp}
	if settings.Market == baki.Philippines {
		sample.Name = "Jun"
	}
	out := []templateView{}
	for stage := baki.StageGentle; stage <= baki.StageFirm; stage++ {
		tpl := settings.Template(lang, stage)
		v := templateView{Stage: stage, Template: tpl, Own: settings.Templates[string(lang)][stage] != ""}
		v.DLT, _ = baki.ToDLT(tpl)
		v.WhatsApp, v.WAVariables, _ = baki.ToWhatsApp(tpl)
		v.DLTID = settings.DLTTemplateIDs[string(lang)][stage]
		plan := baki.Plan{Stage: stage, BalanceMinor: 45000, DaysOutstanding: 12}
		sample.Channel = baki.WhatsApp
		v.SampleWA = settings.Compose(sample, plan).Message
		sample.Channel = baki.SMS
		sms := settings.Compose(sample, plan)
		v.SampleSMS, v.SegmentsSMS = sms.Message, sms.Segments
		out = append(out, v)
	}
	writeJSON(w, http.StatusOK, out)
}

// handleQR draws the payment code for one customer's current balance.
func (s *Server) handleQR(w http.ResponseWriter, r *http.Request) {
	id := r.URL.Query().Get("customer")
	var payload string
	var found bool
	var payErr error
	s.store.Read(func(b *baki.Book) {
		c, ok := b.Find(id)
		if !ok {
			return
		}
		found = true
		payload, _, payErr = b.Settings.PayPayload(c.Aging().BalanceMinor)
	})
	switch {
	case !found:
		writeError(w, http.StatusNotFound, errors.New("no such customer"))
		return
	case payErr != nil:
		writeError(w, http.StatusBadRequest, payErr)
		return
	case payload == "":
		writeError(w, http.StatusNotFound, errors.New("nothing to pay, or no payment route set in Settings"))
		return
	}
	code, err := qr.Encode(payload)
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	if strings.HasSuffix(r.URL.Path, ".svg") {
		w.Header().Set("Content-Type", "image/svg+xml")
		_, _ = io.WriteString(w, code.SVG())
		return
	}
	img, err := code.PNG(10)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err)
		return
	}
	w.Header().Set("Content-Type", "image/png")
	w.Header().Set("Content-Disposition", `attachment; filename="pay-`+id+`.png"`)
	_, _ = w.Write(img)
}

// ---------- writes ----------

type settingsRequest struct {
	Settings   baki.Settings `json:"settings"`
	MinBalance string        `json:"minBalance"`
}

func (s *Server) handlePutSettings(w http.ResponseWriter, r *http.Request) {
	var in settingsRequest
	if err := decodeBody(r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	if strings.TrimSpace(in.MinBalance) != "" {
		minor, err := baki.ParseMinor(in.MinBalance)
		if err != nil {
			writeError(w, http.StatusBadRequest, fmt.Errorf("minimum balance: %w", err))
			return
		}
		in.Settings.Cadence.MinBalanceMinor = minor
	}
	if err := s.store.Write(func(b *baki.Book) error {
		next := in.Settings
		if err := next.Validate(); err != nil {
			return err
		}
		// Phone numbers are stored in one market's form. Changing market with
		// customers on the book would leave every number wrong.
		if next.Market != b.Settings.Market && len(b.Customers) > 0 {
			return errors.New("the market cannot change while there are customers on the book")
		}
		b.Settings = next
		return nil
	}); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	s.handleState(w, r)
}

func (s *Server) handlePutCustomer(w http.ResponseWriter, r *http.Request) {
	var in struct {
		ID        string       `json:"id"`
		Name      string       `json:"name"`
		Phone     string       `json:"phone"`
		Lang      baki.Lang    `json:"lang"`
		Channel   baki.Channel `json:"channel"`
		Note      string       `json:"note"`
		PromiseOn baki.Date    `json:"promiseOn"`
		Paused    bool         `json:"paused"`
		OptedOut  bool         `json:"optedOut"`
	}
	if err := decodeBody(r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	var saved baki.Customer
	if err := s.store.Write(func(b *baki.Book) error {
		var err error
		saved, err = b.PutCustomer(baki.Customer{ID: in.ID, Name: in.Name, Phone: in.Phone, Lang: in.Lang,
			Channel: in.Channel, Note: in.Note, PromiseOn: in.PromiseOn, Paused: in.Paused, OptedOut: in.OptedOut})
		return err
	}); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	writeJSON(w, http.StatusOK, saved)
}

func (s *Server) handleDeleteCustomer(w http.ResponseWriter, r *http.Request) {
	id := r.URL.Query().Get("id")
	if err := s.store.Write(func(b *baki.Book) error { return b.RemoveCustomer(id) }); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"removed": id})
}

func (s *Server) handleAddEntry(w http.ResponseWriter, r *http.Request) {
	var in struct {
		CustomerID string         `json:"customerId"`
		On         baki.Date      `json:"on"`
		Kind       baki.EntryKind `json:"kind"`
		Amount     string         `json:"amount"`
		Note       string         `json:"note"`
	}
	if err := decodeBody(r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	minor, err := baki.ParseMinor(in.Amount)
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	if in.On.Zero() {
		in.On = baki.Today()
	}
	var saved baki.Entry
	if err := s.store.Write(func(b *baki.Book) error {
		var err error
		saved, err = b.AddEntry(in.CustomerID, baki.Entry{On: in.On, Kind: in.Kind, Minor: minor, Note: in.Note})
		return err
	}); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	writeJSON(w, http.StatusOK, saved)
}

func (s *Server) handleDeleteEntry(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	if err := s.store.Write(func(b *baki.Book) error { return b.RemoveEntry(q.Get("customer"), q.Get("id")) }); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"removed": q.Get("id")})
}

func (s *Server) handleNudge(w http.ResponseWriter, r *http.Request) {
	var in struct {
		CustomerID string    `json:"customerId"`
		AsOf       baki.Date `json:"asOf"`
	}
	if err := decodeBody(r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	if in.AsOf.Zero() {
		in.AsOf = baki.Today()
	}
	var saved baki.Nudge
	if err := s.store.Write(func(b *baki.Book) error {
		var err error
		saved, err = b.RecordNudge(in.CustomerID, in.AsOf)
		return err
	}); err != nil {
		writeError(w, http.StatusConflict, err)
		return
	}
	writeJSON(w, http.StatusOK, saved)
}

func (s *Server) handleUndoNudge(w http.ResponseWriter, r *http.Request) {
	id := r.URL.Query().Get("customer")
	if err := s.store.Write(func(b *baki.Book) error { return b.UndoNudge(id) }); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"undone": id})
}

// ---------- plumbing ----------

// asOfParam reads the day being asked about: today unless the owner is
// looking ahead ("who is due on Monday?").
func asOfParam(r *http.Request) (baki.Date, error) {
	d, err := baki.ParseDate(r.URL.Query().Get("asOf"))
	if err != nil {
		return 0, err
	}
	if d.Zero() {
		return baki.Today(), nil
	}
	return d, nil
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
