package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"strings"
	"time"

	"github.com/sreenivas-sadhu-prabhakara/gstin-bulk-validator-vendor-filing-risk/internal/gstin"
	"github.com/sreenivas-sadhu-prabhakara/gstin-bulk-validator-vendor-filing-risk/internal/risk"
)

// maxBodyBytes caps every request body. A pasted list or a status CSV of a few
// thousand vendors is well inside it.
const maxBodyBytes = 4 << 20 // 4 MiB

// maxList caps how many GSTINs one check takes, so a stray paste of a whole
// ledger does not tie the tool up.
const maxList = 20000

// writeHeader must be set to "1" on every request that is not a GET.
const writeHeader = "X-Open-MSME"

// Server wires the local web interface and the JSON API over one Store. The
// interface is served from the binary and talks to /api on the same loopback
// address; there is no other origin and no outbound request of any kind.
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
	// A page on another site can send a simple POST to a loopback port. Every
	// write must carry a custom header, which a browser will only let a
	// cross-origin page add after a preflight this server never approves.
	if r.Method != http.MethodGet && r.Method != http.MethodHead && r.Header.Get(writeHeader) != "1" {
		writeError(w, http.StatusForbidden, errors.New("writes must come from the tool's own page"))
		return
	}
	s.mux.ServeHTTP(w, r)
}

func (s *Server) routes() {
	s.mux.Handle("GET /", http.FileServerFS(s.ui))

	s.mux.HandleFunc("GET /api/state", s.handleState)
	s.mux.HandleFunc("POST /api/check", s.handleCheck)
	s.mux.HandleFunc("POST /api/report.csv", s.handleReportCSV)
	s.mux.HandleFunc("GET /api/status.csv", s.handleExportStatus)

	s.mux.HandleFunc("POST /api/status.csv", s.handleImportStatus)
	s.mux.HandleFunc("PUT /api/vendor", s.handlePutVendor)
	s.mux.HandleFunc("DELETE /api/vendor", s.handleDeleteVendor)
	s.mux.HandleFunc("PUT /api/settings", s.handlePutSettings)
}

// ---------- reads ----------

type stateResponse struct {
	Today    string        `json:"today"`
	DataFile string        `json:"dataFile"`
	Settings risk.Settings `json:"settings"`
	Defaults risk.Settings `json:"defaults"`
	Vendors  []risk.Vendor `json:"vendors"`
	Expected risk.Expected `json:"expected"`
}

func (s *Server) handleState(w http.ResponseWriter, r *http.Request) {
	today := risk.Today()
	out := stateResponse{Today: today.Format(risk.ISO), DataFile: s.store.Path(), Defaults: risk.DefaultSettings(), Vendors: []risk.Vendor{}}
	s.store.Read(func(reg *risk.Register) {
		out.Settings = reg.Settings
		out.Vendors = append(out.Vendors, reg.Vendors...)
		out.Expected = risk.ExpectedOn(today, reg.Settings)
	})
	writeJSON(w, http.StatusOK, out)
}

type checkRequest struct {
	List string `json:"list"`
	AsOf string `json:"asOf"`
}

func (s *Server) report(r *http.Request) (risk.Report, error) {
	var in checkRequest
	if err := decodeBody(r, &in); err != nil {
		return risk.Report{}, err
	}
	asOf := risk.Today()
	if strings.TrimSpace(in.AsOf) != "" {
		t, err := time.Parse(risk.ISO, strings.TrimSpace(in.AsOf))
		if err != nil {
			return risk.Report{}, fmt.Errorf("%q is not a date: use YYYY-MM-DD", in.AsOf)
		}
		asOf = t
	}
	if n := len(gstin.ParseList(in.List).GSTINs); n > maxList {
		return risk.Report{}, fmt.Errorf("%d GSTINs is more than the %d one check takes; split the list", n, maxList)
	}
	var rep risk.Report
	s.store.Read(func(reg *risk.Register) { rep = risk.Rank(in.List, reg, asOf) })
	return rep, nil
}

func (s *Server) handleCheck(w http.ResponseWriter, r *http.Request) {
	rep, err := s.report(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	writeJSON(w, http.StatusOK, rep)
}

func (s *Server) handleReportCSV(w http.ResponseWriter, r *http.Request) {
	rep, err := s.report(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	w.Header().Set("Content-Disposition", `attachment; filename="vendor-itc-risk-`+rep.AsOf+`.csv"`)
	// The status line has gone with the first byte, so a failed write can only
	// stop; the report is recomputed on the next download.
	_ = risk.WriteReportCSV(w, rep)
}

func (s *Server) handleExportStatus(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	w.Header().Set("Content-Disposition", `attachment; filename="vendor-status.csv"`)
	s.store.Read(func(reg *risk.Register) { _ = risk.WriteStatusCSV(w, reg) })
}

// ---------- writes ----------

type importResponse struct {
	Mode     string   `json:"mode"`
	Imported int      `json:"imported"`
	Vendors  int      `json:"vendors"`
	Warnings []string `json:"warnings"`
}

func (s *Server) handleImportStatus(w http.ResponseWriter, r *http.Request) {
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxBodyBytes))
	if err != nil {
		writeError(w, http.StatusRequestEntityTooLarge, fmt.Errorf("that file is too large to import: %w", err))
		return
	}
	vendors, warnings, err := risk.ReadStatusCSV(strings.NewReader(string(body)))
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	mode := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("mode")))
	if mode == "" {
		mode = "merge"
	}
	out := importResponse{Mode: mode, Imported: len(vendors), Warnings: warnings}
	switch mode {
	case "replace":
		err = s.store.ReplaceVendors(vendors)
	case "merge":
		err = s.store.Write(func(reg *risk.Register) error {
			for _, v := range vendors {
				if _, err := reg.Put(v); err != nil {
					out.Warnings = append(out.Warnings, err.Error())
				}
			}
			return nil
		})
	default:
		writeError(w, http.StatusBadRequest, fmt.Errorf("mode %q is not \"merge\" or \"replace\"", mode))
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, err)
		return
	}
	s.store.Read(func(reg *risk.Register) { out.Vendors = len(reg.Vendors) })
	writeJSON(w, http.StatusOK, out)
}

// vendorRequest is a vendor as the form sends it: rupees as typed, not paise.
type vendorRequest struct {
	GSTIN      string `json:"gstin"`
	Name       string `json:"name"`
	Status     string `json:"status"`
	StatusDate string `json:"statusDate"`
	LastGSTR1  string `json:"lastGstr1"`
	LastGSTR3B string `json:"lastGstr3b"`
	Frequency  string `json:"frequency"`
	ITC        string `json:"itc"`
	CheckedOn  string `json:"checkedOn"`
	Note       string `json:"note"`
}

func (s *Server) handlePutVendor(w http.ResponseWriter, r *http.Request) {
	var in vendorRequest
	if err := decodeBody(r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	itc, err := risk.ParseRupees(in.ITC)
	if err != nil {
		writeError(w, http.StatusBadRequest, fmt.Errorf("ITC at stake: %w", err))
		return
	}
	v := risk.Vendor{
		GSTIN: in.GSTIN, Name: in.Name, Status: risk.Status(in.Status), StatusDate: in.StatusDate,
		LastGSTR1: in.LastGSTR1, LastGSTR3B: in.LastGSTR3B, Frequency: risk.Frequency(in.Frequency),
		ITC: itc, CheckedOn: in.CheckedOn, Note: in.Note,
	}
	var saved risk.Vendor
	if err := s.store.Write(func(reg *risk.Register) error {
		var err error
		saved, err = reg.Put(v)
		return err
	}); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	writeJSON(w, http.StatusOK, saved)
}

func (s *Server) handleDeleteVendor(w http.ResponseWriter, r *http.Request) {
	g := gstin.Normalise(r.URL.Query().Get("gstin"))
	if err := s.store.Write(func(reg *risk.Register) error {
		if !reg.Remove(g) {
			return fmt.Errorf("no record for %s", g)
		}
		return nil
	}); err != nil {
		writeError(w, http.StatusNotFound, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"removed": g})
}

func (s *Server) handlePutSettings(w http.ResponseWriter, r *http.Request) {
	var in risk.Settings
	if err := decodeBody(r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	if err := in.Validate(); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	if err := s.store.Write(func(reg *risk.Register) error {
		reg.Settings = in
		return nil
	}); err != nil {
		writeError(w, http.StatusInternalServerError, err)
		return
	}
	s.handleState(w, r)
}

// ---------- plumbing ----------

func decodeBody(r *http.Request, target any) error {
	decoder := json.NewDecoder(io.LimitReader(r.Body, maxBodyBytes))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(target); err != nil {
		if errors.Is(err, io.EOF) {
			return errors.New("the request was empty")
		}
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
