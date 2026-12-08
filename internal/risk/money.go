package risk

import (
	"fmt"
	"strconv"
	"strings"
)

// Paise is an amount of Indian money in paise. Every amount in this tool is an
// integer number of paise; there is no floating point anywhere near a rupee.
type Paise int64

// maxPaise keeps every product in this package well inside int64: a thousand
// crore rupees is more ITC than any one vendor carries.
const maxPaise = Paise(1000_00_00_000 * 100) // ₹1,000 crore

// ParseRupees reads an amount as typed: "1,23,456.78", "₹ 5000", "5000.5". It
// rejects negatives, more than two decimal places and anything over ₹1,000
// crore. A blank cell is zero.
func ParseRupees(raw string) (Paise, error) {
	s := strings.TrimSpace(raw)
	s = strings.TrimPrefix(s, "₹")
	s = strings.TrimPrefix(strings.TrimPrefix(s, "Rs."), "Rs")
	s = strings.ReplaceAll(strings.ReplaceAll(strings.TrimSpace(s), ",", ""), " ", "")
	if s == "" {
		return 0, nil
	}
	whole, frac, hasFrac := strings.Cut(s, ".")
	if whole == "" {
		whole = "0"
	}
	if hasFrac && (len(frac) == 0 || len(frac) > 2) {
		return 0, fmt.Errorf("%q: give rupees with at most two decimal places", raw)
	}
	for len(frac) < 2 {
		frac += "0"
	}
	if !digits(whole) || !digits(frac) || len(whole) > 12 {
		return 0, fmt.Errorf("%q is not an amount in rupees", strings.TrimSpace(raw))
	}
	w, _ := strconv.ParseInt(whole, 10, 64)
	f, _ := strconv.ParseInt(frac, 10, 64)
	p := Paise(w*100 + f)
	if p > maxPaise {
		return 0, fmt.Errorf("%q is more than ₹1,000 crore", strings.TrimSpace(raw))
	}
	return p, nil
}

func digits(s string) bool {
	if s == "" {
		return false
	}
	for i := 0; i < len(s); i++ {
		if s[i] < '0' || s[i] > '9' {
			return false
		}
	}
	return true
}

// String renders ₹ with Indian digit grouping: ₹12,34,567.80.
func (p Paise) String() string {
	neg := p < 0
	if neg {
		p = -p
	}
	whole := strconv.FormatInt(int64(p/100), 10)
	frac := int64(p % 100)
	var grouped string
	if len(whole) <= 3 {
		grouped = whole
	} else {
		head, tail := whole[:len(whole)-3], whole[len(whole)-3:]
		var parts []string
		for len(head) > 2 {
			parts = append([]string{head[len(head)-2:]}, parts...)
			head = head[:len(head)-2]
		}
		if head != "" {
			parts = append([]string{head}, parts...)
		}
		grouped = strings.Join(parts, ",") + "," + tail
	}
	sign := ""
	if neg {
		sign = "-"
	}
	return fmt.Sprintf("%s₹%s.%02d", sign, grouped, frac)
}

// Plain renders rupees with no symbol or grouping, for CSV: 1234567.80.
func (p Paise) Plain() string { return fmt.Sprintf("%d.%02d", p/100, p%100) }

// MonthlyInterest is the interest one month adds to an amount at an annual
// rate given in basis points (1800 = 18 per cent a year), simple interest,
// rounded half up to the paisa: amount × rate ÷ 10000 ÷ 12.
func MonthlyInterest(amount Paise, annualBps int) Paise {
	if amount <= 0 || annualBps <= 0 {
		return 0
	}
	return Paise((int64(amount)*int64(annualBps) + 60_000) / 120_000)
}
