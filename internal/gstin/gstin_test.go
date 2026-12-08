package gstin

import (
	"reflect"
	"strings"
	"testing"
)

// 27AAPFU0939F1ZV is the sample GSTIN printed in many GST explainers; it is a
// known-answer check of the checksum, independent of this code. The other
// fixtures use the made-up PAN ABCDE1234F with the check character this
// package computes, and are pinned so a change to the algorithm shows up.
func TestCheckCharKnownAnswer(t *testing.T) {
	c, ok := CheckChar("27AAPFU0939F1Z")
	if !ok || c != 'V' {
		t.Fatalf("CheckChar(27AAPFU0939F1Z) = %q, %v; want V", c, ok)
	}
	pinned := map[string]byte{
		"29ABCDE1234F1Z": 'W',
		"27ABCDE1234F1Z": '0',
		"07ABCDE1234F2Z": '1',
	}
	for in, want := range pinned {
		if got, _ := CheckChar(in); got != want {
			t.Errorf("CheckChar(%s) = %q, want %q", in, got, want)
		}
	}
}

func TestCheckCharRejectsBadInput(t *testing.T) {
	for _, in := range []string{"", "27AAPFU0939F1", "27AAPFU0939F1ZV", "27aapfu0939f1z", "27AAPFU0939F1#"} {
		if _, ok := CheckChar(in); ok {
			t.Errorf("CheckChar(%q) accepted", in)
		}
	}
}

func TestCheckValidRegular(t *testing.T) {
	r := Check("  29abcde1234f1zw ")
	if !r.Valid || r.Kind != KindRegular {
		t.Fatalf("got %+v", r)
	}
	if r.GSTIN != "29ABCDE1234F1ZW" || r.StateCode != "29" || r.State != "Karnataka" {
		t.Errorf("normalised/state wrong: %+v", r)
	}
	// D is not a PAN holder-type letter this package knows, so no type is claimed.
	if r.PAN != "ABCDE1234F" || r.EntityType != "" {
		t.Errorf("PAN/entity wrong: %q %q", r.PAN, r.EntityType)
	}
	if e := Check("27AAPFU0939F1ZV").EntityType; e != "Firm / LLP" {
		t.Errorf("entity type for F = %q", e)
	}
	if len(r.Problems) != 0 {
		t.Errorf("problems on a valid GSTIN: %v", r.Problems)
	}
}

func TestCheckGroupedAndHyphenated(t *testing.T) {
	for _, in := range []string{"27 AAPFU 0939 F1ZV", "27-AAPFU-0939-F1ZV", "27AAPFU0939F1ZV "} {
		if r := Check(in); !r.Valid {
			t.Errorf("Check(%q) = %+v", in, r)
		}
	}
}

func TestCheckWrongCheckCharSuggestsTheRightOne(t *testing.T) {
	r := Check("27AAPFU0939F1ZX")
	if r.Valid {
		t.Fatal("a wrong check character was accepted")
	}
	if r.Expected != "V" {
		t.Errorf("expected check = %q, want V", r.Expected)
	}
	if !strings.Contains(strings.Join(r.Problems, " "), "typo") {
		t.Errorf("problems = %v", r.Problems)
	}
}

func TestCheckSingleTransposition(t *testing.T) {
	// Swapping two adjacent digits of the PAN is the commonest typing slip.
	if Check("27AAPFU9039F1ZV").Valid {
		t.Error("a transposed GSTIN passed the checksum")
	}
}

func TestCheckShapeProblems(t *testing.T) {
	cases := map[string]string{
		"":                 "empty",
		"27AAPFU0939F1Z":   "too short",
		"27AAPFU0939F1ZVV": "too long",
		"27AAPFU0939F1Z@":  "characters other than",
		"40ABCDE1234F1ZW":  "state code 40",
		"00AAPFU0939F1ZV":  "state code 00",
	}
	for in, want := range cases {
		r := Check(in)
		if r.Valid {
			t.Errorf("Check(%q) valid", in)
			continue
		}
		if !strings.Contains(strings.Join(r.Problems, " | "), want) {
			t.Errorf("Check(%q) problems %v, want mention of %q", in, r.Problems, want)
		}
	}
}

func TestCheckNonRegularLayoutNamesPosition(t *testing.T) {
	// Letter O typed for zero in the PAN digits — fails layout and checksum.
	r := Check("27AAPFUO939F1ZV")
	if r.Valid {
		t.Fatal("accepted")
	}
	if !strings.Contains(strings.Join(r.Problems, " "), "characters 8–11") {
		t.Errorf("problems = %v", r.Problems)
	}
}

func TestCheckOtherLayoutWithGoodChecksum(t *testing.T) {
	// A 15-character code whose check character is right but which does not
	// follow the PAN layout is reported as valid of kind other.
	c, _ := CheckChar("07ABCD12345E1D")
	r := Check("07ABCD12345E1D" + string(c))
	if !r.Valid || r.Kind != KindOther || r.PAN != "" {
		t.Fatalf("got %+v", r)
	}
}

func TestEveryStateCodeIsTwoDigits(t *testing.T) {
	for code, name := range states {
		if len(code) != 2 || name == "" {
			t.Errorf("bad state entry %q=%q", code, name)
		}
	}
	if StateName("36") != "Telangana" || StateName("37") != "Andhra Pradesh" || StateName("38") != "Ladakh" {
		t.Error("post-2014 codes missing")
	}
}

func TestParseList(t *testing.T) {
	text := "27AAPFU0939F1ZV\n29abcde1234f1zw, 27 AAPFU 0939 F1ZV\r\n\n" +
		"GSTIN\tName\n\"07ABCDE1234F2Z1\"\tAcme\n29ABCDE1234F1ZW Acme Traders Pvt Ltd; x |27AAPFU0939F1ZV\n" +
		"Vendor 2, 29ABCDE1234F1Z\nJust a name\n"
	got := ParseList(text)
	wantG := []string{"27AAPFU0939F1ZV", "29ABCDE1234F1ZW", "07ABCDE1234F2Z1", "29ABCDE1234F1Z"}
	if !reflect.DeepEqual(got.GSTINs, wantG) {
		t.Errorf("GSTINs = %v, want %v", got.GSTINs, wantG)
	}
	wantD := []string{"27AAPFU0939F1ZV", "29ABCDE1234F1ZW"}
	if !reflect.DeepEqual(got.Duplicates, wantD) {
		t.Errorf("Duplicates = %v, want %v", got.Duplicates, wantD)
	}
}

func TestParseListEmpty(t *testing.T) {
	got := ParseList(" \n\n ,, ")
	if len(got.GSTINs) != 0 || got.GSTINs == nil || got.Duplicates == nil {
		t.Errorf("got %#v", got)
	}
}
