// Package usagehistory stores lightweight, secret-free quota snapshots over
// time so the GUI and CLI can render usage sparklines and estimate burn-rate
// runway against upcoming reset windows.
package usagehistory

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"math"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/emmmdty/token-usage/internal/fsutil"
	"github.com/emmmdty/token-usage/internal/lockfile"
)

const (
	currentVersion  = "1"
	maxPointsPerKey = 72
	maxRetention    = 7 * 24 * time.Hour
	minSampleGap    = 2 * time.Minute
	minDeltaBypass  = 0.5
	maxSparkline    = 16
)

// Point records remaining percentages (0..100) at a single Unix timestamp.
// No account names, emails, or credentials are stored in the point itself.
type Point struct {
	Timestamp int64    `json:"t"`
	Rolling   *float64 `json:"r,omitempty"`
	Weekly    *float64 `json:"w,omitempty"`
	Monthly   *float64 `json:"m,omitempty"`
}

// Sample is the caller-facing input for recording one account's latest quotas.
type Sample struct {
	Provider  string
	Account   string
	Timestamp time.Time
	Rolling   *float64
	Weekly    *float64
	Monthly   *float64
}

// Runway summarizes recent consumption speed and whether remaining quota is
// likely to last until the next window reset.
type Runway struct {
	Window               string    `json:"window"`
	BurnRatePerHour      float64   `json:"burn_rate_per_hour"`
	EstimatedDepleteSecs int64     `json:"estimated_deplete_secs,omitempty"`
	WillSurviveReset     *bool     `json:"will_survive_reset,omitempty"`
	Sparkline            []float64 `json:"sparkline,omitempty"`
	SampleCount          int       `json:"sample_count"`
}

type storeData struct {
	Version string             `json:"version"`
	Series  map[string][]Point `json:"series"`
}

var (
	storeMu          sync.Mutex
	pathOverride     string
	nowFunc          = time.Now
	maxStoreAccounts = 200
)

// AccountKey returns a stable opaque hash for (provider, account) so the
// history file never leaks raw account labels or emails.
func AccountKey(providerID, account string) string {
	norm := strings.ToLower(strings.TrimSpace(providerID)) + "\x00" + strings.ToLower(strings.TrimSpace(account))
	sum := sha256.Sum256([]byte(norm))
	return hex.EncodeToString(sum[:12])
}

func historyPath() (string, bool) {
	if pathOverride != "" {
		return pathOverride, true
	}
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		return "", false
	}
	return filepath.Join(home, ".config", "token-usage", "cache", "usage-history.json"), true
}

// Load reads the persisted history strictly read-only. Missing or corrupt
// files return an empty map without touching disk.
func Load() map[string][]Point {
	storeMu.Lock()
	defer storeMu.Unlock()
	return loadLocked()
}

func loadLocked() map[string][]Point {
	path, ok := historyPath()
	if !ok {
		return map[string][]Point{}
	}
	const maxHistoryBytes = 8 << 20
	data, err := fsutil.ReadRegularFile(path, maxHistoryBytes)
	if err != nil {
		return map[string][]Point{}
	}
	var s storeData
	if err := json.Unmarshal(data, &s); err != nil || s.Version != currentVersion || s.Series == nil {
		return map[string][]Point{}
	}
	return s.Series
}

// Record appends samples into the local ring buffer and persists atomically.
// It is best-effort and never returns an error that would fail a quota fetch.
func Record(samples []Sample) {
	if len(samples) == 0 {
		return
	}
	storeMu.Lock()
	defer storeMu.Unlock()

	path, ok := historyPath()
	if !ok {
		return
	}
	lock, err := lockfile.Acquire(path+".lock", 2*time.Second)
	if err != nil {
		return
	}
	defer func() { _ = lock.Release() }()

	series := loadLocked()
	now := nowFunc().UTC()
	cutoff := now.Add(-maxRetention).Unix()
	changed := false

	for _, sm := range samples {
		r := cloneFloatPtr(sm.Rolling)
		w := cloneFloatPtr(sm.Weekly)
		m := cloneFloatPtr(sm.Monthly)
		if r == nil && w == nil && m == nil {
			continue
		}
		ts := sm.Timestamp.UTC()
		if ts.IsZero() {
			ts = now
		}
		key := AccountKey(sm.Provider, sm.Account)
		pts := prunePoints(series[key], cutoff)
		pt := Point{
			Timestamp: ts.Unix(),
			Rolling:   r,
			Weekly:    w,
			Monthly:   m,
		}
		if len(pts) > 0 {
			last := pts[len(pts)-1]
			if pt.Timestamp <= last.Timestamp {
				continue
			}
			gap := time.Duration(pt.Timestamp-last.Timestamp) * time.Second
			if gap < minSampleGap && !meaningfulDelta(last, pt) {
				continue
			}
		}
		pts = append(pts, pt)
		if len(pts) > maxPointsPerKey {
			pts = pts[len(pts)-maxPointsPerKey:]
		}
		series[key] = pts
		changed = true
	}

	if !changed {
		return
	}
	// Prune stale empty keys and enforce bounded total accounts.
	for k, pts := range series {
		pruned := prunePoints(pts, cutoff)
		if len(pruned) == 0 {
			delete(series, k)
		} else {
			series[k] = pruned
		}
	}
	if len(series) > maxStoreAccounts {
		trimOldestSeries(series, maxStoreAccounts)
	}

	raw, err := json.Marshal(storeData{
		Version: currentVersion,
		Series:  series,
	})
	if err != nil {
		return
	}
	_ = fsutil.WriteFileAtomic(path, raw, 0600)
}

func prunePoints(pts []Point, cutoffUnix int64) []Point {
	if len(pts) == 0 {
		return nil
	}
	out := pts[:0:0]
	for _, p := range pts {
		if p.Timestamp >= cutoffUnix {
			out = append(out, p)
		}
	}
	if len(out) > maxPointsPerKey {
		out = out[len(out)-maxPointsPerKey:]
	}
	return out
}

func trimOldestSeries(series map[string][]Point, limit int) {
	for len(series) > limit {
		var oldestKey string
		var oldestTS int64 = math.MaxInt64
		for k, pts := range series {
			var ts int64
			if len(pts) > 0 {
				ts = pts[len(pts)-1].Timestamp
			}
			if ts < oldestTS {
				oldestTS = ts
				oldestKey = k
			}
		}
		if oldestKey == "" {
			return
		}
		delete(series, oldestKey)
	}
}

func cloneFloatPtr(v *float64) *float64 {
	if v == nil || math.IsNaN(*v) || math.IsInf(*v, 0) {
		return nil
	}
	c := math.Round(*v*100) / 100
	if c < 0 {
		c = 0
	}
	if c > 100 {
		c = 100
	}
	return &c
}

func meaningfulDelta(a, b Point) bool {
	return floatDelta(a.Rolling, b.Rolling) >= minDeltaBypass ||
		floatDelta(a.Weekly, b.Weekly) >= minDeltaBypass ||
		floatDelta(a.Monthly, b.Monthly) >= minDeltaBypass
}

func floatDelta(a, b *float64) float64 {
	if a == nil || b == nil {
		if a == nil && b == nil {
			return 0
		}
		return 100
	}
	return math.Abs(*a - *b)
}

func pointValue(p Point, window string) (float64, bool) {
	switch window {
	case "rolling":
		if p.Rolling != nil {
			return *p.Rolling, true
		}
	case "weekly":
		if p.Weekly != nil {
			return *p.Weekly, true
		}
	case "monthly":
		if p.Monthly != nil {
			return *p.Monthly, true
		}
	}
	return 0, false
}

// EstimateRunway analyzes the recent series for a single quota window
// ("rolling", "weekly", or "monthly") and returns sparkline points plus
// burn-rate / depletion estimates. Points before a detected reset jump
// (remaining rising by >10%) are ignored for burn-rate calculation.
func EstimateRunway(points []Point, window string, currentRem float64, resetAt time.Time, now time.Time) *Runway {
	if now.IsZero() {
		now = nowFunc().UTC()
	}
	type wp struct {
		t int64
		v float64
	}
	vals := make([]wp, 0, len(points))
	for _, p := range points {
		if v, ok := pointValue(p, window); ok {
			vals = append(vals, wp{t: p.Timestamp, v: v})
		}
	}
	if len(vals) == 0 {
		return nil
	}

	// Build compact sparkline from the most recent points (max 16).
	sparkStart := 0
	if len(vals) > maxSparkline {
		sparkStart = len(vals) - maxSparkline
	}
	spark := make([]float64, 0, len(vals)-sparkStart)
	for _, item := range vals[sparkStart:] {
		spark = append(spark, item.v)
	}

	out := &Runway{
		Window:      window,
		Sparkline:   spark,
		SampleCount: len(vals),
	}

	// Find the start of the current quota cycle (after the latest reset jump).
	cycleStart := 0
	for i := len(vals) - 1; i > 0; i-- {
		if vals[i].v-vals[i-1].v > 10.0 {
			cycleStart = i
			break
		}
	}
	cycle := vals[cycleStart:]
	if len(cycle) < 2 {
		return out
	}

	if math.IsNaN(currentRem) || math.IsInf(currentRem, 0) {
		return out
	}

	// Bound the lookback window by quota type so old idle time does not
	// distort active burn rate.
	lookback := 6 * time.Hour
	switch window {
	case "weekly":
		lookback = 48 * time.Hour
	case "monthly":
		lookback = 7 * 24 * time.Hour
	}
	minTS := now.Add(-lookback).Unix()
	latest := cycle[len(cycle)-1]
	if latest.t < minTS {
		return out
	}
	anchor := cycle[0]
	for _, item := range cycle {
		if item.t >= minTS {
			anchor = item
			break
		}
	}
	dtHours := float64(latest.t-anchor.t) / 3600.0
	if dtHours < 1.0/60.0 { // need at least 1 minute span
		return out
	}
	hasFutureReset := !resetAt.IsZero() && resetAt.Year() > 2000 && resetAt.After(now)
	if currentRem <= 0 {
		out.EstimatedDepleteSecs = 0
		if consumed := anchor.v - latest.v; consumed > 0.05 {
			out.BurnRatePerHour = math.Round((consumed/dtHours)*100) / 100
		}
		if hasFutureReset {
			no := false
			out.WillSurviveReset = &no
		}
		return out
	}

	consumed := anchor.v - latest.v
	if consumed <= 0.05 {
		// Stable / not actively burning with positive remaining quota.
		if hasFutureReset {
			ok := true
			out.WillSurviveReset = &ok
		}
		return out
	}

	rate := consumed / dtHours
	out.BurnRatePerHour = math.Round(rate*100) / 100

	depleteHours := currentRem / rate
	depleteSecsFloat := depleteHours * 3600.0
	if hasFutureReset {
		survives := depleteSecsFloat >= resetAt.Sub(now).Seconds()
		out.WillSurviveReset = &survives
	}

	// Cap display duration at 30 days to avoid absurd numbers for ultra-low burn.
	const maxDepleteSecs = 30 * 24 * 3600
	var depleteSecs int64
	switch {
	case math.IsNaN(depleteSecsFloat) || depleteSecsFloat <= 0:
		depleteSecs = 0
	case math.IsInf(depleteSecsFloat, 1) || depleteSecsFloat >= float64(maxDepleteSecs):
		depleteSecs = maxDepleteSecs
	default:
		depleteSecs = int64(math.Round(depleteSecsFloat))
	}
	out.EstimatedDepleteSecs = depleteSecs
	return out
}
