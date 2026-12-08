package risk

import (
	"bytes"
	"strings"
	"testing"
	"time"
)

// Fixture GSTINs: the made-up PAN ABCDE1234F and its relatives, with check
// characters computed by the gstin package (pinned in its own tests).
const (
	gKA = "29ABCDE1234F1ZW"
	gMH = "27ABCDE1234F1Z0"
	gDL = "07ABCDE1234F2Z1"
	gEx = "27AAPFU0939F1ZV"
)

func day(s string) time.Time {
	t, err := time.Parse(ISO, s)
	if err != nil {
		panic(err)
	}
	return t
}

func TestLatestDueMonthly(t *testing.T) {
	cases := []struct {
		asOf string
		due  int
		want string
	}{
		{"2026-12-08", 11, "Oct 2026"},
		{"2026-12-11", 11, "Oct 2026"}, // due today: not yet overdue
		{"2026-12-12", 11, "Nov 2026"},
		{"2026-12-20", 20, "Oct 2026"},
		{"2026-12-21", 20, "Nov 2026"},
		{"2027-01-05", 11, "Nov 2026"}, // across the year end
		{"2027-03-01", 31, "Jan 2027"}, // day 31 in February clamps to the 28th
	}
	for _, c := range cases {
		if got := LatestDue(day(c.asOf), Monthly, c.due).Label(); got != c.want {
			t.Errorf("LatestDue(%s, monthly, %d) = %s, want %s", c.asOf, c.due, got, c.want)
		}
	}
}

func TestLatestDueQuarterly(t *testing.T) {
	cases := []struct {
		asOf string
		due  int
		want string
	}{
		{"2026-12-08", 13, "Sep 2026"},
		{"2026-10-13", 13, "Jun 2026"},
		{"2026-10-14", 13, "Sep 2026"},
		{"2027-01-14", 13, "Dec 2026"},
		{"2027-04-23", 22, "Mar 2027"},
		{"2027-04-22", 22, "Dec 2026"},
	}
	for _, c := range cases {
		if got := LatestDue(day(c.asOf), Quarterly, c.due).Label(); got != c.want {
			t.Errorf("LatestDue(%s, quarterly, %d) = %s, want %s", c.asOf, c.due, got, c.want)
		}
	}
}

func TestLagOf(t *testing.T) {
	oct := Period{2026, time.October}
	l := LagOf(GSTR3B, "2026-08", Monthly, oct)
	if l.Periods != 2 || l.Oldest != "Sep 2026" || l.Last != "Aug 2026" || !l.Recorded {
		t.Errorf("monthly lag = %+v", l)
	}
	if l := LagOf(GSTR3B, "2026-11", Monthly, oct); l.Periods != 0 {
		t.Errorf("filed ahead of the latest due period: %+v", l)
	}
	// Quarterly: a last period inside a quarter counts as that quarter.
	sep := Period{2026, time.September}
	if l := LagOf(GSTR1, "2026-04", Quarterly, sep); l.Periods != 1 || l.Oldest != "Sep 2026" {
		t.Errorf("quarterly lag = %+v", l)
	}
	if l := LagOf(GSTR1, "2025-12", Quarterly, sep); l.Periods != 3 {
		t.Errorf("quarterly lag over three quarters = %+v", l)
	}
	if l := LagOf(GSTR1, "", Monthly, oct); l.Recorded {
		t.Errorf("blank should be not recorded: %+v", l)
	}
	if l := LagOf(GSTR1, Never, Monthly, oct); !l.Never || !l.Recorded {
		t.Errorf("never: %+v", l)
	}
}

func TestParsePeriod(t *testing.T) {
	good := map[string]string{
		"2026-10": "2026-10", "10-2026": "2026-10", "10/2026": "2026-10", "Oct-2026": "2026-10",
		"oct 2026": "2026-10", "October 2026": "2026-10", "Sept-2026": "2026-09", "3-2027": "2027-03",
		"": "", "never": Never, "Not filed": Never, "NA": "",
	}
	for in, want := range good {
		got, err := ParsePeriod(in)
		if err != nil || got != want {
			t.Errorf("ParsePeriod(%q) = %q, %v; want %q", in, got, err, want)
		}
	}
	for _, in := range []string{"13-2026", "2016-05", "Octo 2026", "2026", "10-26", "2026-10-01"} {
		if _, err := ParsePeriod(in); err == nil {
			t.Errorf("ParsePeriod(%q) accepted", in)
		}
	}
}

func TestParseDate(t *testing.T) {
	for in, want := range map[string]string{
		"2026-11-30": "2026-11-30", "30-11-2026": "2026-11-30", "30/11/2026": "2026-11-30",
		"5-1-2027": "2027-01-05", "30-Nov-2026": "2026-11-30", "": "",
	} {
		got, err := ParseDate(in)
		if err != nil || got != want {
			t.Errorf("ParseDate(%q) = %q, %v; want %q", in, got, err, want)
		}
	}
	for _, in := range []string{"31-02-2026", "11/30/2026", "yesterday"} {
		if _, err := ParseDate(in); err == nil {
			t.Errorf("ParseDate(%q) accepted", in)
		}
	}
}

func TestParseStatus(t *testing.T) {
	for in, want := range map[string]Status{
		"Active": StatusActive, "Cancelled suo-moto": StatusCancelled,
		"Cancelled on application of taxpayer": StatusCancelled, "SUSPENDED": StatusSuspended,
		"Inactive": StatusInactive, "Provisional": StatusProvisional, "": StatusUnknown,
	} {
		got, err := ParseStatus(in)
		if err != nil || got != want {
			t.Errorf("ParseStatus(%q) = %q, %v", in, got, err)
		}
	}
	if _, err := ParseStatus("on holiday"); err == nil {
		t.Error("unknown wording accepted")
	}
}

func TestMoney(t *testing.T) {
	for in, want := range map[string]Paise{
		"1,23,456.78": 12345678, "₹ 5000": 500000, "Rs. 99.5": 9950, ".75": 75, "": 0, "0": 0,
	} {
		got, err := ParseRupees(in)
		if err != nil || got != want {
			t.Errorf("ParseRupees(%q) = %d, %v; want %d", in, got, err, want)
		}
	}
	for _, in := range []string{"-5", "1.234", "12a", "1.", "10000000000000"} {
		if _, err := ParseRupees(in); err == nil {
			t.Errorf("ParseRupees(%q) accepted", in)
		}
	}
	for p, want := range map[Paise]string{
		12345678: "₹1,23,456.78", 5: "₹0.05", 99999: "₹999.99", 100000000: "₹10,00,000.00", 123456789012: "₹1,23,45,67,890.12",
	} {
		if got := p.String(); got != want {
			t.Errorf("Paise(%d) = %s, want %s", p, got, want)
		}
	}
	// ₹1,00,000 at 18% a year is ₹1,500 a month exactly.
	if got := MonthlyInterest(10000000, 1800); got != 150000 {
		t.Errorf("MonthlyInterest = %d", got)
	}
	// ₹1 at 18%: 100 × 1800 / 120000 = 1.5 paise, rounds half up to 2.
	if got := MonthlyInterest(100, 1800); got != 2 {
		t.Errorf("rounding = %d", got)
	}
	if MonthlyInterest(100, 0) != 0 || MonthlyInterest(-5, 1800) != 0 {
		t.Error("zero cases")
	}
}

func vendor(g string, status Status, r1, r3 string) Vendor {
	return Vendor{GSTIN: g, Status: status, LastGSTR1: r1, LastGSTR3B: r3, CheckedOn: "2026-12-01"}
}

func assessV(t *testing.T, v Vendor, asOf string) Assessment {
	t.Helper()
	v, err := v.Normalise()
	if err != nil {
		t.Fatalf("Normalise: %v", err)
	}
	return Assess(v.GSTIN, v, true, day(asOf), DefaultSettings())
}

func hasBasis(a Assessment, basis string) bool {
	for _, r := range a.Reasons {
		if strings.Contains(r.Basis, basis) {
			return true
		}
	}
	return false
}

func TestAssessInvalid(t *testing.T) {
	a := Assess("29ABCDE1234F1ZX", Vendor{}, false, day("2026-12-08"), DefaultSettings())
	if a.Score != ScoreInvalid || a.Band != Critical || a.Check.Valid {
		t.Fatalf("got %+v", a)
	}
	if !hasBasis(a, "rule 46") {
		t.Errorf("reasons = %+v", a.Reasons)
	}
}

func TestAssessUnverified(t *testing.T) {
	a := Assess(gKA, Vendor{}, false, day("2026-12-08"), DefaultSettings())
	if a.Score != ScoreUnverified || a.Band != Unverified || a.Vendor.GSTIN != gKA {
		t.Fatalf("got %+v", a)
	}
}

func TestAssessStatuses(t *testing.T) {
	c := vendor(gKA, StatusCancelled, "2026-10", "2026-10")
	c.StatusDate = "2026-09-15"
	a := assessV(t, c, "2026-12-08")
	if a.Score != ScoreCancelled || a.Band != Critical || !strings.Contains(a.Reasons[0].Text, "2026-09-15") {
		t.Errorf("cancelled: %+v", a)
	}
	if a := assessV(t, vendor(gKA, StatusSuspended, "", ""), "2026-12-08"); a.Score != ScoreSuspended || !hasBasis(a, "21A") {
		t.Errorf("suspended: %+v", a)
	}
	if a := assessV(t, vendor(gKA, StatusInactive, "", ""), "2026-12-08"); a.Score != ScoreInactive || a.Band != High {
		t.Errorf("inactive: %+v", a)
	}
}

func TestAssessActiveUpToDate(t *testing.T) {
	// On 8 Dec 2026 the latest overdue month for both returns is October.
	a := assessV(t, vendor(gKA, StatusActive, "2026-10", "2026-10"), "2026-12-08")
	if a.Score != 0 || a.Band != Low || len(a.Reasons) != 1 {
		t.Errorf("got %+v", a)
	}
}

func TestAssessGSTR1BehindBlocksCredit(t *testing.T) {
	a := assessV(t, vendor(gKA, StatusActive, "2026-08", "2026-10"), "2026-12-08")
	if a.GSTR1.Periods != 2 || a.Score != 2*Points1PerPeriod || a.Band != Watch {
		t.Errorf("got score %d band %s lag %+v", a.Score, a.Band, a.GSTR1)
	}
	if !hasBasis(a, "36(4)") || !hasBasis(a, "16(2)(aa)") {
		t.Errorf("reasons = %+v", a.Reasons)
	}
}

func TestAssessFilesGSTR1ButNot3B(t *testing.T) {
	// GSTR-1 current, GSTR-3B three months behind: 3×20 + pattern 10 = 70.
	a := assessV(t, vendor(gKA, StatusActive, "2026-10", "2026-07"), "2026-12-08")
	if a.GSTR3B.Periods != 3 || a.Score != 3*Points3BPerPeriod+PointsPattern || a.Band != High {
		t.Errorf("got score %d band %s", a.Score, a.Band)
	}
	if !hasBasis(a, "16(2)(c)") || !hasBasis(a, "37A") {
		t.Errorf("reasons = %+v", a.Reasons)
	}
}

func TestAssessCapAndNever(t *testing.T) {
	a := assessV(t, vendor(gKA, StatusActive, Never, Never), "2026-12-08")
	if a.Score != FilingCap || a.Band != Critical {
		t.Errorf("never filed anything: %d %s", a.Score, a.Band)
	}
	if a.Score >= ScoreSuspended {
		t.Error("filing lag outranked a suspended registration")
	}
	// Never filed GSTR-3B but GSTR-1 current: 60 + pattern 10.
	if a := assessV(t, vendor(gKA, StatusActive, "2026-10", Never), "2026-12-08"); a.Score != Points3BNever+PointsPattern {
		t.Errorf("GSTR-1 only filer: %d", a.Score)
	}
}

func TestAssessNotRecordedAndStale(t *testing.T) {
	v := vendor(gKA, StatusUnknown, "", "")
	v.CheckedOn = "2026-10-01"
	a := assessV(t, v, "2026-12-08")
	want := PointsNoStatus + 2*PointsNotRecorded + PointsStale
	if a.Score != want || a.StaleDays != 68 {
		t.Errorf("score %d (want %d), stale %d", a.Score, want, a.StaleDays)
	}
}

func TestAssessQuarterlyFiler(t *testing.T) {
	v := vendor(gKA, StatusActive, "2026-09", "2026-09")
	v.Frequency = Quarterly
	if a := assessV(t, v, "2026-12-08"); a.Score != 0 {
		t.Errorf("a QRMP filer up to the September quarter is current on 8 Dec: %+v", a)
	}
	if a := assessV(t, v, "2027-01-25"); a.GSTR3B.Periods != 1 || a.GSTR1.Periods != 1 {
		t.Errorf("after the December quarter's due dates: %+v %+v", a.GSTR1, a.GSTR3B)
	}
}

func TestRule37ATrigger(t *testing.T) {
	// GSTR-3B last filed Jan 2025: Feb 2025 is in FY 2024-25, whose 30 September is 2025-09-30.
	a := assessV(t, vendor(gKA, StatusActive, "2026-10", "2025-01"), "2026-12-08")
	found := false
	for _, r := range a.Reasons {
		if r.Basis == "CGST Rules, rule 37A" && strings.Contains(r.Text, "still unfiled on 30 September 2025") {
			found = true
		}
	}
	if !found {
		t.Errorf("reasons = %+v", a.Reasons)
	}
	// Last filed Aug 2026: Sep 2026 is in FY 2026-27, deadline ahead in Sept 2027.
	a = assessV(t, vendor(gKA, StatusActive, "2026-10", "2026-08"), "2026-12-08")
	if !hasBasis(a, "37A") || !strings.Contains(a.Reasons[1].Text, "30 September 2027") {
		t.Errorf("reasons = %+v", a.Reasons)
	}
}

func TestInterestReason(t *testing.T) {
	v := vendor(gKA, StatusCancelled, "", "")
	v.ITC = 10000000
	a := assessV(t, v, "2026-12-08")
	if a.InterestMonthly != 150000 || !hasBasis(a, "50(3)") {
		t.Errorf("got %+v", a)
	}
	v = vendor(gKA, StatusActive, "2026-10", "2026-10")
	v.ITC = 10000000
	if a := assessV(t, v, "2026-12-08"); hasBasis(a, "50(3)") {
		t.Error("interest note on a low-risk vendor")
	}
}

func TestRankOrderAndCounts(t *testing.T) {
	reg := New()
	put := func(v Vendor) {
		if _, err := reg.Put(v); err != nil {
			t.Fatal(err)
		}
	}
	small := vendor(gKA, StatusCancelled, "", "")
	small.ITC = 100
	big := vendor(gMH, StatusCancelled, "", "")
	big.ITC = 900000
	put(small)
	put(big)
	put(vendor(gDL, StatusActive, "2026-10", "2026-10"))

	text := strings.Join([]string{gDL, gKA, gMH, gEx, "29ABCDE1234F1ZX", gKA}, "\n")
	rep := Rank(text, reg, day("2026-12-08"))
	order := []string{"29ABCDE1234F1ZX", gMH, gKA, gEx, gDL}
	if len(rep.Rows) != len(order) {
		t.Fatalf("rows = %d", len(rep.Rows))
	}
	for i, g := range order {
		if rep.Rows[i].Check.GSTIN != g || rep.Rows[i].Rank != i+1 {
			t.Errorf("row %d = %s (rank %d), want %s", i, rep.Rows[i].Check.GSTIN, rep.Rows[i].Rank, g)
		}
	}
	c := rep.Counts
	if c.Total != 5 || c.Critical != 3 || c.Invalid != 1 || c.Unverified != 1 || c.Low != 1 || c.AtRisk != 900100 {
		t.Errorf("counts = %+v", c)
	}
	if len(rep.Duplicates) != 1 || rep.Duplicates[0] != gKA {
		t.Errorf("duplicates = %v", rep.Duplicates)
	}
	if rep.Expected.GSTR1Monthly != "Oct 2026" || rep.Expected.GSTR1Quarterly != "Sep 2026" {
		t.Errorf("expected = %+v", rep.Expected)
	}

	// No list: the whole register.
	if all := Rank("  ", reg, day("2026-12-08")); len(all.Rows) != 3 {
		t.Errorf("whole register = %d rows", len(all.Rows))
	}
}

func TestRegisterPutRejectsInvalid(t *testing.T) {
	reg := New()
	if _, err := reg.Put(Vendor{GSTIN: "29ABCDE1234F1ZX"}); err == nil {
		t.Error("invalid GSTIN stored")
	}
	if _, err := reg.Put(Vendor{GSTIN: gKA, LastGSTR1: "13-2026"}); err == nil {
		t.Error("bad period stored")
	}
	v, err := reg.Put(Vendor{GSTIN: strings.ToLower(gKA), Status: "Active", LastGSTR1: "Oct-2026", Frequency: "QRMP"})
	if err != nil || v.GSTIN != gKA || v.LastGSTR1 != "2026-10" || v.Frequency != Quarterly {
		t.Errorf("normalised = %+v, %v", v, err)
	}
	if _, err := reg.Put(Vendor{GSTIN: gKA, Name: "Replaced"}); err != nil || len(reg.Vendors) != 1 || reg.Vendors[0].Name != "Replaced" {
		t.Errorf("replace failed: %+v", reg.Vendors)
	}
	if !reg.Remove(gKA) || reg.Remove(gKA) {
		t.Error("remove")
	}
}

func TestSettingsValidate(t *testing.T) {
	if err := DefaultSettings().Validate(); err != nil {
		t.Fatal(err)
	}
	bad := []Settings{DefaultSettings(), DefaultSettings(), DefaultSettings()}
	bad[0].GSTR3BMonthlyDueDay = 45
	bad[1].InterestBps = 180000
	bad[2].StaleDays = -1
	for i, s := range bad {
		if s.Validate() == nil {
			t.Errorf("bad settings %d accepted", i)
		}
	}
}

func TestStatusCSVRoundTripAndAliases(t *testing.T) {
	in := "\ufeffGSTIN/UIN,Legal Name,Taxpayer Status,Date of Cancellation,Last GSTR-1,Last GSTR-3B,Filing Frequency,ITC at stake,Checked on,Remarks,Extra\n" +
		gKA + ",=SUM(1),Cancelled suo-moto,15/09/2026,08-2026,Aug-2026,Monthly,\"1,23,456.78\",01-12-2026,from portal,ignored\n" +
		gMH + ",Beta Traders,Active,,10-2026,never,QRMP,,2026-12-01,,\n" +
		"29ABCDE1234F1ZX,Typo Co,Active,,,,,,,,\n" +
		gDL + ",Bad Period,Active,,13-2026,,,,,,\n" +
		gDL + ",Bad ITC,Active,,,,,-5,,,\n" +
		",,,,,,,,,,\n" +
		gMH + ",Beta Traders Pvt Ltd,Active,,10-2026,10-2026,QRMP,,2026-12-02,,\n"
	vendors, warnings, err := ReadStatusCSV(strings.NewReader(in))
	if err != nil {
		t.Fatal(err)
	}
	if len(vendors) != 2 {
		t.Fatalf("vendors = %+v", vendors)
	}
	if len(warnings) != 4 || !strings.Contains(warnings[0], "line 4") || !strings.Contains(warnings[3], "the later row is kept") {
		t.Errorf("warnings = %q", warnings)
	}
	ka := vendors[0]
	if ka.Status != StatusCancelled || ka.StatusDate != "2026-09-15" || ka.ITC != 12345678 || ka.LastGSTR3B != "2026-08" || ka.CheckedOn != "2026-12-01" || ka.Note != "from portal" {
		t.Errorf("ka = %+v", ka)
	}
	if mh := vendors[1]; mh.Name != "Beta Traders Pvt Ltd" || mh.LastGSTR3B != "2026-10" || mh.Frequency != Quarterly {
		t.Errorf("mh = %+v", mh)
	}

	reg := New()
	for _, v := range vendors {
		if _, err := reg.Put(v); err != nil {
			t.Fatal(err)
		}
	}
	var buf bytes.Buffer
	if err := WriteStatusCSV(&buf, reg); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(buf.String(), "'=SUM") {
		t.Errorf("formula not neutralised: %s", buf.String())
	}
	back, warns, err := ReadStatusCSV(&buf)
	if err != nil || len(warns) != 0 || len(back) != 2 {
		t.Fatalf("round trip: %v %v %d", err, warns, len(back))
	}
	for i := range back {
		want := reg.Vendors[i]
		if want.Name[0] == '=' {
			want.Name = "'" + want.Name
		}
		if back[i] != want {
			t.Errorf("round trip %d: %+v != %+v", i, back[i], want)
		}
	}
}

func TestStatusCSVNeedsGSTINColumn(t *testing.T) {
	if _, _, err := ReadStatusCSV(strings.NewReader("name,status\nA,Active\n")); err == nil {
		t.Error("accepted a file with no GSTIN column")
	}
	if _, _, err := ReadStatusCSV(strings.NewReader("")); err == nil {
		t.Error("accepted an empty file")
	}
}

func TestReportCSV(t *testing.T) {
	reg := New()
	v := vendor(gKA, StatusCancelled, "", "")
	v.Name = "Acme"
	v.ITC = 10000000
	if _, err := reg.Put(v); err != nil {
		t.Fatal(err)
	}
	var buf bytes.Buffer
	if err := WriteReportCSV(&buf, Rank(gKA+"\n"+gMH, reg, day("2026-12-08"))); err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimSpace(buf.String()), "\n")
	if len(lines) != 3 || !strings.HasPrefix(lines[1], "1,"+gKA+",Acme,true,Karnataka,ABCDE1234F,cancelled") ||
		!strings.Contains(lines[1], "100000.00,1500.00") || !strings.Contains(lines[2], "not checked") {
		t.Errorf("report:\n%s", buf.String())
	}
}
