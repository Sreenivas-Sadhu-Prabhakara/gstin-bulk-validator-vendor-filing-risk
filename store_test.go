package main

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/sreenivas-sadhu-prabhakara/gstin-bulk-validator-vendor-filing-risk/internal/risk"
)

func TestStoreMissingFileCreatesNothing(t *testing.T) {
	path := filepath.Join(t.TempDir(), "nested", "vendors.json")
	store, err := OpenStore(path)
	if err != nil {
		t.Fatal(err)
	}
	var settings risk.Settings
	store.Read(func(r *risk.Register) { settings = r.Settings })
	if settings != risk.DefaultSettings() {
		t.Errorf("settings = %+v", settings)
	}
	if _, err := os.Stat(path); !errors.Is(err, fs.ErrNotExist) {
		t.Error("OpenStore created the file before anything was saved")
	}
}

func TestStoreRefusesRubbishAndNamesTheFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "vendors.json")
	if err := os.WriteFile(path, []byte("not json"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := OpenStore(path); err == nil || !strings.Contains(err.Error(), path) {
		t.Errorf("err = %v", err)
	}
}

func TestStoreSavesAtomicallyAndReloads(t *testing.T) {
	path := filepath.Join(t.TempDir(), "vendors.json")
	store, err := OpenStore(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := store.Write(func(r *risk.Register) error {
		_, err := r.Put(risk.Vendor{GSTIN: "29ABCDE1234F1ZW", Name: "Acme", Status: "Active", LastGSTR3B: "2026-10", ITC: 5000})
		return err
	}); err != nil {
		t.Fatal(err)
	}
	// A failed write leaves the file untouched.
	if err := store.Write(func(r *risk.Register) error {
		_, err := r.Put(risk.Vendor{GSTIN: "bad"})
		return err
	}); err == nil {
		t.Fatal("bad vendor saved")
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0o600 {
		t.Errorf("mode = %v, want 0600", info.Mode().Perm())
	}
	entries, _ := os.ReadDir(filepath.Dir(path))
	if len(entries) != 1 {
		t.Errorf("temporary files left behind: %v", entries)
	}

	again, err := OpenStore(path)
	if err != nil {
		t.Fatal(err)
	}
	var got []risk.Vendor
	again.Read(func(r *risk.Register) { got = r.Vendors })
	if len(got) != 1 || got[0].Name != "Acme" || got[0].ITC != 5000 || got[0].LastGSTR3B != "2026-10" {
		t.Errorf("reloaded %+v", got)
	}

	// Replacing keeps the settings.
	if err := again.Write(func(r *risk.Register) error { r.Settings.StaleDays = 7; return nil }); err != nil {
		t.Fatal(err)
	}
	if err := again.ReplaceVendors(nil); err != nil {
		t.Fatal(err)
	}
	again.Read(func(r *risk.Register) {
		if len(r.Vendors) != 0 || r.Vendors == nil || r.Settings.StaleDays != 7 {
			t.Errorf("after replace: %+v", r)
		}
	})
}
