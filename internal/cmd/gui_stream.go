package cmd

import (
	"encoding/json"
	"net/http"
	"strings"
	"time"

	"github.com/emmmdty/token-usage/internal/config"
	"github.com/emmmdty/token-usage/internal/desktop"
	"github.com/emmmdty/token-usage/internal/display"
	"github.com/emmmdty/token-usage/internal/i18n"
	"github.com/emmmdty/token-usage/internal/models"
	"github.com/emmmdty/token-usage/internal/provider"
	"github.com/emmmdty/token-usage/internal/usagehistory"
)

type guiStreamEvent struct {
	Type           string                          `json:"type"`
	FetchedAt      string                          `json:"fetched_at,omitempty"`
	Done           int                             `json:"done,omitempty"`
	Total          int                             `json:"total,omitempty"`
	Account        *accountResult                  `json:"account,omitempty"`
	Runway         *usagehistory.Runway            `json:"runway,omitempty"`
	Accounts       []accountResult                 `json:"accounts,omitempty"`
	Runways        map[string]*usagehistory.Runway `json:"runways,omitempty"`
	PinnedAccounts *[]string                       `json:"pinned_accounts,omitempty"`
	HiddenAccounts *[]string                       `json:"hidden_accounts,omitempty"`
	Error          string                          `json:"error,omitempty"`
}

func computeRunwaysForAccounts(accounts []accountResult, now time.Time) map[string]*usagehistory.Runway {
	series := usagehistory.Load()
	if len(series) == 0 || len(accounts) == 0 {
		return nil
	}
	out := make(map[string]*usagehistory.Runway)
	for _, acc := range accounts {
		if r := computeRunwayFromSeries(series, acc, now); r != nil {
			out[canonicalPrefKey(acc.Provider, acc.Account)] = r
		}
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

func computeRunwayFromSeries(series map[string][]usagehistory.Point, acc accountResult, now time.Time) *usagehistory.Runway {
	if acc.Error != "" || acc.Usage == nil || acc.Mode == string(providerModePayG) {
		return nil
	}
	pts := series[usagehistory.AccountKey(acc.Provider, acc.Account)]
	if len(pts) == 0 {
		return nil
	}
	winName, win := pickTightestWindow(acc.Usage)
	if win == nil {
		return nil
	}
	rem := remainingValue(*win)
	return usagehistory.EstimateRunway(pts, winName, rem, win.ResetsAt, now)
}

func cloneStringSliceNonNil(in []string) []string {
	if len(in) == 0 {
		return []string{}
	}
	out := make([]string, len(in))
	copy(out, in)
	return out
}

// handleQuotaCached returns the last sanitized overview snapshot strictly
// read-only (never triggers network calls or writes files).
func (b *guiBackend) handleQuotaCached(w http.ResponseWriter, r *http.Request, cfg *config.Config, cfgPath string) {
	snap, ok := loadOverviewSnapshot()
	if !ok {
		writeJSON(w, http.StatusOK, guiQuotaResponse{
			Version:        "2",
			Cached:         false,
			Accounts:       []accountResult{},
			PinnedAccounts: cloneStringSliceNonNil(cfg.PinnedAccounts),
			HiddenAccounts: cloneStringSliceNonNil(cfg.HiddenAccounts),
		})
		return
	}
	accounts := filterSnapshotAccounts(cfg, snap, "", "")
	if accounts == nil {
		accounts = []accountResult{}
	}
	writeJSON(w, http.StatusOK, guiQuotaResponse{
		Version:        "2",
		Cached:         true,
		FetchedAt:      snap.FetchedAt.UTC().Format(time.RFC3339),
		Accounts:       accounts,
		Runways:        computeRunwaysForAccounts(accounts, time.Now().UTC()),
		PinnedAccounts: cloneStringSliceNonNil(cfg.PinnedAccounts),
		HiddenAccounts: cloneStringSliceNonNil(cfg.HiddenAccounts),
	})
}

// handleQuotaStream streams NDJSON quota frames over an authenticated fetch
// response: an instant cached snapshot first (when available and not
// force-refreshing), followed by each provider result as it completes, and a
// final sorted done frame.
func (b *guiBackend) handleQuotaStream(w http.ResponseWriter, r *http.Request, cfg *config.Config, cfgPath string) {
	refresh := r.URL.Query().Get("refresh") == "1"

	w.Header().Set("Content-Type", "application/x-ndjson; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Accel-Buffering", "no")
	w.WriteHeader(http.StatusOK)

	flusher, _ := w.(http.Flusher)
	enc := json.NewEncoder(w)
	writeEvent := func(ev guiStreamEvent) bool {
		if r.Context().Err() != nil {
			return false
		}
		if err := enc.Encode(ev); err != nil {
			return false
		}
		if flusher != nil {
			flusher.Flush()
		}
		return true
	}

	pinned := cloneStringSliceNonNil(cfg.PinnedAccounts)
	hidden := cloneStringSliceNonNil(cfg.HiddenAccounts)
	now := time.Now().UTC()

	// Frame 1: instant cached snapshot for zero-latency first paint.
	if !refresh {
		if snap, ok := loadOverviewSnapshot(); ok && time.Since(snap.FetchedAt) <= overviewSnapshotMaxAge {
			cached := filterSnapshotAccounts(cfg, snap, "", "")
			if len(cached) > 0 {
				if !writeEvent(guiStreamEvent{
					Type:           "snapshot",
					FetchedAt:      snap.FetchedAt.UTC().Format(time.RFC3339),
					Accounts:       cached,
					Runways:        computeRunwaysForAccounts(cached, now),
					PinnedAccounts: &pinned,
					HiddenAccounts: &hidden,
				}) {
					return
				}
			}
		}
	}

	b.quotaMu.Lock()
	defer b.quotaMu.Unlock()
	provider.SetForceRefresh(refresh)
	defer provider.SetForceRefresh(false)

	targets, _, err := buildTargets(cfg, "", "")
	if err != nil {
		msg := display.SanitizeControl(err.Error())
		if msg == "" {
			msg = i18n.T("gui.api.bad_request")
		}
		_ = writeEvent(guiStreamEvent{Type: "error", Error: msg})
		return
	}

	if len(targets) == 0 {
		_ = writeEvent(guiStreamEvent{
			Type:           "done",
			FetchedAt:      time.Now().UTC().Format(time.RFC3339),
			Accounts:       []accountResult{},
			PinnedAccounts: &pinned,
			HiddenAccounts: &hidden,
		})
		return
	}

	historySeries := usagehistory.Load()
	results := runQueryTargetsStream(cfg, targets, func(_ int, res queryResult, done, total int) {
		ar := sanitizeGUIQuotaResult(accountResultFromQuery(res))
		rw := computeRunwayFromSeries(historySeries, ar, time.Now().UTC())
		_ = writeEvent(guiStreamEvent{
			Type:    "item",
			Done:    done,
			Total:   total,
			Account: &ar,
			Runway:  rw,
		})
	})

	final := make([]accountResult, 0, len(results))
	for _, res := range results {
		final = append(final, sanitizeGUIQuotaResult(accountResultFromQuery(res)))
	}
	sortAccountResults(cfg, final)
	recordQuotaTelemetry(final, false)

	_ = writeEvent(guiStreamEvent{
		Type:           "done",
		FetchedAt:      time.Now().UTC().Format(time.RFC3339),
		Accounts:       final,
		Runways:        computeRunwaysForAccounts(final, time.Now().UTC()),
		PinnedAccounts: &pinned,
		HiddenAccounts: &hidden,
	})
}

type guiAccountPrefRequest struct {
	Provider string `json:"provider"`
	Account  string `json:"account"`
	Pinned   *bool  `json:"pinned,omitempty"`
	Hidden   *bool  `json:"hidden,omitempty"`
}

func (b *guiBackend) handleAccountPreferences(w http.ResponseWriter, r *http.Request, cfg *config.Config, cfgPath string) {
	var req guiAccountPrefRequest
	if !decodeJSONBody(w, r, &req) {
		return
	}
	prov := strings.TrimSpace(req.Provider)
	acct := strings.TrimSpace(req.Account)
	if prov == "" || acct == "" || (req.Pinned == nil && req.Hidden == nil) {
		writeAPIError(w, http.StatusBadRequest, i18n.T("gui.api.bad_request"), "bad_request")
		return
	}
	key := canonicalPrefKey(prov, acct)
	if req.Pinned != nil {
		cfg.PinnedAccounts = setPrefMembership(cfg.PinnedAccounts, key, *req.Pinned)
		if *req.Pinned {
			cfg.HiddenAccounts = setPrefMembership(cfg.HiddenAccounts, key, false)
		}
	}
	if req.Hidden != nil {
		cfg.HiddenAccounts = setPrefMembership(cfg.HiddenAccounts, key, *req.Hidden)
		if *req.Hidden {
			cfg.PinnedAccounts = setPrefMembership(cfg.PinnedAccounts, key, false)
		}
	}
	if err := config.SaveConfig(cfg, cfgPath); err != nil {
		writeAPIError(w, http.StatusInternalServerError, display.SanitizeControl(err.Error()), "config_save_failed")
		return
	}
	writeJSON(w, http.StatusOK, struct {
		OK             bool     `json:"ok"`
		PinnedAccounts []string `json:"pinned_accounts"`
		HiddenAccounts []string `json:"hidden_accounts"`
	}{
		OK:             true,
		PinnedAccounts: cloneStringSliceNonNil(cfg.PinnedAccounts),
		HiddenAccounts: cloneStringSliceNonNil(cfg.HiddenAccounts),
	})
}

func setPrefMembership(list []string, key string, present bool) []string {
	out := make([]string, 0, len(list)+1)
	found := false
	for _, item := range list {
		norm := strings.ToLower(strings.TrimSpace(item))
		if norm == "" {
			continue
		}
		if norm == key {
			if present && !found {
				out = append(out, key)
				found = true
			}
			continue
		}
		out = append(out, norm)
	}
	if present && !found {
		out = append(out, key)
	}
	return out
}

// Helper for tests to build a synthetic Usage window cleanly.
func makeQuotaWindow(status string, percent float64, resetsAt time.Time) models.QuotaWindow {
	rem := 100 - percent
	if rem < 0 {
		rem = 0
	}
	return models.QuotaWindow{
		Status:    status,
		Percent:   percent,
		Remaining: &rem,
		ResetsAt:  resetsAt,
	}
}

func (b *guiBackend) handleAutostartStatus(w http.ResponseWriter, r *http.Request, cfg *config.Config, cfgPath string) {
	st := desktop.GetAutostartStatus()
	st.Path = display.SanitizeControl(st.Path)
	writeJSON(w, http.StatusOK, st)
}

func (b *guiBackend) handleAutostartSet(w http.ResponseWriter, r *http.Request, cfg *config.Config, cfgPath string) {
	var req struct {
		Enabled bool `json:"enabled"`
	}
	if !decodeJSONBody(w, r, &req) {
		return
	}
	var args []string
	if b.desktopApp {
		// Only pass --minimized when the platform has a native tray icon so
		// headless-tray Linux users are never stranded with a hidden window.
		if desktop.TraySupported() {
			args = []string{"--minimized"}
		}
	} else {
		// CLI binary does not have --minimized; launch the resident tray daemon.
		args = []string{"tray"}
	}
	st, err := desktop.SetAutostart(req.Enabled, args...)
	if err != nil {
		writeAPIError(w, http.StatusBadRequest, display.SanitizeControl(err.Error()), "autostart_failed")
		return
	}
	st.Path = display.SanitizeControl(st.Path)
	writeJSON(w, http.StatusOK, st)
}
