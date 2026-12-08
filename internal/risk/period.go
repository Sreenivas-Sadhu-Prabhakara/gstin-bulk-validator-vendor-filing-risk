package risk

import (
	"fmt"
	"strconv"
	"strings"
	"time"
)

// Period is a GST tax period: a calendar month. A quarterly return is filed
// for the quarter that ends in its month (June, September, December, March).
type Period struct {
	Year  int        `json:"year"`
	Month time.Month `json:"month"`
}

// index counts months from year zero so periods subtract cleanly.
func (p Period) index() int { return p.Year*12 + int(p.Month) - 1 }

func fromIndex(i int) Period { return Period{Year: i / 12, Month: time.Month(i%12 + 1)} }

// Add moves a period by n months.
func (p Period) Add(n int) Period { return fromIndex(p.index() + n) }

// QuarterEnd is the last month of the quarter the period falls in.
func (p Period) QuarterEnd() Period {
	m := (int(p.Month) + 2) / 3 * 3
	return Period{Year: p.Year, Month: time.Month(m)}
}

// Key is the stored form, YYYY-MM.
func (p Period) Key() string { return fmt.Sprintf("%04d-%02d", p.Year, int(p.Month)) }

// Label is the display form, "Oct 2026".
func (p Period) Label() string { return p.Month.String()[:3] + " " + strconv.Itoa(p.Year) }

// FinancialYear is the Indian financial year (April to March) the period
// belongs to, named by the year it starts in.
func (p Period) FinancialYear() int {
	if p.Month >= time.April {
		return p.Year
	}
	return p.Year - 1
}

// Never is the stored value for "this return has never been filed", which is
// a different fact from "nobody recorded when it was last filed".
const Never = "never"

var monthNames = map[string]time.Month{}

func init() {
	for m := time.January; m <= time.December; m++ {
		name := strings.ToLower(m.String())
		monthNames[name] = m
		monthNames[name[:3]] = m
	}
	monthNames["sept"] = time.September
}

// ParsePeriod reads a tax period in the shapes it turns up in: 2026-10,
// 10-2026, 10/2026, Oct-2026, Oct 2026, October 2026. It returns the period's
// stored key, Never for "never", "none", "nil" or "not filed", or "" for a
// blank cell.
func ParsePeriod(raw string) (string, error) {
	s := strings.ToLower(strings.TrimSpace(raw))
	switch s {
	case "", "-", "na", "n/a":
		return "", nil
	case Never, "none", "nil", "not filed", "notfiled":
		return Never, nil
	}
	p, err := parsePeriod(s)
	if err != nil {
		return "", fmt.Errorf("%q is not a tax period: use YYYY-MM, MM-YYYY or Mon-YYYY", strings.TrimSpace(raw))
	}
	return p.Key(), nil
}

func parsePeriod(s string) (Period, error) {
	parts := strings.FieldsFunc(s, func(r rune) bool { return r == '-' || r == '/' || r == ' ' || r == '.' })
	if len(parts) != 2 {
		return Period{}, fmt.Errorf("two parts expected")
	}
	a, b := parts[0], parts[1]
	if m, ok := monthNames[a]; ok {
		y, err := year(b)
		return Period{Year: y, Month: m}, err
	}
	if len(a) == 4 {
		y, err := year(a)
		if err != nil {
			return Period{}, err
		}
		m, err := month(b)
		return Period{Year: y, Month: m}, err
	}
	m, err := month(a)
	if err != nil {
		return Period{}, err
	}
	y, err := year(b)
	return Period{Year: y, Month: m}, err
}

func year(s string) (int, error) {
	y, err := strconv.Atoi(s)
	if err != nil || len(s) != 4 || y < 2017 || y > 2100 {
		// GST began in July 2017; nothing earlier is a GST period.
		return 0, fmt.Errorf("bad year")
	}
	return y, nil
}

func month(s string) (time.Month, error) {
	m, err := strconv.Atoi(s)
	if err != nil || m < 1 || m > 12 {
		return 0, fmt.Errorf("bad month")
	}
	return time.Month(m), nil
}

// periodFromKey reads a stored key back. Callers only pass keys this package
// wrote, so a bad key is reported as not set.
func periodFromKey(key string) (Period, bool) {
	if len(key) != 7 || key[4] != '-' {
		return Period{}, false
	}
	y, err1 := strconv.Atoi(key[:4])
	m, err2 := strconv.Atoi(key[5:])
	if err1 != nil || err2 != nil || m < 1 || m > 12 {
		return Period{}, false
	}
	return Period{Year: y, Month: time.Month(m)}, true
}

// PeriodLabel turns a stored key into its display form.
func PeriodLabel(key string) string {
	if key == Never {
		return "never filed"
	}
	if p, ok := periodFromKey(key); ok {
		return p.Label()
	}
	return ""
}

// ISO is the date format stored and sent: YYYY-MM-DD.
const ISO = "2006-01-02"

// ParseDate reads a calendar date as YYYY-MM-DD, DD-MM-YYYY, DD/MM/YYYY or
// DD-Mon-YYYY (the portal and most Indian spreadsheets write the day first).
// It returns the date as YYYY-MM-DD, or "" for a blank cell.
func ParseDate(raw string) (string, error) {
	s := strings.TrimSpace(raw)
	if s == "" || s == "-" {
		return "", nil
	}
	for _, layout := range []string{ISO, "02-01-2006", "02/01/2006", "2-1-2006", "2/1/2006", "02-Jan-2006", "2-Jan-2006", "02 Jan 2006"} {
		if t, err := time.Parse(layout, s); err == nil {
			return t.Format(ISO), nil
		}
	}
	return "", fmt.Errorf("%q is not a date: use YYYY-MM-DD or DD-MM-YYYY", s)
}

// dateOf reads a stored YYYY-MM-DD. ok is false for "".
func dateOf(s string) (time.Time, bool) {
	t, err := time.Parse(ISO, s)
	return t, err == nil
}

// dueDate is day d of the given month, pulled back to the month's last day if
// the month is shorter.
func dueDate(p Period, d int) time.Time {
	last := time.Date(p.Year, p.Month+1, 0, 0, 0, 0, 0, time.UTC).Day()
	if d > last {
		d = last
	}
	return time.Date(p.Year, p.Month, d, 0, 0, 0, 0, time.UTC)
}

// Today is the current calendar day as a midnight UTC instant.
func Today() time.Time {
	now := time.Now()
	return time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.UTC)
}
