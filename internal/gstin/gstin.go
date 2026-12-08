// Package gstin checks a Goods and Services Tax Identification Number offline:
// its shape, its check character, the state code it starts with and the PAN
// embedded in it.
//
// A GSTIN that passes here is well formed. It is not proof that the
// registration exists or is active — only the GST portal knows that — but a
// GSTIN that fails here cannot be a real registration, which is the cheapest
// mistake in a vendor master to catch.
package gstin

import (
	"regexp"
	"strings"
	"unicode"
)

// Length of every GSTIN.
const Length = 15

// alphabet is the base-36 code set the check character is computed over.
const alphabet = "0123456789ABCDEFGHIJKLMNOPQRSTUVWXYZ"

// regular is the layout of a PAN-based GSTIN, the kind a supplier's invoice
// carries: two-digit state code, the ten-character PAN, the entity number
// (1–9 then A–Z for further registrations under the same PAN in the same
// state), the letter Z, then the check character.
var regular = regexp.MustCompile(`^[0-9]{2}[A-Z]{5}[0-9]{4}[A-Z][1-9A-Z]Z[0-9A-Z]$`)

// Kind says which layout a GSTIN follows.
type Kind string

const (
	// KindRegular is the PAN-based layout used by ordinary registrations.
	KindRegular Kind = "regular"
	// KindOther is a 15-character identifier with a correct check character
	// that does not follow the PAN layout — the shapes used for some special
	// registrations. The portal decides what it is.
	KindOther Kind = "other"
)

// Result is everything that can be said about a GSTIN without the portal.
type Result struct {
	Input      string   `json:"input"`                   // what was typed, trimmed
	GSTIN      string   `json:"gstin"`                   // normalised: upper case, no spaces or hyphens
	Valid      bool     `json:"valid"`                   // shape, state code and check character all correct
	Kind       Kind     `json:"kind,omitempty"`          // set when Valid
	StateCode  string   `json:"stateCode"`               // first two characters
	State      string   `json:"state"`                   // name for the state code, empty if unknown
	PAN        string   `json:"pan,omitempty"`           // characters 3–12 for a regular GSTIN
	EntityType string   `json:"entityType"`              // from the PAN's fourth character
	Problems   []string `json:"problems"`                // why it is not valid, in plain words
	Expected   string   `json:"expectedCheck,omitempty"` // the check character the first 14 imply
}

// Normalise upper-cases and strips the spaces, hyphens and dots that creep
// in when a GSTIN is copied out of a PDF or typed in groups.
func Normalise(s string) string {
	var b strings.Builder
	for _, r := range strings.TrimSpace(s) {
		switch {
		case r == ' ' || r == '-' || r == '.' || r == '\t' || r == ' ':
			continue
		default:
			b.WriteRune(unicode.ToUpper(r))
		}
	}
	return b.String()
}

// CheckChar computes the check character for the first 14 characters of a
// GSTIN. Each character's base-36 value is multiplied by 1 and 2 alternately
// from the left; each product contributes its base-36 quotient plus remainder;
// the check value is (36 − sum mod 36) mod 36. ok is false if the input is not
// 14 characters from the code set.
func CheckChar(first14 string) (byte, bool) {
	if len(first14) != Length-1 {
		return 0, false
	}
	sum := 0
	for i := 0; i < len(first14); i++ {
		v := strings.IndexByte(alphabet, first14[i])
		if v < 0 {
			return 0, false
		}
		factor := 1
		if i%2 == 1 {
			factor = 2
		}
		p := v * factor
		sum += p/36 + p%36
	}
	return alphabet[(36-sum%36)%36], true
}

// Check validates one GSTIN.
func Check(input string) Result {
	r := Result{Input: strings.TrimSpace(input), Problems: []string{}}
	g := Normalise(input)
	r.GSTIN = g

	if g == "" {
		r.Problems = append(r.Problems, "empty")
		return r
	}
	if len(g) != Length {
		r.Problems = append(r.Problems, lengthProblem(len(g)))
	}
	for i := 0; i < len(g); i++ {
		if strings.IndexByte(alphabet, g[i]) < 0 {
			r.Problems = append(r.Problems, "contains characters other than A–Z and 0–9")
			break
		}
	}
	if len(g) >= 2 {
		r.StateCode = g[:2]
		r.State = StateName(r.StateCode)
		if r.State == "" {
			r.Problems = append(r.Problems, "state code "+r.StateCode+" is not a GST state or territory code")
		}
	}
	if len(r.Problems) > 0 {
		return r
	}

	isRegular := regular.MatchString(g)
	if isRegular {
		r.PAN = g[2:12]
		r.EntityType = EntityType(g[5])
	}
	want, _ := CheckChar(g[:14])
	if g[14] != want {
		r.Expected = string(want)
		r.Problems = append(r.Problems, "check character is "+string(g[14])+" but the first 14 characters give "+string(want)+" — a typo somewhere in the GSTIN")
		if !isRegular {
			r.Problems = append(r.Problems, layoutProblem(g))
		}
		return r
	}
	r.Valid = true
	r.Kind = KindOther
	if isRegular {
		r.Kind = KindRegular
	}
	return r
}

func lengthProblem(n int) string {
	if n < Length {
		return "too short: " + itoa(n) + " characters, a GSTIN has 15"
	}
	return "too long: " + itoa(n) + " characters, a GSTIN has 15"
}

// layoutProblem names the first position where a GSTIN departs from the
// regular layout, so the person fixing it knows where to look.
func layoutProblem(g string) string {
	isDigit := func(c byte) bool { return c >= '0' && c <= '9' }
	isUpper := func(c byte) bool { return c >= 'A' && c <= 'Z' }
	switch {
	case !isUpper(g[2]) || !isUpper(g[3]) || !isUpper(g[4]) || !isUpper(g[5]) || !isUpper(g[6]):
		return "characters 3–7 should be the five letters that start the PAN"
	case !isDigit(g[7]) || !isDigit(g[8]) || !isDigit(g[9]) || !isDigit(g[10]):
		return "characters 8–11 should be the four digits of the PAN"
	case !isUpper(g[11]):
		return "character 12 should be the PAN's final letter"
	case g[12] == '0':
		return "character 13 (the entity number) cannot be 0"
	case g[13] != 'Z':
		return "character 14 is normally Z"
	}
	return "does not follow the PAN-based layout"
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	var buf [20]byte
	i := len(buf)
	for n > 0 {
		i--
		buf[i] = byte('0' + n%10)
		n /= 10
	}
	return string(buf[i:])
}

// EntityType reads the fourth character of a PAN, which says what kind of
// holder it belongs to.
func EntityType(c byte) string {
	switch c {
	case 'P':
		return "Individual"
	case 'C':
		return "Company"
	case 'H':
		return "Hindu undivided family"
	case 'F':
		return "Firm / LLP"
	case 'A':
		return "Association of persons"
	case 'T':
		return "Trust"
	case 'B':
		return "Body of individuals"
	case 'L':
		return "Local authority"
	case 'J':
		return "Artificial juridical person"
	case 'G':
		return "Government"
	}
	return ""
}

// states are the GST state and union-territory codes. 25 (Daman and Diu) and
// 28 (Andhra Pradesh before bifurcation) are kept because older registrations
// still carry them.
var states = map[string]string{
	"01": "Jammu and Kashmir", "02": "Himachal Pradesh", "03": "Punjab", "04": "Chandigarh",
	"05": "Uttarakhand", "06": "Haryana", "07": "Delhi", "08": "Rajasthan", "09": "Uttar Pradesh",
	"10": "Bihar", "11": "Sikkim", "12": "Arunachal Pradesh", "13": "Nagaland", "14": "Manipur",
	"15": "Mizoram", "16": "Tripura", "17": "Meghalaya", "18": "Assam", "19": "West Bengal",
	"20": "Jharkhand", "21": "Odisha", "22": "Chhattisgarh", "23": "Madhya Pradesh", "24": "Gujarat",
	"25": "Daman and Diu (old code)", "26": "Dadra and Nagar Haveli and Daman and Diu",
	"27": "Maharashtra", "28": "Andhra Pradesh (old code)", "29": "Karnataka", "30": "Goa",
	"31": "Lakshadweep", "32": "Kerala", "33": "Tamil Nadu", "34": "Puducherry",
	"35": "Andaman and Nicobar Islands", "36": "Telangana", "37": "Andhra Pradesh", "38": "Ladakh",
	"97": "Other Territory", "99": "Centre Jurisdiction",
}

// StateName returns the name for a two-digit state code, or "".
func StateName(code string) string { return states[code] }
