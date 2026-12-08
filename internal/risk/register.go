// Package risk turns what is known about each vendor's GST registration —
// whether it is active and when it last filed GSTR-1 and GSTR-3B — into a
// ranked view of whose invoices put input tax credit at risk.
//
// It has no way to ask the GST portal anything. The status and filing facts
// come from the user, copied or exported from the portal's taxpayer search;
// this package records them, dates them, and does the arithmetic of which
// returns are now overdue and what that means for the credit.
package risk

import (
	"fmt"
	"sort"
	"strings"

	"github.com/sreenivas-sadhu-prabhakara/gstin-bulk-validator-vendor-filing-risk/internal/gstin"
)

// Status is a registration status as the portal reports it, reduced to the
// cases that change what the buyer should do.
type Status string

const (
	StatusUnknown     Status = ""            // not recorded
	StatusActive      Status = "active"      // registration in force
	StatusCancelled   Status = "cancelled"   // cancelled, on application or by the officer
	StatusSuspended   Status = "suspended"   // suspended pending cancellation proceedings
	StatusInactive    Status = "inactive"    // shown as inactive on the portal
	StatusProvisional Status = "provisional" // provisional ID never converted
)

// ParseStatus reads the portal's wording ("Active", "Cancelled suo-moto",
// "Cancelled on application of taxpayer", "Suspended", "Inactive"…).
func ParseStatus(raw string) (Status, error) {
	s := strings.ToLower(strings.TrimSpace(raw))
	switch {
	case s == "" || s == "-" || s == "unknown":
		return StatusUnknown, nil
	case strings.Contains(s, "cancel"):
		return StatusCancelled, nil
	case strings.Contains(s, "suspend"):
		return StatusSuspended, nil
	case strings.Contains(s, "inactive"), strings.Contains(s, "in-active"), strings.Contains(s, "not active"):
		return StatusInactive, nil
	case strings.Contains(s, "provisional"):
		return StatusProvisional, nil
	case strings.Contains(s, "active"):
		return StatusActive, nil
	}
	return StatusUnknown, fmt.Errorf("%q is not a registration status: use Active, Cancelled, Suspended, Inactive or Provisional", strings.TrimSpace(raw))
}

// Frequency is how often a vendor files: monthly, or quarterly under the
// Quarterly Return Monthly Payment (QRMP) scheme.
type Frequency string

const (
	Monthly   Frequency = "monthly"
	Quarterly Frequency = "quarterly"
)

// ParseFrequency reads monthly / quarterly / QRMP / M / Q; blank is monthly.
func ParseFrequency(raw string) (Frequency, error) {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "", "m", "monthly", "month":
		return Monthly, nil
	case "q", "quarterly", "quarter", "qrmp":
		return Quarterly, nil
	}
	return "", fmt.Errorf("%q is not a filing frequency: use monthly or quarterly", strings.TrimSpace(raw))
}

// Vendor is what is known about one supplier's registration, as of the day it
// was checked.
type Vendor struct {
	GSTIN      string    `json:"gstin"`
	Name       string    `json:"name"`
	Status     Status    `json:"status"`
	StatusDate string    `json:"statusDate"` // effective date of cancellation or suspension, YYYY-MM-DD
	LastGSTR1  string    `json:"lastGstr1"`  // YYYY-MM, Never, or "" if not recorded
	LastGSTR3B string    `json:"lastGstr3b"` // YYYY-MM, Never, or ""
	Frequency  Frequency `json:"frequency"`
	ITC        Paise     `json:"itcPaise"`  // ITC at stake on this vendor's invoices, in paise
	CheckedOn  string    `json:"checkedOn"` // when these facts were read off the portal, YYYY-MM-DD
	Note       string    `json:"note"`
}

// Normalise checks a vendor record and puts every field in its stored form.
// The GSTIN must be valid: status data for a GSTIN that cannot exist is a
// typo, and keeping it would hide the real vendor.
func (v Vendor) Normalise() (Vendor, error) {
	check := gstin.Check(v.GSTIN)
	if !check.Valid {
		return v, fmt.Errorf("%s is not a valid GSTIN: %s", check.GSTIN, strings.Join(check.Problems, "; "))
	}
	v.GSTIN = check.GSTIN
	v.Name = strings.TrimSpace(v.Name)
	v.Note = strings.TrimSpace(v.Note)
	var err error
	if v.Status, err = ParseStatus(string(v.Status)); err != nil {
		return v, err
	}
	if v.Frequency, err = ParseFrequency(string(v.Frequency)); err != nil {
		return v, err
	}
	if v.LastGSTR1, err = ParsePeriod(v.LastGSTR1); err != nil {
		return v, fmt.Errorf("last GSTR-1: %w", err)
	}
	if v.LastGSTR3B, err = ParsePeriod(v.LastGSTR3B); err != nil {
		return v, fmt.Errorf("last GSTR-3B: %w", err)
	}
	if v.StatusDate, err = ParseDate(v.StatusDate); err != nil {
		return v, fmt.Errorf("status date: %w", err)
	}
	if v.CheckedOn, err = ParseDate(v.CheckedOn); err != nil {
		return v, fmt.Errorf("checked on: %w", err)
	}
	if v.ITC < 0 || v.ITC > maxPaise {
		return v, fmt.Errorf("ITC at stake must be between ₹0 and ₹1,000 crore")
	}
	if len(v.Name) > 200 || len(v.Note) > 1000 {
		return v, fmt.Errorf("name or note is too long")
	}
	return v, nil
}

// Settings are the figures the assessment depends on that the law sets and
// can change. Every one is the user's to edit.
type Settings struct {
	GSTR1MonthlyDueDay    int `json:"gstr1MonthlyDueDay"`
	GSTR1QuarterlyDueDay  int `json:"gstr1QuarterlyDueDay"`
	GSTR3BMonthlyDueDay   int `json:"gstr3bMonthlyDueDay"`
	GSTR3BQuarterlyDueDay int `json:"gstr3bQuarterlyDueDay"`
	InterestBps           int `json:"interestBps"` // annual, 1800 = 18%
	StaleDays             int `json:"staleDays"`   // status older than this is flagged; 0 = never
}

// DefaultSettings are the due days and rate commonly in force when this was
// written. They are labelled "check current rules" everywhere they appear:
// due dates are extended by notification often, and the quarterly GSTR-3B
// date differs between groups of states.
func DefaultSettings() Settings {
	return Settings{
		GSTR1MonthlyDueDay:    11,
		GSTR1QuarterlyDueDay:  13,
		GSTR3BMonthlyDueDay:   20,
		GSTR3BQuarterlyDueDay: 22,
		InterestBps:           1800,
		StaleDays:             30,
	}
}

// Validate refuses figures that cannot be right, so 18 typed as 1800 per cent
// or a due day of 45 is caught at the form.
func (s Settings) Validate() error {
	for name, d := range map[string]int{
		"GSTR-1 monthly due day": s.GSTR1MonthlyDueDay, "GSTR-1 quarterly due day": s.GSTR1QuarterlyDueDay,
		"GSTR-3B monthly due day": s.GSTR3BMonthlyDueDay, "GSTR-3B quarterly due day": s.GSTR3BQuarterlyDueDay,
	} {
		if d < 1 || d > 31 {
			return fmt.Errorf("%s must be a day of the month, 1 to 31", name)
		}
	}
	if s.InterestBps < 0 || s.InterestBps > 5000 {
		return fmt.Errorf("interest rate must be between 0 and 50 per cent a year")
	}
	if s.StaleDays < 0 || s.StaleDays > 3650 {
		return fmt.Errorf("stale-after days must be between 0 and 3650")
	}
	return nil
}

// Register is the vendor master: settings and one record per GSTIN.
type Register struct {
	Settings Settings `json:"settings"`
	Vendors  []Vendor `json:"vendors"`
}

// New is an empty register with the default settings.
func New() *Register { return &Register{Settings: DefaultSettings(), Vendors: []Vendor{}} }

// Normalise sorts vendors by GSTIN and fills any due day a hand-edited file
// left at zero.
func (r *Register) Normalise() {
	d := DefaultSettings()
	fill := func(v *int, def int) {
		if *v == 0 {
			*v = def
		}
	}
	fill(&r.Settings.GSTR1MonthlyDueDay, d.GSTR1MonthlyDueDay)
	fill(&r.Settings.GSTR1QuarterlyDueDay, d.GSTR1QuarterlyDueDay)
	fill(&r.Settings.GSTR3BMonthlyDueDay, d.GSTR3BMonthlyDueDay)
	fill(&r.Settings.GSTR3BQuarterlyDueDay, d.GSTR3BQuarterlyDueDay)
	if r.Vendors == nil {
		r.Vendors = []Vendor{}
	}
	sort.Slice(r.Vendors, func(i, j int) bool { return r.Vendors[i].GSTIN < r.Vendors[j].GSTIN })
}

// Find returns the record for a GSTIN.
func (r *Register) Find(g string) (Vendor, bool) {
	g = gstin.Normalise(g)
	for _, v := range r.Vendors {
		if v.GSTIN == g {
			return v, true
		}
	}
	return Vendor{}, false
}

// Put adds or replaces the record for a GSTIN.
func (r *Register) Put(v Vendor) (Vendor, error) {
	v, err := v.Normalise()
	if err != nil {
		return v, err
	}
	for i := range r.Vendors {
		if r.Vendors[i].GSTIN == v.GSTIN {
			r.Vendors[i] = v
			return v, nil
		}
	}
	r.Vendors = append(r.Vendors, v)
	r.Normalise()
	return v, nil
}

// Remove deletes the record for a GSTIN and reports whether there was one.
func (r *Register) Remove(g string) bool {
	g = gstin.Normalise(g)
	for i, v := range r.Vendors {
		if v.GSTIN == g {
			r.Vendors = append(r.Vendors[:i], r.Vendors[i+1:]...)
			return true
		}
	}
	return false
}
