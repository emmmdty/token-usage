package display

import "testing"

func TestMaskAccount(t *testing.T) {
	cases := map[string]string{
		"":              "",
		"main":          "main",
		"local":         "local",
		"coding-plan":   "coding-plan",
		"emmmtjk":       "em***jk",
		"emmmdty":       "em***ty",
		"2318097078":    "231***7078",
		"2318097078-2":  "231***7078-2",
		"138-6818-2487": "1*8-6**8-2**7",
		"13868182487":   "138****2487",
		"ab":            "ab",
		"abc":           "a*c",
		"abcd":          "a**d",
		"alice@x.com":   "al***ce",
		"a@x.com":       "a***",
		"abc@x.com":     "a***c",
		"abcd@x.com":    "a***d",
		"team-alpha":    "team-alpha",
	}
	for input, want := range cases {
		if got := MaskAccount(input); got != want {
			t.Errorf("MaskAccount(%q) = %q, want %q", input, got, want)
		}
	}
}

func TestSanitizeControl(t *testing.T) {
	if got := SanitizeControl("ok\x1b[31mred\x1b[0m\x7f\t"); got != "ok[31mred[0m" {
		t.Fatalf("SanitizeControl = %q", got)
	}
	// C1 controls (0x9b starts a CSI sequence) and bidi overrides must also
	// be removed, not just C0/DEL.
	if got := SanitizeControl("a\u009b31mb\u202ec\u2066d"); got != "a31mbcd" {
		t.Fatalf("SanitizeControl C1/bidi = %q", got)
	}
}
