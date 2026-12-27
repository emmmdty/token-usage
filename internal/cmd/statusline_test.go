package cmd

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/emmmdty/token-usage/internal/config"
	"github.com/emmmdty/token-usage/internal/models"
)

func TestStatuslineReadOnlyWhenNoCache(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)

	cfgPath := filepath.Join(home, ".config", "token-usage", "config.yaml")
	origGetCfg := getConfigPath
	getConfigPath = func() (string, error) { return cfgPath, nil }
	t.Cleanup(func() { getConfigPath = origGetCfg })

	outFile := filepath.Join(t.TempDir(), "out.txt")
	origOut := outputFile
	origJSON := jsonOutput
	origFmt := statuslineFormat
	origBG := statuslineRefreshBG
	outputFile = outFile
	jsonOutput = false
	statuslineFormat = "compact"
	statuslineRefreshBG = false
	t.Cleanup(func() {
		outputFile = origOut
		jsonOutput = origJSON
		statuslineFormat = origFmt
		statuslineRefreshBG = origBG
	})

	if err := runStatusline(); err != nil {
		t.Fatalf("runStatusline failed: %v", err)
	}
	data, err := os.ReadFile(outFile)
	if err != nil {
		t.Fatalf("read output: %v", err)
	}
	if strings.TrimSpace(string(data)) != "TU --" {
		t.Errorf("got %q, want %q", strings.TrimSpace(string(data)), "TU --")
	}
	// Must remain strictly read-only: neither config nor cache dir created.
	if _, err := os.Stat(cfgPath); !os.IsNotExist(err) {
		t.Errorf("statusline must not create config.yaml")
	}
	if _, err := os.Stat(filepath.Join(home, ".config", "token-usage", "cache")); !os.IsNotExist(err) {
		t.Errorf("statusline must not create cache dir")
	}
}

func TestStatuslineFormatsAndPriority(t *testing.T) {
	// This test asserts tmux color tags explicitly. Keep it independent of a
	// developer or CI shell that exports NO_COLOR globally.
	oldNoColor, hadNoColor := os.LookupEnv("NO_COLOR")
	_ = os.Unsetenv("NO_COLOR")
	oldColorFlag := noColor
	noColor = false
	t.Cleanup(func() {
		noColor = oldColorFlag
		if hadNoColor {
			_ = os.Setenv("NO_COLOR", oldNoColor)
		} else {
			_ = os.Unsetenv("NO_COLOR")
		}
	})

	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)

	cfgPath := filepath.Join(home, ".config", "token-usage", "config.yaml")
	cfg := config.DefaultTestConfig()
	cfg.PinnedAccounts = []string{"antigravity/local"}
	if err := config.SaveConfig(cfg, cfgPath); err != nil {
		t.Fatal(err)
	}
	origGetCfg := getConfigPath
	getConfigPath = func() (string, error) { return cfgPath, nil }
	t.Cleanup(func() { getConfigPath = origGetCfg })

	now := time.Now().UTC()
	remCdx := 18.0
	remAgy := 85.0
	remCld := 64.0
	saveOverviewSnapshot([]accountResult{
		{
			Provider:        "codex",
			ProviderDisplay: "Codex",
			ProviderShort:   "Codex",
			Mode:            string(providerModeTokenPlan),
			Account:         "local",
			AccountDisplay:  "local",
			Usage: &models.Usage{
				Rolling: models.QuotaWindow{Status: "ok", Percent: 82, Remaining: &remCdx, ResetsAt: now.Add(2 * time.Hour)},
			},
		},
		{
			Provider:        "antigravity",
			ProviderDisplay: "Gemini",
			ProviderShort:   "Gemini",
			Mode:            string(providerModeTokenPlan),
			Account:         "local",
			AccountDisplay:  "local",
			Usage: &models.Usage{
				Rolling: models.QuotaWindow{Status: "ok", Percent: 15, Remaining: &remAgy, ResetsAt: now.Add(4 * time.Hour)},
			},
		},
		{
			Provider:        "claude",
			ProviderDisplay: "Claude",
			ProviderShort:   "Claude",
			Mode:            string(providerModeTokenPlan),
			Account:         "local",
			AccountDisplay:  "local",
			Usage: &models.Usage{
				Rolling: models.QuotaWindow{Status: "ok", Percent: 36, Remaining: &remCld},
			},
		},
	}, false)

	// 1. Compact format: pinned AGY first, then tightest CDX (18%), then CLD (64%).
	outFile := filepath.Join(t.TempDir(), "compact.txt")
	origOut := outputFile
	origFmt := statuslineFormat
	origMax := statuslineMax
	origProv := statuslineProviders
	origJSON := jsonOutput
	outputFile = outFile
	statuslineFormat = "compact"
	statuslineMax = 2
	statuslineProviders = ""
	jsonOutput = false
	t.Cleanup(func() {
		outputFile = origOut
		statuslineFormat = origFmt
		statuslineMax = origMax
		statuslineProviders = origProv
		jsonOutput = origJSON
	})

	if err := runStatusline(); err != nil {
		t.Fatalf("compact statusline failed: %v", err)
	}
	gotCompact, _ := os.ReadFile(outFile)
	line := strings.TrimSpace(string(gotCompact))
	if !strings.HasPrefix(line, "AGY 85%") || !strings.Contains(line, "| CDX 18%") {
		t.Errorf("unexpected compact output: %q", line)
	}
	if strings.Contains(line, "CLD") {
		t.Errorf("expected --max=2 to cap at 2 items, got %q", line)
	}

	// 2. Tmux format includes color tags.
	tmuxFile := filepath.Join(t.TempDir(), "tmux.txt")
	outputFile = tmuxFile
	statuslineFormat = "tmux"
	if err := runStatusline(); err != nil {
		t.Fatalf("tmux statusline failed: %v", err)
	}
	gotTmux, _ := os.ReadFile(tmuxFile)
	if !strings.Contains(string(gotTmux), "#[fg=green]AGY") || !strings.Contains(string(gotTmux), "#[fg=red]CDX") {
		t.Errorf("unexpected tmux output: %q", string(gotTmux))
	}

	// 3. JSON format returns structured items.
	jsonFile := filepath.Join(t.TempDir(), "sl.json")
	outputFile = jsonFile
	statuslineFormat = "json"
	if err := runStatusline(); err != nil {
		t.Fatalf("json statusline failed: %v", err)
	}
	rawJSON, _ := os.ReadFile(jsonFile)
	var parsed statuslineJSON
	if err := json.Unmarshal(rawJSON, &parsed); err != nil {
		t.Fatalf("unmarshal statusline json: %v\n%s", err, rawJSON)
	}
	if !parsed.Cached || len(parsed.Items) != 2 || parsed.Items[0].Provider != "antigravity" || !parsed.Items[0].Pinned {
		t.Errorf("unexpected statusline json: %+v", parsed)
	}
}

func TestStatuslineTmuxEscapesHashAndEmptyPayGBalance(t *testing.T) {
	items := buildStatuslineItems(config.DefaultTestConfig(), []accountResult{
		{
			Provider:        "deepseek",
			ProviderCode:    "DS",
			ProviderDisplay: "DeepSeek",
			Mode:            string(providerModePayG),
			Account:         "main",
			AccountDisplay:  "main",
			Usage:           &models.Usage{Note: ""},
		},
		{
			Provider:        "custom-evil",
			ProviderCode:    "EVIL",
			ProviderDisplay: "Evil",
			Mode:            string(providerModePayG),
			Account:         "a",
			AccountDisplay:  "a",
			Usage:           &models.Usage{Note: "balance: #(id) #[fg=red]"},
		},
	}, "", 0, time.Now().UTC())

	if len(items) != 2 {
		t.Fatalf("expected 2 items, got %d", len(items))
	}
	compact := renderStatuslineText(items, "compact", false, true)
	if strings.Contains(compact, "100%") || !strings.Contains(compact, "DS n/a") {
		t.Fatalf("empty PayG balance rendered wrongly: %q", compact)
	}
	tmuxOut := renderStatuslineText(items, "tmux", false, false)
	if !strings.Contains(tmuxOut, "##(id)") || !strings.Contains(tmuxOut, "##[fg=red]") {
		t.Fatalf("expected escaped '#' sequences in tmux output: %q", tmuxOut)
	}
	if strings.Contains(strings.ReplaceAll(tmuxOut, "##", ""), "#(id)") {
		t.Fatalf("tmux output left unescaped #(cmd): %q", tmuxOut)
	}
}
