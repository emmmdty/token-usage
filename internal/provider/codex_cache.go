package provider

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/emmmdty/token-usage/internal/codex"
	"github.com/emmmdty/token-usage/internal/fsutil"
	"github.com/emmmdty/token-usage/internal/i18n"
	"github.com/emmmdty/token-usage/internal/lockfile"
)

var (
	codexCacheTTL             = 5 * time.Minute
	codexResetCacheTTL        = 10 * time.Minute
	codexCacheJitter          = 30 * time.Second
	codexMinRequestInterval   = 60 * time.Second
	codexRequestGap           = 1500 * time.Millisecond
	codexRetryAfterDefault    = 15 * time.Minute
	codexBlockedCooldown      = time.Hour
	codexUnauthorizedCooldown = 5 * time.Minute
	codexErrorCooldown        = 2 * time.Minute
	codexNetworkCooldown      = 2 * time.Minute
	codexMaxRetryAfter        = 24 * time.Hour

	codexNow   = time.Now
	codexSleep = time.Sleep

	// codexCacheRootOverride lets tests point cache/lock files at a temp dir.
	codexCacheRootOverride string

	codexRequestMu sync.Mutex
)

type codexCacheState struct {
	CachedAt           time.Time          `json:"cached_at"`
	LastAttempt        time.Time          `json:"last_attempt"`
	CooldownUntil      time.Time          `json:"cooldown_until,omitempty"`
	Usage              *Usage             `json:"usage,omitempty"`
	ResetCredits       *CodexResetCredits `json:"reset_credits,omitempty"`
	ResetCachedAt      time.Time          `json:"reset_cached_at,omitempty"`
	ResetLastAttempt   time.Time          `json:"reset_last_attempt,omitempty"`
	ResetCooldownUntil time.Time          `json:"reset_cooldown_until,omitempty"`
}

type codexPacerState struct {
	LastRequest time.Time `json:"last_request"`
}

func codexCacheDir() (string, bool) {
	if codexCacheRootOverride != "" {
		return codexCacheRootOverride, true
	}
	if dir := strings.TrimSpace(os.Getenv("TOKEN_USAGE_CODEX_CACHE_DIR")); dir != "" {
		return dir, true
	}
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		return "", false
	}
	return filepath.Join(home, ".config", "token-usage", "cache"), true
}

func codexCachePaths(key string) (statePath, lockPath, pacerPath, pacerLockPath string, ok bool) {
	dir, ok := codexCacheDir()
	if !ok {
		return "", "", "", "", false
	}
	sum := sha256.Sum256([]byte(key))
	base := hex.EncodeToString(sum[:12])
	statePath = filepath.Join(dir, "codex-"+base+".json")
	lockPath = filepath.Join(dir, "codex-"+base+".lock")
	pacerPath = filepath.Join(dir, "codex-request.json")
	pacerLockPath = filepath.Join(dir, "codex-request.lock")
	return statePath, lockPath, pacerPath, pacerLockPath, true
}

func loadCodexCache(path string) codexCacheState {
	if path == "" {
		return codexCacheState{}
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return codexCacheState{}
	}
	var state codexCacheState
	if json.Unmarshal(data, &state) != nil {
		return codexCacheState{}
	}
	return state
}

func saveCodexCache(path string, state codexCacheState) error {
	if path == "" {
		return errors.New(i18n.T("provider.codex.cache_unavailable"))
	}
	data, err := json.Marshal(state)
	if err != nil {
		return err
	}
	if err := fsutil.WriteFileAtomic(path, data, 0600); err != nil {
		return fmt.Errorf("%s", i18n.T("provider.codex.cache_write", err))
	}
	return nil
}

// acquireCodexPacer serializes all Codex quota HTTP requests across processes
// and enforces the minimum gap between account requests. The caller must hold
// the returned lock until the HTTP request completes.
func acquireCodexPacer(pacerPath, lockPath string) (*lockfile.Lock, error) {
	lock, err := lockfile.Acquire(lockPath, 30*time.Second)
	if err != nil {
		return nil, fmt.Errorf("%s", i18n.T("provider.codex.cache_lock", err))
	}
	if codexRequestGap > 0 {
		var pacer codexPacerState
		if data, err := os.ReadFile(pacerPath); err == nil {
			_ = json.Unmarshal(data, &pacer)
		}
		now := codexNow()
		if !pacer.LastRequest.IsZero() {
			if remaining := codexRequestGap - now.Sub(pacer.LastRequest); remaining > 0 {
				codexSleep(remaining)
				now = codexNow()
			}
		}
		pacer.LastRequest = now
		data, err := json.Marshal(pacer)
		if err != nil {
			_ = lock.Release()
			return nil, err
		}
		if err := fsutil.WriteFileAtomic(pacerPath, data, 0600); err != nil {
			_ = lock.Release()
			return nil, fmt.Errorf("%s", i18n.T("provider.codex.cache_write", err))
		}
	}
	return lock, nil
}

func stableCodexJitter(key string) time.Duration {
	if codexCacheJitter <= 0 {
		return 0
	}
	sum := sha256.Sum256([]byte(key))
	v := uint64(sum[0])<<56 | uint64(sum[1])<<48 | uint64(sum[2])<<40 | uint64(sum[3])<<32 |
		uint64(sum[4])<<24 | uint64(sum[5])<<16 | uint64(sum[6])<<8 | uint64(sum[7])
	frac := float64(v) / float64(^uint64(0))
	return time.Duration(frac * float64(codexCacheJitter))
}

func formatCooldown(d time.Duration) string {
	if d < 0 {
		d = 0
	}
	if d >= time.Minute {
		mins := int(d.Round(time.Minute) / time.Minute)
		if mins < 1 {
			mins = 1
		}
		return fmt.Sprintf("%dm", mins)
	}
	secs := int(d.Round(time.Second) / time.Second)
	if secs < 1 {
		secs = 1
	}
	return fmt.Sprintf("%ds", secs)
}

func parseRetryAfter(value string) time.Duration {
	value = strings.TrimSpace(value)
	if value == "" {
		return 0
	}
	maxSeconds := int64(codexMaxRetryAfter / time.Second)
	if secs, err := strconv.ParseInt(value, 10, 64); err == nil {
		if secs <= 0 {
			return 0
		}
		if secs > maxSeconds {
			secs = maxSeconds
		}
		return time.Duration(secs) * time.Second
	}
	if t, err := http.ParseTime(value); err == nil {
		d := t.Sub(codexNow())
		if d <= 0 {
			return 0
		}
		if d > codexMaxRetryAfter {
			d = codexMaxRetryAfter
		}
		return d
	}
	return 0
}

func maxDuration(a, b time.Duration) time.Duration {
	if a > b {
		return a
	}
	return b
}

// getResetCreditsCached fetches Codex reset-credit details under the same
// per-account lock, pacer and cooldown state as quota queries. Details are
// supplemental: a detail failure never prevents the usage summary from being
// displayed, while a shared 429 cooldown still protects both endpoints.
func (p *CodexProvider) getResetCreditsCached(doc *codex.AuthDoc) (*CodexResetCredits, error) {
	now := codexNow()
	if doc.ExpiredAt(now, 60*time.Second) {
		return nil, errors.New(i18n.T("provider.codex.token_expired_local"))
	}
	key := p.endpoint + "|" + doc.IdentityKey()
	statePath, lockPath, pacerPath, pacerLockPath, cacheable := codexCachePaths(key)
	if !cacheable {
		return nil, errors.New(i18n.T("provider.codex.cache_unavailable"))
	}

	codexRequestMu.Lock()
	defer codexRequestMu.Unlock()

	lock, err := lockfile.Acquire(lockPath, 30*time.Second)
	if err != nil {
		return nil, fmt.Errorf("%s", i18n.T("provider.codex.cache_lock", err))
	}
	defer func() { _ = lock.Release() }()

	state := loadCodexCache(statePath)
	cached := normalizeCodexResetCredits(state.ResetCredits, now)
	now = codexNow()
	cooldownUntil := state.CooldownUntil
	if state.ResetCooldownUntil.After(cooldownUntil) {
		cooldownUntil = state.ResetCooldownUntil
	}
	if !cooldownUntil.IsZero() && now.Before(cooldownUntil) {
		return nil, fmt.Errorf("%s", i18n.T("provider.codex.reset_cooldown", formatCooldown(cooldownUntil.Sub(now))))
	}
	if cached != nil && !IsForceRefresh() {
		ttl := codexResetCacheTTL + stableCodexJitter("reset|"+key)
		if now.Before(state.ResetCachedAt.Add(ttl)) {
			return cached, nil
		}
	}
	if cached != nil && IsForceRefresh() && !state.ResetLastAttempt.IsZero() && now.Sub(state.ResetLastAttempt) < codexMinRequestInterval {
		return cached, nil
	}

	pacerLock, err := acquireCodexPacer(pacerPath, pacerLockPath)
	if err != nil {
		return nil, err
	}
	now = codexNow()
	state.ResetLastAttempt = now
	if err := saveCodexCache(statePath, state); err != nil {
		_ = pacerLock.Release()
		return nil, err
	}

	details, status, retryAfter, html, reqErr := p.requestResetCredits(doc)
	_ = pacerLock.Release()
	now = codexNow()
	if reqErr != nil {
		switch {
		case html || status == http.StatusForbidden:
			state.ResetCooldownUntil = now.Add(maxDuration(codexBlockedCooldown, retryAfter))
		case status == http.StatusTooManyRequests:
			if retryAfter <= 0 {
				retryAfter = codexRetryAfterDefault
			}
			until := now.Add(retryAfter)
			state.ResetCooldownUntil = until
			if until.After(state.CooldownUntil) {
				state.CooldownUntil = until
			}
		case status == http.StatusUnauthorized:
			state.ResetCooldownUntil = now.Add(maxDuration(codexUnauthorizedCooldown, retryAfter))
		case status == 0:
			state.ResetCooldownUntil = now.Add(maxDuration(codexNetworkCooldown, retryAfter))
		default:
			state.ResetCooldownUntil = now.Add(maxDuration(codexErrorCooldown, retryAfter))
		}
		if saveErr := saveCodexCache(statePath, state); saveErr != nil {
			return nil, fmt.Errorf("%s (%v)", reqErr.Error(), saveErr)
		}
		return nil, reqErr
	}
	state.ResetCachedAt = now
	state.ResetCooldownUntil = time.Time{}
	state.ResetCredits = details
	if err := saveCodexCache(statePath, state); err != nil {
		return nil, err
	}
	return normalizeCodexResetCredits(details, now), nil
}

func (p *CodexProvider) getUsageCached(doc *codex.AuthDoc) (*Usage, error) {
	now := codexNow()
	if doc.ExpiredAt(now, 60*time.Second) {
		return nil, errors.New(i18n.T("provider.codex.token_expired_local"))
	}
	key := p.endpoint + "|" + doc.IdentityKey()
	statePath, lockPath, pacerPath, pacerLockPath, cacheable := codexCachePaths(key)
	if !cacheable {
		return nil, errors.New(i18n.T("provider.codex.cache_unavailable"))
	}

	codexRequestMu.Lock()
	defer codexRequestMu.Unlock()

	lock, err := lockfile.Acquire(lockPath, 30*time.Second)
	if err != nil {
		return nil, fmt.Errorf("%s", i18n.T("provider.codex.cache_lock", err))
	}
	defer func() { _ = lock.Release() }()

	state := loadCodexCache(statePath)
	// Older cache entries stored 100%-used windows as status "ok". Normalize
	// at read time so the exhausted section updates without waiting for TTL
	// expiry or another network request.
	normalizeCodexUsageExhaustion(state.Usage)
	now = codexNow()
	if !state.CooldownUntil.IsZero() && now.Before(state.CooldownUntil) {
		return nil, fmt.Errorf("%s", i18n.T("provider.codex.cooldown", formatCooldown(state.CooldownUntil.Sub(now))))
	}
	if state.Usage != nil && !IsForceRefresh() {
		ttl := codexCacheTTL + stableCodexJitter(key)
		if now.Before(state.CachedAt.Add(ttl)) {
			return state.Usage, nil
		}
	}
	if state.Usage != nil && IsForceRefresh() && !state.LastAttempt.IsZero() && now.Sub(state.LastAttempt) < codexMinRequestInterval {
		return state.Usage, nil
	}

	pacerLock, err := acquireCodexPacer(pacerPath, pacerLockPath)
	if err != nil {
		return nil, err
	}
	now = codexNow()
	state.LastAttempt = now
	if err := saveCodexCache(statePath, state); err != nil {
		_ = pacerLock.Release()
		return nil, err
	}

	usage, status, retryAfter, html, reqErr := p.requestUsage(doc)
	_ = pacerLock.Release()
	now = codexNow()
	if reqErr != nil {
		switch {
		case html || status == http.StatusForbidden:
			state.CooldownUntil = now.Add(maxDuration(codexBlockedCooldown, retryAfter))
		case status == http.StatusTooManyRequests:
			if retryAfter <= 0 {
				retryAfter = codexRetryAfterDefault
			}
			state.CooldownUntil = now.Add(retryAfter)
		case status == http.StatusUnauthorized:
			state.CooldownUntil = now.Add(maxDuration(codexUnauthorizedCooldown, retryAfter))
		case status == 0:
			state.CooldownUntil = now.Add(maxDuration(codexNetworkCooldown, retryAfter))
		default:
			state.CooldownUntil = now.Add(maxDuration(codexErrorCooldown, retryAfter))
		}
		if saveErr := saveCodexCache(statePath, state); saveErr != nil {
			return nil, fmt.Errorf("%s (%v)", reqErr.Error(), saveErr)
		}
		return nil, reqErr
	}
	state.CachedAt = now
	state.LastAttempt = now
	state.CooldownUntil = time.Time{}
	state.Usage = usage
	if err := saveCodexCache(statePath, state); err != nil {
		return nil, err
	}
	return usage, nil
}
