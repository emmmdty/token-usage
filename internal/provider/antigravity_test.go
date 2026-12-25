package provider

import (
	"encoding/json"
	"math"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/emmmdty/token-usage/internal/agy"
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
	if usage.Rolling.Status != "ok" || !almostPercent(usage.Rolling.Percent, 13.10232281684875) {
		t.Errorf("rolling = %+v, want ok/13.1023...", usage.Rolling)
	}
	if usage.Weekly.Status != "ok" || !almostPercent(usage.Weekly.Percent, 4.0570080280304) {
		t.Errorf("weekly = %+v, want ok/4.0570...", usage.Weekly)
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
		t.Errorf("percent = %v, want 50", w.Percent)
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
	if !almostPercent(usage.Rolling.Percent, 13.10232281684875) || !almostPercent(usage.Weekly.Percent, 4.0570080280304) {
		t.Errorf("windows = 5h %v%% / weekly %v%%, want 13.1023.../4.0570...", usage.Rolling.Percent, usage.Weekly.Percent)
	}
}

func TestAntigravityProviderProfileIsolatesHome(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("managed agy profiles use file isolation on WSL/Linux")
	}
	origGap := antigravityRequestGap
	antigravityRequestGap = 0
	t.Cleanup(func() { antigravityRequestGap = origGap })

	base := t.TempDir()
	t.Setenv("HOME", base)
	t.Setenv("USERPROFILE", base)
	store := agy.NewStore(filepath.Join(base, "store"))
	raw, err := json.Marshal(map[string]any{
		"auth_method":    "consumer",
		"unified":        true,
		"id_token_email": "bob@example.com",
		"token": map[string]any{
			"access_token":  "access-bob",
			"refresh_token": "refresh-bob",
			"token_type":    "Bearer",
			"expiry":        time.Now().Add(time.Hour).Format(time.RFC3339Nano),
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	acct, err := store.SaveAccount(raw, "bob")
	if err != nil {
		t.Fatal(err)
	}
	prof := &agy.Profile{
		Home:      store.ProfileHome(acct.ID),
		Store:     store,
		AccountID: acct.ID,
		Email:     acct.Doc.Email,
	}
	bin := filepath.Join(t.TempDir(), "agy")
	script := "#!/bin/sh\n" +
		"grep -q 'bob@example.com' \"$HOME/.gemini/antigravity-cli/antigravity-oauth-token-unified\" || exit 3\n" +
		"test -f \"$HOME/.gemini/antigravity-cli/antigravity-oauth-token-unified-session\" || exit 4\n" +
		"cat <<'EOF'\n" + agyUsageFixture + "\nEOF\n"
	if err := os.WriteFile(bin, []byte(script), 0755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("TOKEN_USAGE_AGY_BIN", bin)

	usage, err := NewAntigravityProviderWithProfile(prof).GetUsage()
	if err != nil {
		t.Fatalf("GetUsage failed: %v", err)
	}
	if usage.Provider != "antigravity" || usage.Account != "bob@example.com" {
		t.Fatalf("usage = %+v", usage)
	}
	if !almostPercent(usage.Rolling.Percent, 13.10232281684875) || !almostPercent(usage.Weekly.Percent, 4.0570080280304) {
		t.Fatalf("unexpected windows: %+v %+v", usage.Rolling, usage.Weekly)
	}
	// The snapshot must still be readable after query sync-back.
	if _, err := store.LoadAccountByID(acct.ID); err != nil {
		t.Fatalf("snapshot missing after query: %v", err)
	}
}

func TestAntigravityProfileEnvOverrides(t *testing.T) {
	home := t.TempDir()
	env := antigravityProfileEnv(&agy.Profile{Home: home})
	for key, want := range map[string]string{
		"HOME":            home,
		"USERPROFILE":     home,
		"XDG_CONFIG_HOME": filepath.Join(home, ".config"),
		"XDG_CACHE_HOME":  filepath.Join(home, ".cache"),
		"XDG_DATA_HOME":   filepath.Join(home, ".local", "share"),
	} {
		if env[key] != want {
			t.Errorf("env[%s] = %q, want %q", key, env[key], want)
		}
	}
	if runtime.GOOS == "windows" {
		for _, key := range []string{"SSH_CONNECTION", "SSH_CLIENT", "SSH_TTY", "APPDATA", "LOCALAPPDATA"} {
			if strings.TrimSpace(env[key]) == "" {
				t.Errorf("windows profile env missing %s", key)
			}
		}
		if !strings.HasPrefix(env["APPDATA"], home) || !strings.HasPrefix(env["LOCALAPPDATA"], home) {
			t.Errorf("windows profile AppData not isolated: %+v", env)
		}
	} else {
		for _, key := range []string{"SSH_CONNECTION", "SSH_CLIENT", "SSH_TTY"} {
			if _, ok := env[key]; ok {
				t.Errorf("unix profile env should not override %s", key)
			}
		}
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

func almostPercent(got, want float64) bool {
	return math.Abs(got-want) < 1e-9
}
