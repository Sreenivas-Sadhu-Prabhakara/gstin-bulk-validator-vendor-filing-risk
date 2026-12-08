package gstin

import "strings"

// List is a pasted block of GSTINs, split, normalised and de-duplicated.
type List struct {
	GSTINs     []string `json:"gstins"`     // normalised, in the order first seen
	Duplicates []string `json:"duplicates"` // normalised GSTINs that appeared more than once
}

// ParseList reads whatever was pasted: one GSTIN a line, several on a line
// separated by commas, semicolons, tabs or pipes, or rows copied out of a
// spreadsheet with a name beside the GSTIN. In each piece a 15-character word
// is taken as the GSTIN ("27AAPFU0939F1ZV Acme Traders"), or the whole piece
// with its spaces removed if that makes 15 characters ("27 AAPFU 0939 F1ZV").
// A line with no such candidate is kept as its piece with the most digits,
// so a mistyped GSTIN is reported rather than silently dropped; a line with no
// digit at all — a header, a name — is skipped.
func ParseList(text string) List {
	out := List{GSTINs: []string{}, Duplicates: []string{}}
	seen := map[string]bool{}
	dup := map[string]bool{}
	add := func(g string) {
		if seen[g] {
			if !dup[g] {
				dup[g] = true
				out.Duplicates = append(out.Duplicates, g)
			}
			return
		}
		seen[g] = true
		out.GSTINs = append(out.GSTINs, g)
	}
	for _, line := range strings.FieldsFunc(text, func(r rune) bool { return r == '\n' || r == '\r' }) {
		pieces := strings.FieldsFunc(line, func(r rune) bool {
			return r == ',' || r == ';' || r == '\t' || r == '|'
		})
		found := false
		for _, piece := range pieces {
			if g := candidate(piece); g != "" {
				add(g)
				found = true
			}
		}
		if found {
			continue
		}
		best, most := "", 0
		for _, piece := range pieces {
			if n := countDigits(piece); n > most {
				best, most = piece, n
			}
		}
		if most > 0 {
			add(Normalise(strings.Trim(strings.TrimSpace(best), quotes)))
		}
	}
	return out
}

const quotes = `"'()[]`

func candidate(piece string) string {
	for _, word := range strings.Fields(piece) {
		if w := Normalise(strings.Trim(word, quotes)); len(w) == Length && isAlnum(w) {
			return w
		}
	}
	if w := Normalise(strings.Trim(strings.TrimSpace(piece), quotes)); len(w) == Length && isAlnum(w) {
		return w
	}
	return ""
}

func isAlnum(s string) bool {
	for i := 0; i < len(s); i++ {
		if strings.IndexByte(alphabet, s[i]) < 0 {
			return false
		}
	}
	return true
}

func countDigits(s string) int {
	n := 0
	for i := 0; i < len(s); i++ {
		if s[i] >= '0' && s[i] <= '9' {
			n++
		}
	}
	return n
}
