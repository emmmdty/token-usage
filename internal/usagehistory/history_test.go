package usagehistory

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func fptr(v float64) *float64 { return &v }

func TestRecordLoadAndEstimateRunway(t *testing.T) {
	dir := t.TempDir()
	origPath := pathOverride
	origNow := nowFunc
	pathOverride = filepath.Join(dir, "usage-history.json")
	base := time.Date(2026, 12, 26, 10, 0, 0, 0, time.UTC)
	nowFunc = func() time.Time { return base }
	t.Cleanup(func() {
		pathOverride = origPath
		nowFunc = origNow
	})

	// Read-only Load on absent file must not create anything.
	if s := Load(); len(s) != 0 {
		t.Fatalf("expected empty map, got %+v", s)
	}
	if _, err := os.Stat(pathOverride); !os.IsNotExist(err) {
		t.Fatalf("Load must not create history file, stat err=%v", err)
	}

	// Simulate 2 hours of burning 40% rolling quota (20%/hr): 80% -> 60% -> 40%.
	Record([]Sample{{Provider: "codex", Account: "work", Timestamp: base.Add(-2 * time.Hour), Rolling: fptr(80)}})
	Record([]Sample{{Provider: "codex", Account: "work", Timestamp: base.Add(-1 * time.Hour), Rolling: fptr(60)}})
	Record([]Sample{{Provider: "codex", Account: "work", Timestamp: base, Rolling: fptr(40)}})

	loaded := Load()
	key := AccountKey("codex", "work")
	pts := loaded[key]
	if len(pts) != 3 {
		t.Fatalf("expected 3 recorded points, got %d", len(pts))
	}

	// Reset in 3 hours, but at 20%/hr with 40% left it depletes in 2 hours -> will NOT survive reset.
	r := EstimateRunway(pts, "rolling", 40, base.Add(3*time.Hour), base)
	if r == nil {
		t.Fatal("expected non-nil runway")
	}
	if r.BurnRatePerHour != 20 {
		t.Errorf("BurnRatePerHour = %v, want 20", r.BurnRatePerHour)
	}
	if r.EstimatedDepleteSecs != 7200 {
		t.Errorf("EstimatedDepleteSecs = %d, want 7200", r.EstimatedDepleteSecs)
	}
	if r.WillSurviveReset == nil || *r.WillSurviveReset {
		t.Errorf("expected WillSurviveReset=false, got %v", r.WillSurviveReset)
	}
	if len(r.Sparkline) != 3 {
		t.Errorf("expected 3 sparkline points, got %d", len(r.Sparkline))
	}

	// Reset in 1 hour -> WILL survive reset.
	r2 := EstimateRunway(pts, "rolling", 40, base.Add(1*time.Hour), base)
	if r2.WillSurviveReset == nil || !*r2.WillSurviveReset {
		t.Errorf("expected WillSurviveReset=true, got %v", r2.WillSurviveReset)
	}
}

func TestEstimateRunwayIgnoresPreResetPoints(t *testing.T) {
	base := time.Date(2026, 12, 26, 12, 0, 0, 0, time.UTC)
	pts := []Point{
		{Timestamp: base.Add(-3 * time.Hour).Unix(), Rolling: fptr(20)},
		{Timestamp: base.Add(-2 * time.Hour).Unix(), Rolling: fptr(5)},
		// Reset happened! Remaining jumped back to 100%.
		{Timestamp: base.Add(-1 * time.Hour).Unix(), Rolling: fptr(100)},
		{Timestamp: base.Unix(), Rolling: fptr(90)},
	}
	r := EstimateRunway(pts, "rolling", 90, base.Add(4*time.Hour), base)
	if r == nil {
		t.Fatal("expected runway")
	}
	if r.BurnRatePerHour != 10 {
		t.Errorf("BurnRatePerHour = %v, want 10 (only post-reset cycle)", r.BurnRatePerHour)
	}
	if r.WillSurviveReset == nil || !*r.WillSurviveReset {
		t.Errorf("expected WillSurviveReset=true, got %v", r.WillSurviveReset)
	}
}
