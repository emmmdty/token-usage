package display

import "testing"

func TestMaskAccount(t *testing.T) {
	cases := map[string]string{
		"":            "",
		"main":        "main",
		"local":       "local",
		"coding-plan": "coding-plan",
		"emmmtjk":     "em***jk",
		"emmmdty":     "em***ty",
		"2318097078":  "231***7078",
		"13868182487": "138****2487",
		"ab":          "ab",
		"abc":         "a*c",
		"abcd":        "a**d",
		"alice@x.com": "al***ce@x.com",
		"a@x.com":     "a***@x.com",
		"team-alpha":  "team-alpha",
	}
	for input, want := range cases {
		if got := MaskAccount(input); got != want {
			t.Errorf("MaskAccount(%q) = %q, want %q", input, got, want)
		}
	}
}
