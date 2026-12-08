package risk

import (
	"fmt"
	"sort"
	"time"

	"github.com/sreenivas-sadhu-prabhakara/gstin-bulk-validator-vendor-filing-risk/internal/gstin"
)

// Return is one of the two returns whose filing decides whether a buyer's
// credit holds.
type Return string

const (
	GSTR1  Return = "GSTR-1"
	GSTR3B Return = "GSTR-3B"
)

// LatestDue is the most recent tax period whose return was due strictly
// before asOf. A return filed on its due date is on time, so on the due date
// itself the period is not yet counted as overdue.
func LatestDue(asOf time.Time, freq Frequency, dueDay int) Period {
	p := Period{Year: asOf.Year(), Month: asOf.Month()}.Add(-1)
	for i := 0; i < 8; i++ {
		if (freq != Quarterly || p.Month%3 == 0) && asOf.After(dueDate(p.Add(1), dueDay)) {
			return p
		}
		p = p.Add(-1)
	}
	return p // unreachable for due days 1–31
}

// Lag is how far one return is behind.
type Lag struct {
	Return   Return `json:"return"`
	Recorded bool   `json:"recorded"` // false: nobody recorded the last period filed
	Never    bool   `json:"never"`    // recorded as never filed
	Last     string `json:"last"`     // display form of the last period filed
	Expected string `json:"expected"` // display form of the latest period now overdue
	Periods  int    `json:"periods"`  // returns overdue: months, or quarters for a quarterly filer
	Oldest   string `json:"oldest"`   // display form of the first unfiled period, when Periods > 0
	oldest   Period
}

// LagOf works out how many returns are overdue given the last period filed.
func LagOf(ret Return, lastKey string, freq Frequency, expected Period) Lag {
	l := Lag{Return: ret, Expected: expected.Label()}
	if freq == Quarterly {
		l.Expected = "quarter to " + expected.Label()
	}
	switch lastKey {
	case "":
		return l
	case Never:
		l.Recorded, l.Never, l.Last = true, true, "never filed"
		return l
	}
	last, ok := periodFromKey(lastKey)
	if !ok {
		return l
	}
	l.Recorded, l.Last = true, last.Label()
	step := 1
	if freq == Quarterly {
		last = last.QuarterEnd()
		step = 3
	}
	if gap := expected.index() - last.index(); gap > 0 {
		l.Periods = gap / step
		l.oldest = last.Add(step)
		l.Oldest = l.oldest.Label()
	}
	return l
}

// Band is the risk class a vendor falls in.
type Band string

const (
	Critical   Band = "critical"
	High       Band = "high"
	Watch      Band = "watch"
	Low        Band = "low"
	Unverified Band = "unverified"
)

// The scoring. These are this tool's own weights, not anything in the law:
// they exist to put the vendors to look at first at the top of the list. A
// registration that cannot issue a valid tax invoice always outranks one that
// is merely behind on returns, which is why filing points are capped below
// the status scores.
const (
	ScoreInvalid    = 100
	ScoreCancelled  = 95
	ScoreSuspended  = 85
	ScoreInactive   = 70
	ScoreUnverified = 50
	FilingCap       = 84 // below ScoreSuspended: filing lag alone never outranks a registration that is not in force

	Points3BPerPeriod = 20
	Points1PerPeriod  = 15
	Points3BNever     = 60
	Points1Never      = 45
	PointsNotRecorded = 10 // a return whose last period nobody recorded
	PointsNoStatus    = 25 // a record with no status on it
	PointsProvisional = 20
	PointsPattern     = 10 // GSTR-1 up to date but GSTR-3B two or more behind
	PointsStale       = 5

	BandCritical = 80
	BandHigh     = 50
	BandWatch    = 20
)

// Reason is one line of why a vendor scored what it did, with what it rests
// on: a provision, or "this tool" for the tool's own judgement.
type Reason struct {
	Text  string `json:"text"`
	Basis string `json:"basis"`
}

// Assessment is the verdict on one GSTIN.
type Assessment struct {
	Rank            int          `json:"rank"`
	Check           gstin.Result `json:"check"`
	Recorded        bool         `json:"recorded"` // status data exists for this GSTIN
	Vendor          Vendor       `json:"vendor"`
	GSTR1           Lag          `json:"gstr1"`
	GSTR3B          Lag          `json:"gstr3b"`
	StaleDays       int          `json:"staleDays"` // days since checked, -1 if never
	Score           int          `json:"score"`
	Band            Band         `json:"band"`
	Action          string       `json:"action"`
	Reasons         []Reason     `json:"reasons"`
	InterestMonthly Paise        `json:"interestMonthlyPaise"`
}

// Expected is the latest overdue period for each return and frequency on the
// day asked about, shown so the user can see what "behind" is measured from.
type Expected struct {
	GSTR1Monthly    string `json:"gstr1Monthly"`
	GSTR1Quarterly  string `json:"gstr1Quarterly"`
	GSTR3BMonthly   string `json:"gstr3bMonthly"`
	GSTR3BQuarterly string `json:"gstr3bQuarterly"`
}

// ExpectedOn computes Expected.
func ExpectedOn(asOf time.Time, s Settings) Expected {
	return Expected{
		GSTR1Monthly:    LatestDue(asOf, Monthly, s.GSTR1MonthlyDueDay).Label(),
		GSTR1Quarterly:  LatestDue(asOf, Quarterly, s.GSTR1QuarterlyDueDay).Label(),
		GSTR3BMonthly:   LatestDue(asOf, Monthly, s.GSTR3BMonthlyDueDay).Label(),
		GSTR3BQuarterly: LatestDue(asOf, Quarterly, s.GSTR3BQuarterlyDueDay).Label(),
	}
}

// Assess scores one GSTIN against whatever record exists for it.
func Assess(input string, v Vendor, recorded bool, asOf time.Time, s Settings) Assessment {
	a := assess(input, v, recorded, asOf, s)
	if a.Check.Valid && recorded && v.ITC > 0 && a.Band != Low {
		a.Reasons = append(a.Reasons, Reason{
			Basis: "CGST Act, s. 50(3)",
			Text: fmt.Sprintf("If the %s of credit on this vendor has to be reversed after being used, interest runs at about %s a month at the %s a year you set (check current rules).",
				v.ITC, a.InterestMonthly, percent(s.InterestBps)),
		})
	}
	return a
}

func assess(input string, v Vendor, recorded bool, asOf time.Time, s Settings) Assessment {
	a := Assessment{Check: gstin.Check(input), Recorded: recorded, Vendor: v, StaleDays: -1, Reasons: []Reason{}}
	add := func(basis, format string, args ...any) {
		a.Reasons = append(a.Reasons, Reason{Text: fmt.Sprintf(format, args...), Basis: basis})
	}
	if !recorded {
		a.Vendor = Vendor{GSTIN: a.Check.GSTIN}
	}
	a.InterestMonthly = MonthlyInterest(v.ITC, s.InterestBps)

	if !a.Check.Valid {
		a.Score, a.Band = ScoreInvalid, Critical
		a.Action = "Do not claim ITC on an invoice carrying this GSTIN. Ask the vendor for the correct GSTIN and a corrected invoice."
		for _, p := range a.Check.Problems {
			add("GSTIN structure", "Not a valid GSTIN: %s.", p)
		}
		add("CGST Rules, rule 46", "A tax invoice must carry the supplier's GSTIN; one that cannot exist will not match anything in GSTR-2B.")
		return a
	}
	if a.Check.Kind == gstin.KindOther {
		add("GSTIN structure", "Check character is correct but this is not the usual PAN-based layout. Confirm on the portal what kind of registration it is.")
	}
	if !recorded {
		a.Score, a.Band = ScoreUnverified, Unverified
		a.Action = "Look this GSTIN up on the GST portal (Search Taxpayer) and import its status and filing dates."
		add("this tool", "Well-formed, but no status or filing data is recorded for it, so nothing is known about whether it is active or filing.")
		return a
	}

	freq := v.Frequency
	due1, due3 := s.GSTR1MonthlyDueDay, s.GSTR3BMonthlyDueDay
	if freq == Quarterly {
		due1, due3 = s.GSTR1QuarterlyDueDay, s.GSTR3BQuarterlyDueDay
	}
	a.GSTR1 = LagOf(GSTR1, v.LastGSTR1, freq, LatestDue(asOf, freq, due1))
	a.GSTR3B = LagOf(GSTR3B, v.LastGSTR3B, freq, LatestDue(asOf, freq, due3))
	unit := "month"
	if freq == Quarterly {
		unit = "quarter"
	}

	if checked, ok := dateOf(v.CheckedOn); ok {
		a.StaleDays = int(asOf.Sub(checked).Hours() / 24)
	}
	stale := s.StaleDays > 0 && (a.StaleDays < 0 || a.StaleDays > s.StaleDays)
	staleNote := func() {
		if !stale {
			return
		}
		if a.StaleDays < 0 {
			add("this tool", "No date recorded for when this status was read off the portal. Recheck it.")
		} else {
			add("this tool", "Status was read off the portal %d days ago, more than the %d you set. Recheck it.", a.StaleDays, s.StaleDays)
		}
	}

	switch v.Status {
	case StatusCancelled:
		a.Score, a.Band = ScoreCancelled, Critical
		a.Action = "Stop booking ITC on this vendor's invoices. Check every invoice dated on or after the cancellation and recover the GST paid on them from the vendor."
		if v.StatusDate != "" {
			add("CGST Act, s. 29", "Registration cancelled with effect from %s. An invoice dated on or after that day is not from a registered person.", v.StatusDate)
		} else {
			add("CGST Act, s. 29", "Registration cancelled. Record the effective date from the portal to know which invoices it reaches.")
		}
		add("CGST Act, s. 16(2)(c)", "Credit depends on the supplier actually paying the tax; a cancelled supplier is not filing returns to pay it.")
		staleNote()
		return a
	case StatusSuspended:
		a.Score, a.Band = ScoreSuspended, Critical
		a.Action = "Hold ITC and the GST portion of payments on this vendor until the suspension is lifted or the registration is cancelled."
		add("CGST Rules, rule 21A", "Registration suspended%s. A suspended person may not make taxable supplies while it lasts, and suspension usually precedes cancellation.", since(v.StatusDate))
		staleNote()
		return a
	case StatusInactive:
		a.Score, a.Band = ScoreInactive, High
		a.Action = "Treat as not able to issue a valid tax invoice until the portal shows it active again."
		add("GST portal status", "The portal shows this registration as inactive%s.", since(v.StatusDate))
		staleNote()
		return a
	}

	// Active, provisional or not recorded: the filing record decides.
	pts := 0
	switch v.Status {
	case StatusUnknown:
		pts += PointsNoStatus
		add("this tool", "No registration status recorded. Record whether it is Active from the portal.")
	case StatusProvisional:
		pts += PointsProvisional
		add("GST portal status", "Still a provisional registration. Confirm it was converted to a final registration.")
	}

	r1 := a.GSTR1
	switch {
	case !r1.Recorded:
		pts += PointsNotRecorded
		add("this tool", "Last GSTR-1 period not recorded.")
	case r1.Never:
		pts += Points1Never
		add("CGST Act, s. 16(2)(aa); CGST Rules, rule 36(4)", "Never filed GSTR-1, so none of its invoices reach your GSTR-2B and credit on them cannot be taken.")
	case r1.Periods > 0:
		pts += Points1PerPeriod * r1.Periods
		add("CGST Act, s. 16(2)(aa); CGST Rules, rule 36(4)", "GSTR-1 %d %s behind (last filed %s; %s is now overdue). Invoices for %s onwards will not appear in your GSTR-2B, and credit can only be taken on invoices that do.", r1.Periods, plural(unit, r1.Periods), r1.Last, r1.Expected, r1.Oldest)
	}

	r3 := a.GSTR3B
	switch {
	case !r3.Recorded:
		pts += PointsNotRecorded
		add("this tool", "Last GSTR-3B period not recorded.")
	case r3.Never:
		pts += Points3BNever
		add("CGST Act, s. 16(2)(c)", "Never filed GSTR-3B: there is no record of this vendor paying the tax charged on its invoices.")
	case r3.Periods > 0:
		pts += Points3BPerPeriod * r3.Periods
		add("CGST Act, s. 16(2)(c)", "GSTR-3B %d %s behind (last filed %s; %s is now overdue). Credit depends on the tax actually being paid, and GSTR-3B is the return it is paid through.", r3.Periods, plural(unit, r3.Periods), r3.Last, r3.Expected)
		rule37A(add, r3.oldest, asOf)
	}

	if r1.Recorded && !r1.Never && r1.Periods == 0 && r3.Recorded && (r3.Never || r3.Periods >= 2) {
		pts += PointsPattern
		add("this tool", "Files GSTR-1 but not GSTR-3B: its invoices show in your GSTR-2B, so the credit looks available, while the tax behind it is unpaid. This is the pattern most often reversed later with interest.")
	}
	if stale {
		pts += PointsStale
	}
	staleNote()

	if pts > FilingCap {
		pts = FilingCap
	}
	a.Score = pts
	switch {
	case pts >= BandCritical:
		a.Band = Critical
		a.Action = "Hold ITC on this vendor until its returns are filed, and consider holding the GST portion of payments."
	case pts >= BandHigh:
		a.Band = High
		a.Action = "Claim only what appears in GSTR-2B, follow the vendor up on the missing returns, and consider holding the GST portion of payments."
	case pts >= BandWatch:
		a.Band = Watch
		a.Action = "Keep watching. Recheck before your next return and match its invoices against GSTR-2B."
	default:
		a.Band = Low
		a.Action = "No concern from the facts recorded. Keep the routine GSTR-2B match."
		if len(a.Reasons) == 0 {
			add("this tool", "Active, and both returns are filed up to the latest period now overdue.")
		}
	}
	return a
}

// rule37A notes the reversal the rule requires when a supplier has not filed
// GSTR-3B for a period by 30 September after the end of that financial year.
func rule37A(add func(string, string, ...any), oldest Period, asOf time.Time) {
	fyEnd := oldest.FinancialYear() + 1
	trigger := time.Date(fyEnd, time.September, 30, 0, 0, 0, 0, time.UTC)
	if asOf.After(trigger) {
		add("CGST Rules, rule 37A", "The unfiled GSTR-3B for %s was still unfiled on 30 September %d. Credit taken on its invoices for that period is to be reversed (by 30 November %d under the rule — check current rules).", oldest.Label(), fyEnd, fyEnd)
		return
	}
	add("CGST Rules, rule 37A", "If GSTR-3B for %s is still unfiled on 30 September %d, credit taken on its invoices for that period has to be reversed (check current rules).", oldest.Label(), fyEnd)
}

func since(date string) string {
	if date == "" {
		return ""
	}
	return " from " + date
}

func plural(unit string, n int) string {
	if n == 1 {
		return unit
	}
	return unit + "s"
}

func percent(bps int) string {
	if bps%100 == 0 {
		return fmt.Sprintf("%d%%", bps/100)
	}
	return fmt.Sprintf("%d.%02d%%", bps/100, bps%100)
}

// Counts are the totals across a report.
type Counts struct {
	Total      int   `json:"total"`
	Critical   int   `json:"critical"`
	High       int   `json:"high"`
	Watch      int   `json:"watch"`
	Low        int   `json:"low"`
	Unverified int   `json:"unverified"`
	Invalid    int   `json:"invalid"`
	AtRisk     Paise `json:"atRiskPaise"` // ITC on critical and high vendors
	TotalITC   Paise `json:"totalItcPaise"`
}

// Report is a ranked assessment of a list of GSTINs.
type Report struct {
	AsOf       string       `json:"asOf"`
	Expected   Expected     `json:"expected"`
	Rows       []Assessment `json:"rows"`
	Counts     Counts       `json:"counts"`
	Duplicates []string     `json:"duplicates"`
}

// Rank assesses every GSTIN in the pasted text against the register, or every
// vendor in the register when the text holds none, and sorts worst first:
// score, then ITC at stake, then GSTIN.
func Rank(text string, reg *Register, asOf time.Time) Report {
	list := gstin.ParseList(text)
	rep := Report{AsOf: asOf.Format(ISO), Expected: ExpectedOn(asOf, reg.Settings), Rows: []Assessment{}, Duplicates: list.Duplicates}
	inputs := list.GSTINs
	if len(inputs) == 0 {
		for _, v := range reg.Vendors {
			inputs = append(inputs, v.GSTIN)
		}
	}
	for _, in := range inputs {
		v, ok := reg.Find(in)
		rep.Rows = append(rep.Rows, Assess(in, v, ok, asOf, reg.Settings))
	}
	sort.SliceStable(rep.Rows, func(i, j int) bool {
		a, b := rep.Rows[i], rep.Rows[j]
		if a.Score != b.Score {
			return a.Score > b.Score
		}
		if a.Vendor.ITC != b.Vendor.ITC {
			return a.Vendor.ITC > b.Vendor.ITC
		}
		return a.Check.GSTIN < b.Check.GSTIN
	})
	for i := range rep.Rows {
		r := &rep.Rows[i]
		r.Rank = i + 1
		c := &rep.Counts
		c.Total++
		c.TotalITC += r.Vendor.ITC
		if !r.Check.Valid {
			c.Invalid++
		}
		switch r.Band {
		case Critical:
			c.Critical++
			c.AtRisk += r.Vendor.ITC
		case High:
			c.High++
			c.AtRisk += r.Vendor.ITC
		case Watch:
			c.Watch++
		case Low:
			c.Low++
		case Unverified:
			c.Unverified++
		}
	}
	return rep
}
