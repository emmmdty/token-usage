package usagehistory

import (
	"math"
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

func TestEstimateRunwayEdgeCases(t *testing.T) {
	base := time.Date(2026, 12, 26, 12, 0, 0, 0, time.UTC)

	// 1. Exhausted (0% across multiple samples) must NOT report WillSurviveReset=true.
	exhaustedPts := []Point{
		{Timestamp: base.Add(-2 * time.Hour).Unix(), Rolling: fptr(0)},
		{Timestamp: base.Unix(), Rolling: fptr(0)},
	}
	r := EstimateRunway(exhaustedPts, "rolling", 0, base.Add(3*time.Hour), base)
	if r == nil || r.WillSurviveReset == nil || *r.WillSurviveReset {
		t.Fatalf("exhausted 0%% account should report WillSurviveReset=false, got %+v", r)
	}

	// 2. Slow monthly burn (80 days runway) against 31-day reset must survive despite 30-day display cap.
	monthlyPts := []Point{
		{Timestamp: base.Add(-24 * time.Hour).Unix(), Monthly: fptr(100)},
		{Timestamp: base.Unix(), Monthly: fptr(99)}, // 1%/day -> 99 days left
	}
	rm := EstimateRunway(monthlyPts, "monthly", 99, base.Add(31*24*time.Hour), base)
	if rm == nil || rm.WillSurviveReset == nil || !*rm.WillSurviveReset {
		t.Fatalf("31-day monthly reset with 99-day runway should survive, got %+v", rm)
	}

	// 3. NaN/Inf currentRem must not overflow or claim false depletion.
	rn := EstimateRunway(monthlyPts, "monthly", math.NaN(), base.Add(3*time.Hour), base)
	if rn == nil || rn.WillSurviveReset != nil || rn.BurnRatePerHour != 0 {
		t.Fatalf("NaN currentRem should skip burn estimate, got %+v", rn)
	}

	// 4. Stale points outside lookback must not produce a burn rate.
	stalePts := []Point{
		{Timestamp: base.Add(-20 * time.Hour).Unix(), Rolling: fptr(90)},
		{Timestamp: base.Add(-18 * time.Hour).Unix(), Rolling: fptr(50)},
	}
	rs := EstimateRunway(stalePts, "rolling", 50, base.Add(2*time.Hour), base)
	if rs == nil || rs.BurnRatePerHour != 0 || rs.WillSurviveReset != nil {
		t.Fatalf("stale points outside rolling lookback should skip burn estimate, got %+v", rs)
	}
}
