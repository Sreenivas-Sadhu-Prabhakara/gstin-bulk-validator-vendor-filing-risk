package risk

import (
	"encoding/csv"
	"errors"
	"fmt"
	"io"
	"strconv"
	"strings"
	"unicode"
)

// Column names this tool writes, and the other headings it recognises for
// each when reading a sheet someone else made.
var columns = []struct {
	key     string
	aliases []string
}{
	{"gstin", []string{"gstin", "gstinuin", "gstno", "gstnumber", "gstinofsupplier", "suppliergstin"}},
	{"name", []string{"name", "legalname", "tradename", "vendor", "vendorname", "suppliername", "legalnameofbusiness"}},
	{"status", []string{"status", "gstinstatus", "taxpayerstatus", "gststatus", "registrationstatus"}},
	{"status_date", []string{"statusdate", "effectivedate", "dateofcancellation", "cancellationdate", "effectivedateofcancellation", "suspensiondate"}},
	{"last_gstr1", []string{"lastgstr1", "gstr1", "lastgstr1period", "gstr1lastfiled", "gstr1period"}},
	{"last_gstr3b", []string{"lastgstr3b", "gstr3b", "lastgstr3bperiod", "gstr3blastfiled", "gstr3bperiod"}},
	{"frequency", []string{"frequency", "filingfrequency", "returnfrequency", "qrmp"}},
	{"itc_at_stake", []string{"itcatstake", "itc", "itcamount", "itcinr", "itcrs"}},
	{"checked_on", []string{"checkedon", "checked", "lastchecked", "verifiedon", "checkdate"}},
	{"note", []string{"note", "notes", "remarks", "comment"}},
}

func headerKey(h string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(h) {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			b.WriteRune(r)
		}
	}
	k := b.String()
	for _, c := range columns {
		for _, a := range c.aliases {
			if k == a {
				return c.key
			}
		}
	}
	return ""
}

// ReadStatusCSV reads vendor status rows. The first row is the header; only a
// GSTIN column is required, and headings are matched loosely ("GSTIN/UIN",
// "Last GSTR-3B", "Date of cancellation"). A row that cannot be read is
// skipped with a warning naming its line, rather than failing the whole file.
func ReadStatusCSV(r io.Reader) ([]Vendor, []string, error) {
	reader := csv.NewReader(r)
	reader.FieldsPerRecord = -1
	reader.TrimLeadingSpace = true
	header, err := reader.Read()
	if errors.Is(err, io.EOF) {
		return nil, nil, errors.New("the file is empty")
	}
	if err != nil {
		return nil, nil, fmt.Errorf("could not read the header row: %w", err)
	}
	index := map[string]int{}
	for i, h := range header {
		if i == 0 {
			h = strings.TrimPrefix(h, "\ufeff") // Excel's byte-order mark
		}
		if k := headerKey(h); k != "" {
			if _, dup := index[k]; !dup {
				index[k] = i
			}
		}
	}
	if _, ok := index["gstin"]; !ok {
		return nil, nil, errors.New("no GSTIN column: the first row must be headings, one of them GSTIN")
	}

	var vendors []Vendor
	warnings := []string{}
	seen := map[string]int{}
	for {
		row, err := reader.Read()
		if errors.Is(err, io.EOF) {
			break
		}
		line, _ := reader.FieldPos(0)
		if err != nil {
			warnings = append(warnings, fmt.Sprintf("line %d: %v", line, err))
			continue
		}
		cell := func(k string) string {
			if i, ok := index[k]; ok && i < len(row) {
				return strings.TrimSpace(row[i])
			}
			return ""
		}
		if strings.Join(row, "") == "" {
			continue
		}
		itc, err := ParseRupees(cell("itc_at_stake"))
		if err != nil {
			warnings = append(warnings, fmt.Sprintf("line %d: ITC at stake %v", line, err))
			continue
		}
		v, err := Vendor{
			GSTIN:      cell("gstin"),
			Name:       cell("name"),
			Status:     Status(cell("status")),
			StatusDate: cell("status_date"),
			LastGSTR1:  cell("last_gstr1"),
			LastGSTR3B: cell("last_gstr3b"),
			Frequency:  Frequency(cell("frequency")),
			ITC:        itc,
			CheckedOn:  cell("checked_on"),
			Note:       cell("note"),
		}.Normalise()
		if err != nil {
			warnings = append(warnings, fmt.Sprintf("line %d: %v", line, err))
			continue
		}
		if prev, dup := seen[v.GSTIN]; dup {
			warnings = append(warnings, fmt.Sprintf("line %d: %s already given on line %d; the later row is kept", line, v.GSTIN, prev))
			for i := range vendors {
				if vendors[i].GSTIN == v.GSTIN {
					vendors[i] = v
				}
			}
			continue
		}
		seen[v.GSTIN] = line
		vendors = append(vendors, v)
	}
	return vendors, warnings, nil
}

// safe stops a cell that starts with = + - @ from being run as a formula when
// the CSV is opened in a spreadsheet. Vendor names are typed by people.
func safe(s string) string {
	if s != "" && strings.ContainsRune("=+-@\t\r", rune(s[0])) {
		return "'" + s
	}
	return s
}

// WriteStatusCSV writes the vendor master in the shape ReadStatusCSV reads, so
// an export can be edited in a spreadsheet and imported back.
func WriteStatusCSV(w io.Writer, reg *Register) error {
	out := csv.NewWriter(w)
	head := make([]string, len(columns))
	for i, c := range columns {
		head[i] = c.key
	}
	if err := out.Write(head); err != nil {
		return err
	}
	for _, v := range reg.Vendors {
		itc := ""
		if v.ITC > 0 {
			itc = v.ITC.Plain()
		}
		if err := out.Write([]string{
			v.GSTIN, safe(v.Name), string(v.Status), v.StatusDate, v.LastGSTR1, v.LastGSTR3B,
			string(v.Frequency), itc, v.CheckedOn, safe(v.Note),
		}); err != nil {
			return err
		}
	}
	out.Flush()
	return out.Error()
}

// WriteReportCSV writes a ranked report for the people who will act on it.
func WriteReportCSV(w io.Writer, rep Report) error {
	out := csv.NewWriter(w)
	if err := out.Write([]string{
		"rank", "gstin", "name", "valid", "state", "pan", "status", "frequency",
		"last_gstr1", "gstr1_behind", "last_gstr3b", "gstr3b_behind",
		"score", "band", "itc_at_stake", "interest_per_month", "action", "reasons", "as_of",
	}); err != nil {
		return err
	}
	for _, r := range rep.Rows {
		reasons := make([]string, len(r.Reasons))
		for i, x := range r.Reasons {
			reasons[i] = x.Text + " [" + x.Basis + "]"
		}
		behind := func(l Lag) string {
			if !l.Recorded || l.Never {
				return ""
			}
			return strconv.Itoa(l.Periods)
		}
		itc, interest := "", ""
		if r.Vendor.ITC > 0 {
			itc, interest = r.Vendor.ITC.Plain(), r.InterestMonthly.Plain()
		}
		status := string(r.Vendor.Status)
		if !r.Recorded {
			status = "not checked"
		}
		if err := out.Write([]string{
			strconv.Itoa(r.Rank), safe(r.Check.GSTIN), safe(r.Vendor.Name), strconv.FormatBool(r.Check.Valid),
			r.Check.State, r.Check.PAN, status, string(r.Vendor.Frequency),
			r.GSTR1.Last, behind(r.GSTR1), r.GSTR3B.Last, behind(r.GSTR3B),
			strconv.Itoa(r.Score), string(r.Band), itc, interest, r.Action, safe(strings.Join(reasons, " | ")), rep.AsOf,
		}); err != nil {
			return err
		}
	}
	out.Flush()
	return out.Error()
}
