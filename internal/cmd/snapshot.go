package cmd

import (
	"encoding/json"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/emmmdty/token-usage/internal/config"
	"github.com/emmmdty/token-usage/internal/fsutil"
)

const (
	overviewSnapshotVersion = "2"
	// overviewSnapshotMaxAge bounds how old a cached snapshot can be while
	// still being rendered immediately on interactive startup before a live
	// refresh replaces it.
	overviewSnapshotMaxAge = 24 * time.Hour
)

// overviewSnapshot persists the last sanitized quota overview under
// ~/.config/token-usage/cache/overview-snapshot.json so interactive CLI,
// `statusline`, and the GUI first paint can render immediately (<20ms) while
// fresh provider queries stream in. It stores only sanitized display fields
// and quota numbers — never API keys, OAuth tokens, or raw emails.
type overviewSnapshot struct {
	Version   string          `json:"version"`
	FetchedAt time.Time       `json:"fetched_at"`
	Accounts  []accountResult `json:"accounts"`
}

var overviewSnapshotPathOverride string

func overviewSnapshotPath() (string, bool) {
	if overviewSnapshotPathOverride != "" {
		return overviewSnapshotPathOverride, true
	}
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		return "", false
	}
	return filepath.Join(home, ".config", "token-usage", "cache", "overview-snapshot.json"), true
}

// loadOverviewSnapshot reads the cached snapshot strictly read-only. Missing,
// unreadable, or malformed files simply return (nil, false).
func loadOverviewSnapshot() (*overviewSnapshot, bool) {
	path, ok := overviewSnapshotPath()
	if !ok {
		return nil, false
	}
	const maxSnapshotBytes = 8 << 20
	data, err := fsutil.ReadRegularFile(path, maxSnapshotBytes)
	if err != nil {
		return nil, false
	}
	var snap overviewSnapshot
	if err := json.Unmarshal(data, &snap); err != nil {
		return nil, false
	}
	if snap.Version != overviewSnapshotVersion || snap.FetchedAt.IsZero() {
		return nil, false
	}
	if snap.Accounts == nil {
		snap.Accounts = []accountResult{}
	}
	return &snap, true
}

// saveOverviewSnapshot atomically writes sanitized quota results to the
// snapshot cache. When partial is true (filtered run), fresh rows are merged
// into any existing cached rows so unfiltered views stay complete.
func saveOverviewSnapshot(results []accountResult, partial bool) {
	path, ok := overviewSnapshotPath()
	if !ok {
		return
	}
	now := time.Now().UTC()
	fetchedAt := now
	merged := make([]accountResult, 0, len(results))
	if partial {
		if existing, hasExisting := loadOverviewSnapshot(); hasExisting {
			freshKeys := make(map[string]bool, len(results))
			for _, a := range results {
				freshKeys[snapshotAccountKey(a.Provider, a.Account)] = true
			}
			byKey := make(map[string]accountResult, len(existing.Accounts)+len(results))
			order := make([]string, 0, len(existing.Accounts)+len(results))
			hasRetainedOld := false
			for _, a := range existing.Accounts {
				k := snapshotAccountKey(a.Provider, a.Account)
				if !freshKeys[k] {
					hasRetainedOld = true
				}
				if _, seen := byKey[k]; !seen {
					order = append(order, k)
				}
				byKey[k] = sanitizeGUIQuotaResult(a)
			}
			for _, a := range results {
				k := snapshotAccountKey(a.Provider, a.Account)
				if _, seen := byKey[k]; !seen {
					order = append(order, k)
				}
				byKey[k] = sanitizeGUIQuotaResult(a)
			}
			for _, k := range order {
				merged = append(merged, byKey[k])
			}
			// Keep the older snapshot timestamp when untouched rows from other
			// providers are carried forward so staleness checks remain accurate.
			if hasRetainedOld && !existing.FetchedAt.IsZero() && existing.FetchedAt.Before(fetchedAt) {
				fetchedAt = existing.FetchedAt.UTC()
			}
		} else {
			for _, a := range results {
				merged = append(merged, sanitizeGUIQuotaResult(a))
			}
		}
	} else {
		for _, a := range results {
			merged = append(merged, sanitizeGUIQuotaResult(a))
		}
	}

	snap := overviewSnapshot{
		Version:   overviewSnapshotVersion,
		FetchedAt: fetchedAt,
		Accounts:  merged,
	}
	data, err := json.Marshal(snap)
	if err != nil {
		return
	}
	_ = fsutil.WriteFileAtomic(path, data, 0600)
}

func snapshotAccountKey(providerID, account string) string {
	return strings.ToLower(strings.TrimSpace(providerID)) + "\x00" + strings.ToLower(strings.TrimSpace(account))
}

// filterSnapshotAccounts filters cached overview rows against the current
// config (dropping providers that have since been disabled or removed) and
// any CLI provider/account filter, then sorts them in canonical overview order.
func filterSnapshotAccounts(cfg *config.Config, snap *overviewSnapshot, providerFilter, accountFilter string) []accountResult {
	if snap == nil || len(snap.Accounts) == 0 {
		return nil
	}
	out := make([]accountResult, 0, len(snap.Accounts))
	for _, a := range snap.Accounts {
		if providerFilter != "" && a.Provider != providerFilter {
			continue
		}
		if accountFilter != "" && !matchAccount(a.Account, accountFilter) {
			continue
		}
		if cfg != nil && !snapshotProviderEnabled(cfg, a.Provider) {
			continue
		}
		out = append(out, sanitizeGUIQuotaResult(a))
	}
	sortAccountResults(cfg, out)
	return out
}

func snapshotProviderEnabled(cfg *config.Config, providerID string) bool {
	if p, ok := cfg.Providers[providerID]; ok {
		return p.Enabled
	}
	if c, ok := cfg.Custom[providerID]; ok {
		return c.Enabled
	}
	return false
}

// sortAccountResults orders quota results by billing mode rank, provider sort
// key, provider ID, and account name — shared by live queries, snapshots, and
// streaming responses.
func sortAccountResults(cfg *config.Config, out []accountResult) {
	sort.Slice(out, func(i, j int) bool {
		mi, mj := providerMode(out[i].Mode), providerMode(out[j].Mode)
		if mi.rank() != mj.rank() {
			return mi.rank() < mj.rank()
		}
		if cfg != nil {
			an := strings.ToLower(providerSortKey(cfg, out[i].Provider))
			bn := strings.ToLower(providerSortKey(cfg, out[j].Provider))
			if an != bn {
				return an < bn
			}
		}
		if out[i].Provider != out[j].Provider {
			return out[i].Provider < out[j].Provider
		}
		return out[i].Account < out[j].Account
	})
}
