package provider

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

const agyUsageFixture = `{
  "conversation_id": "",
  "status": "SUCCESS",
  "command": {
    "name": "usage",
    "data": {
      "groups": [
        {
          "name": "Gemini Models",
          "buckets": [
            {
              "id": "gemini-weekly",
              "window": "weekly",
              "remaining_fraction": 0.959429919719696,
              "reset_time": "2026-12-14T08:17:58Z"
            },
            {
              "id": "gemini-5h",
              "window": "5h",
              "remaining_fraction": 0.8689767718315125,
              "reset_time": "2026-12-07T13:17:58Z"
            }
          ]
        },
        {
          "name": "Claude and GPT models",
          "buckets": [
            {
              "id": "3p-weekly",
              "window": "weekly",
              "remaining_fraction": 1,
              "reset_time": "1970-01-01T00:00:00Z"
            },
            {
              "id": "3p-5h",
              "window": "5h",
              "remaining_fraction": 1,
              "reset_time": "1970-01-01T00:00:00Z"
            }
          ]
        }
      ]
    }
  }
}`

func TestParseAgyUsage(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	tokenDir := filepath.Join(home, ".gemini", "antigravity-cli")
	if err := os.MkdirAll(tokenDir, 0700); err != nil {
		t.Fatal(err)
	}
	token := `{"id_token_email":"user@example.com","token":{"access_token":"secret"}}`
	if err := os.WriteFile(filepath.Join(tokenDir, "antigravity-oauth-token"), []byte(token), 0600); err != nil {
		t.Fatal(err)
	}

	usage, err := parseAgyUsage([]byte(agyUsageFixture))
	if err != nil {
		t.Fatalf("parseAgyUsage failed: %v", err)
	}
	if usage.Provider != "antigravity" {
		t.Errorf("provider = %q, want antigravity", usage.Provider)
	}
	if usage.Rolling.Status != "ok" || usage.Rolling.Percent != 13 {
		t.Errorf("rolling = %+v, want ok/13", usage.Rolling)
	}
	if usage.Weekly.Status != "ok" || usage.Weekly.Percent != 4 {
		t.Errorf("weekly = %+v, want ok/4", usage.Weekly)
	}
	if usage.Monthly.Status != StatusNone {
		t.Errorf("monthly = %+v, want none", usage.Monthly)
	}
	if usage.Account != "user@example.com" {
		t.Errorf("account = %q, want user@example.com", usage.Account)
	}
	if usage.Rolling.ResetAt.IsZero() || usage.Weekly.ResetAt.IsZero() {
		t.Error("expectedGemini reset times to be parsed")
	}
	if !strings.Contains(usage.Note, "Claude and GPT models") {
		t.Errorf("note should mention the shared group, got %q", usage.Note)
	}
}

func TestAntigravityWindowEpochReset(t *testing.T) {
	fraction := 0.5
	w := antigravityWindow(agyBucket{
		Window:            "5h",
		RemainingFraction: &fraction,
		ResetTime:         "1970-01-01T00:00:00Z",
	})
	if w.Percent != 50 {
		t.Errorf("percent = %d, want 50", w.Percent)
	}
	if !w.ResetAt.IsZero() {
		t.Errorf("epoch reset must render as no reset time, got %v", w.ResetAt)
	}
}

func TestParseAgyUsageExhausted(t *testing.T) {
	usage, err := parseAgyUsage([]byte(`{"status":"SUCCESS","command":{"data":{"groups":[{"name":"Gemini Models","buckets":[{"window":"5h","remaining_fraction":0}]}]}}}`))
	if err != nil {
		t.Fatalf("parseAgyUsage failed: %v", err)
	}
	if usage.Rolling.Status != StatusExhausted || usage.Rolling.Percent != 100 {
		t.Errorf("rolling = %+v, want exhausted/100", usage.Rolling)
	}
}

func TestParseAgyUsageErrors(t *testing.T) {
	cases := []struct {
		name string
		data string
		want string
	}{
		{"malformed", `{`, "unexpected agy output"},
		{"not success", `{"status":"ERROR"}`, "returned status"},
		{"no groups", `{"status":"SUCCESS"}`, "no quota groups"},
		{"no windows", `{"status":"SUCCESS","command":{"data":{"groups":[{"name":"Gemini Models"}]}}}`, "no 5-hour or weekly"},
	}
	for _, tt := range cases {
		t.Run(tt.name, func(t *testing.T) {
			_, err := parseAgyUsage([]byte(tt.data))
			if err == nil {
				t.Fatal("expected an error")
			}
			if !strings.Contains(err.Error(), tt.want) {
				t.Errorf("error = %q, want substring %q", err.Error(), tt.want)
			}
		})
	}
}

func TestAntigravityProviderAvailability(t *testing.T) {
	if (&AntigravityProvider{}).IsAvailable() {
		t.Error("provider without a binary must not be available")
	}
	if !NewAntigravityProviderWithBinary("/fake/agy").IsAvailable() {
		t.Error("provider with a binary should be available")
	}
}

func TestAntigravityProviderRunsCLI(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("shell-script fixture is Unix-only")
	}
	bin := filepath.Join(t.TempDir(), "agy")
	script := "#!/bin/sh\ncat <<'EOF'\n" + agyUsageFixture + "\nEOF\n"
	if err := os.WriteFile(bin, []byte(script), 0755); err != nil {
		t.Fatal(err)
	}

	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)

	usage, err := NewAntigravityProviderWithBinary(bin).GetUsage()
	if err != nil {
		t.Fatalf("GetUsage failed: %v", err)
	}
	if usage.Rolling.Percent != 13 || usage.Weekly.Percent != 4 {
		t.Errorf("windows = 5h %d%% / weekly %d%%, want 13/4", usage.Rolling.Percent, usage.Weekly.Percent)
	}
}

func TestAntigravityProviderCLIError(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("shell-script fixture is Unix-only")
	}
	bin := filepath.Join(t.TempDir(), "agy")
	script := "#!/bin/sh\necho 'Please sign in' >&2\nexit 1\n"
	if err := os.WriteFile(bin, []byte(script), 0755); err != nil {
		t.Fatal(err)
	}

	_, err := NewAntigravityProviderWithBinary(bin).GetUsage()
	if err == nil {
		t.Fatal("expected an error")
	}
	if !strings.Contains(err.Error(), "Please sign in") {
		t.Errorf("error should carry the CLI message, got %q", err.Error())
	}
}
