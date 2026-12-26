package cmd

import (
	"strings"
	"testing"
	"time"

	"github.com/emmmdty/token-usage/internal/config"
	"github.com/emmmdty/token-usage/internal/models"
)

func TestTrayCommandRegisteredAndBuildState(t *testing.T) {
	c, _, err := rootCmd.Find([]string{"tray"})
	if err != nil || c.Name() != "tray" {
		t.Fatalf("tray command not registered: cmd=%v err=%v", c, err)
	}
	c2, _, err := rootCmd.Find([]string{"daemon"})
	if err != nil || c2.Name() != "tray" {
		t.Fatalf("daemon alias not registered: cmd=%v err=%v", c2, err)
	}
	if f := guiCmd.Flags().Lookup("app"); f == nil {
		t.Error("gui --app flag missing")
	}

	cfg := config.DefaultTestConfig()
	now := time.Now().UTC()
	results := []accountResult{
		{
			Provider:        "codex",
			ProviderDisplay: "Codex",
			ProviderShort:   "Codex",
			Mode:            string(providerModeTokenPlan),
			Account:         "work",
			AccountDisplay:  "w***k",
			Usage: &models.Usage{
				Rolling: makeQuotaWindow("ok", 88, now.Add(2*time.Hour)),
			},
		},
	}
	st, snaps := buildTrayState(cfg, results)
	if !strings.Contains(st.Tooltip, "CDX 12%") {
		t.Errorf("unexpected tray tooltip: %q", st.Tooltip)
	}
	if len(snaps) != 1 || snaps[0].Remaining != 12 {
		t.Errorf("unexpected alert snaps: %+v", snaps)
	}
	if normalizeTrayTooltip("  Token\x1b[31m Usage  ") == "" {
		t.Error("expected non-empty normalized tooltip")
	}
}
