package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/sreenivas-sadhu-prabhakara/gstin-bulk-validator-vendor-filing-risk/internal/risk"
)

func newTestServer(t *testing.T) (*Server, *Store) {
	t.Helper()
	store, err := OpenStore(filepath.Join(t.TempDir(), "vendors.json"))
	if err != nil {
		t.Fatalf("OpenStore: %v", err)
	}
	ui := fstest.MapFS{"index.html": &fstest.MapFile{Data: []byte("<!DOCTYPE html><title>t</title>")}}
	return NewServer(store, ui), store
}

func do(t *testing.T, srv *Server, method, target string, body any) *httptest.ResponseRecorder {
	t.Helper()
	var reader io.Reader
	switch b := body.(type) {
	case nil:
	case string:
		reader = strings.NewReader(b)
	default:
		raw, err := json.Marshal(b)
		if err != nil {
			t.Fatal(err)
		}
		reader = bytes.NewReader(raw)
	}
	req := httptest.NewRequest(method, target, reader)
	if method != http.MethodGet {
		req.Header.Set(writeHeader, "1")
	}
	rec := httptest.NewRecorder()
	srv.ServeHTTP(rec, req)
	return rec
}

func decode[T any](t *testing.T, rec *httptest.ResponseRecorder) T {
	t.Helper()
	var out T
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatalf("decoding %s: %v", rec.Body.String(), err)
	}
	return out
}

func TestServesInterfaceWithHeaders(t *testing.T) {
	srv, _ := newTestServer(t)
	rec := do(t, srv, http.MethodGet, "/", nil)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "<!DOCTYPE html>") {
		t.Fatalf("GET / = %d %s", rec.Code, rec.Body)
	}
	for _, h := range []string{"X-Content-Type-Options", "Referrer-Policy", "Cache-Control"} {
		if rec.Header().Get(h) == "" {
			t.Errorf("%s not set", h)
		}
	}
}

func TestWritesNeedTheCustomHeader(t *testing.T) {
	srv, _ := newTestServer(t)
	req := httptest.NewRequest(http.MethodPost, "/api/status.csv?mode=replace", strings.NewReader("gstin\n"))
	rec := httptest.NewRecorder()
	srv.ServeHTTP(rec, req)
	if rec.Code != http.StatusForbidden {
		t.Errorf("a write without the header = %d", rec.Code)
	}
}

func TestStateCheckImportFlow(t *testing.T) {
	srv, _ := newTestServer(t)

	state := decode[stateResponse](t, do(t, srv, http.MethodGet, "/api/state", nil))
	if state.Settings != risk.DefaultSettings() || len(state.Vendors) != 0 || state.Expected.GSTR1Monthly == "" {
		t.Fatalf("state = %+v", state)
	}

	csv := "GSTIN,Name,Status,Last GSTR-1,Last GSTR-3B,ITC at stake,Checked on\n" +
		"29ABCDE1234F1ZW,Acme,Cancelled,,,\"50,000\",2026-12-01\n" +
		"27ABCDE1234F1Z0,Beta,Active,10-2026,10-2026,,2026-12-01\n" +
		"29ABCDE1234F1ZX,Typo,Active,,,,\n"
	rec := do(t, srv, http.MethodPost, "/api/status.csv", csv)
	if rec.Code != http.StatusOK {
		t.Fatalf("import = %d %s", rec.Code, rec.Body)
	}
	imp := decode[importResponse](t, rec)
	if imp.Imported != 2 || imp.Vendors != 2 || len(imp.Warnings) != 1 || imp.Mode != "merge" {
		t.Errorf("import = %+v", imp)
	}

	rec = do(t, srv, http.MethodPost, "/api/check", checkRequest{
		List: "27ABCDE1234F1Z0\n29ABCDE1234F1ZW\n07ABCDE1234F2Z1\n27ABCDE1234F1Z0", AsOf: "2026-12-08",
	})
	if rec.Code != http.StatusOK {
		t.Fatalf("check = %d %s", rec.Code, rec.Body)
	}
	rep := decode[risk.Report](t, rec)
	if len(rep.Rows) != 3 || rep.Rows[0].Check.GSTIN != "29ABCDE1234F1ZW" || rep.Rows[0].Band != risk.Critical ||
		rep.Rows[1].Band != risk.Unverified || rep.Rows[2].Band != risk.Low || len(rep.Duplicates) != 1 ||
		rep.Counts.AtRisk != 5000000 {
		t.Errorf("report = %+v", rep)
	}

	rec = do(t, srv, http.MethodPost, "/api/report.csv", checkRequest{AsOf: "2026-12-08"})
	if rec.Code != http.StatusOK || !strings.HasPrefix(rec.Header().Get("Content-Type"), "text/csv") ||
		strings.Count(rec.Body.String(), "\n") != 3 || !strings.Contains(rec.Header().Get("Content-Disposition"), "2026-12-08") {
		t.Errorf("report.csv = %d %q", rec.Code, rec.Body)
	}

	rec = do(t, srv, http.MethodGet, "/api/status.csv", nil)
	if !strings.Contains(rec.Body.String(), "29ABCDE1234F1ZW,Acme,cancelled") {
		t.Errorf("status.csv = %s", rec.Body)
	}

	if rec := do(t, srv, http.MethodPost, "/api/status.csv?mode=replace", "gstin\n27ABCDE1234F1Z0\n"); rec.Code != http.StatusOK || decode[importResponse](t, rec).Vendors != 1 {
		t.Errorf("replace = %d %s", rec.Code, rec.Body)
	}
	if rec := do(t, srv, http.MethodPost, "/api/status.csv?mode=wipe", "gstin\n"); rec.Code != http.StatusBadRequest {
		t.Errorf("bad mode = %d", rec.Code)
	}
}

func TestCheckRejectsBadInput(t *testing.T) {
	srv, _ := newTestServer(t)
	for _, body := range []any{checkRequest{AsOf: "08/12/2026"}, `{"list":"x","extra":1}`, ""} {
		if rec := do(t, srv, http.MethodPost, "/api/check", body); rec.Code != http.StatusBadRequest {
			t.Errorf("check %v = %d", body, rec.Code)
		}
	}
	var huge strings.Builder
	for i := 0; i <= maxList; i++ {
		fmt.Fprintf(&huge, "%d\n", i)
	}
	if rec := do(t, srv, http.MethodPost, "/api/check", checkRequest{List: huge.String()}); rec.Code != http.StatusBadRequest {
		t.Errorf("over-long list = %d", rec.Code)
	}
}

func TestPutDeleteVendorAndSettings(t *testing.T) {
	srv, store := newTestServer(t)
	rec := do(t, srv, http.MethodPut, "/api/vendor", vendorRequest{
		GSTIN: "29abcde1234f1zw", Name: "Acme", Status: "Suspended", ITC: "₹1,00,000", LastGSTR1: "Oct-2026",
	})
	if rec.Code != http.StatusOK {
		t.Fatalf("put = %d %s", rec.Code, rec.Body)
	}
	if v := decode[risk.Vendor](t, rec); v.GSTIN != "29ABCDE1234F1ZW" || v.ITC != 10000000 || v.Status != risk.StatusSuspended {
		t.Errorf("saved %+v", v)
	}
	if rec := do(t, srv, http.MethodPut, "/api/vendor", vendorRequest{GSTIN: "29ABCDE1234F1ZW", ITC: "1.234"}); rec.Code != http.StatusBadRequest {
		t.Errorf("bad ITC = %d", rec.Code)
	}
	if rec := do(t, srv, http.MethodPut, "/api/vendor", vendorRequest{GSTIN: "29ABCDE1234F1ZX"}); rec.Code != http.StatusBadRequest {
		t.Errorf("bad GSTIN = %d", rec.Code)
	}

	s := risk.DefaultSettings()
	s.InterestBps = 2400
	if rec := do(t, srv, http.MethodPut, "/api/settings", s); rec.Code != http.StatusOK || decode[stateResponse](t, rec).Settings.InterestBps != 2400 {
		t.Errorf("settings = %d %s", rec.Code, rec.Body)
	}
	s.GSTR1MonthlyDueDay = 0
	if rec := do(t, srv, http.MethodPut, "/api/settings", s); rec.Code != http.StatusBadRequest {
		t.Errorf("bad settings = %d", rec.Code)
	}

	if rec := do(t, srv, http.MethodDelete, "/api/vendor?gstin=29ABCDE1234F1ZW", nil); rec.Code != http.StatusOK {
		t.Errorf("delete = %d", rec.Code)
	}
	if rec := do(t, srv, http.MethodDelete, "/api/vendor?gstin=29ABCDE1234F1ZW", nil); rec.Code != http.StatusNotFound {
		t.Errorf("second delete = %d", rec.Code)
	}
	store.Read(func(r *risk.Register) {
		if len(r.Vendors) != 0 || r.Settings.InterestBps != 2400 {
			t.Errorf("register = %+v", r)
		}
	})
}
