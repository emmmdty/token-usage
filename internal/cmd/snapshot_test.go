package cmd

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/emmmdty/token-usage/internal/config"
	"github.com/emmmdty/token-usage/internal/models"
)

func TestOverviewSnapshotSaveLoadAndFilter(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	orig := overviewSnapshotPathOverride
	overviewSnapshotPathOverride = ""
	t.Cleanup(func() { overviewSnapshotPathOverride = orig })

	// Read-only load on empty home must not create any files.
	if snap, ok := loadOverviewSnapshot(); ok || snap != nil {
		t.Fatalf("expected no snapshot on fresh home, got %+v", snap)
	}
	if _, err := os.Stat(filepath.Join(home, ".config", "token-usage", "cache")); !os.IsNotExist(err) {
		t.Fatalf("loadOverviewSnapshot must not create cache dir, stat err=%v", err)
	}

	rem := 72.5
	initial := []accountResult{
		{
			Provider:        "codex",
			ProviderDisplay: "Codex",
			ProviderShort:   "Codex",
			Mode:            string(providerModeTokenPlan),
			Account:         "work",
			AccountDisplay:  "w***k",
			Name:            "Codex · w***k",
			Usage: &models.Usage{
				Rolling: models.QuotaWindow{Status: "ok", Percent: 27.5, Remaining: &rem},
			},
		},
		{
			Provider:        "claude",
			ProviderDisplay: "Claude",
			ProviderShort:   "Claude",
			Mode:            string(providerModeTokenPlan),
			Account:         "local",
			AccountDisplay:  "local",
			Name:            "Claude",
		},
	}
	saveOverviewSnapshot(initial, false)

	snap, ok := loadOverviewSnapshot()
	if !ok || snap == nil {
		t.Fatal("expected snapshot to load after save")
	}
	if len(snap.Accounts) != 2 {
		t.Fatalf("got %d cached accounts, want 2", len(snap.Accounts))
	}

	// Partial merge updates codex/work without dropping claude/local.
	remNew := 60.0
	saveOverviewSnapshot([]accountResult{
		{
			Provider:        "codex",
			ProviderDisplay: "Codex",
			ProviderShort:   "Codex",
			Mode:            string(providerModeTokenPlan),
			Account:         "work",
			AccountDisplay:  "w***k",
			Name:            "Codex · w***k",
			Usage: &models.Usage{
				Rolling: models.QuotaWindow{Status: "ok", Percent: 40, Remaining: &remNew},
			},
		},
	}, true)

	snap, ok = loadOverviewSnapshot()
	if !ok || len(snap.Accounts) != 2 {
		t.Fatalf("expected 2 merged accounts, got ok=%v len=%d", ok, len(snap.Accounts))
	}

	cfg := config.DefaultTestConfig()
	cl := cfg.Providers["claude"]
	cl.Enabled = false
	cfg.Providers["claude"] = cl

	filtered := filterSnapshotAccounts(cfg, snap, "", "")
	if len(filtered) != 1 || filtered[0].Provider != "codex" {
		t.Fatalf("expected disabled claude to be filtered out, got %+v", filtered)
	}
	if filtered[0].Usage == nil || filtered[0].Usage.Rolling.Percent != 40 {
		t.Fatalf("expected updated codex percent=40, got %+v", filtered[0].Usage)
	}

	// Verify file permissions on Unix.
	path, _ := overviewSnapshotPath()
	info, err := os.Stat(path)
	if err != nil {
		t.Fatalf("stat snapshot: %v", err)
	}
	if time.Since(snap.FetchedAt) > time.Minute {
		t.Errorf("unexpected fetched_at: %v", snap.FetchedAt)
	}
	if info.Size() == 0 {
		t.Error("snapshot file is empty")
	}
}
