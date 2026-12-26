package provider

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sync/atomic"
	"time"

	"github.com/emmmdty/token-usage/internal/fsutil"
)

type cachedUsage struct {
	CachedAt time.Time `json:"cached_at"`
	Usage    *Usage    `json:"usage"`
}

var forceRefresh atomic.Bool

// SetForceRefresh bypasses short-lived CLI caches for one process.
func SetForceRefresh(v bool) { forceRefresh.Store(v) }

// IsForceRefresh reports whether --refresh or TOKEN_USAGE_REFRESH was set.
func IsForceRefresh() bool { return forceRefresh.Load() || os.Getenv("TOKEN_USAGE_REFRESH") != "" }

// cachedQuery keeps slow official-CLI calls (agy, arkcli, bl) from running
// on every refresh. Credential pointers are still re-read by the calling
// provider before this cache is consulted; local HTTP providers are not
// cached so key rotation stays visible.
func cachedQuery(key string, ttl time.Duration, fetch func() (*Usage, error)) (*Usage, error) {
	if IsForceRefresh() {
		return fetch()
	}
	const maxCacheBytes = 4 << 20
	path, cacheable := usageCachePath(key)
	if cacheable {
		if data, err := fsutil.ReadRegularNoFollow(path, maxCacheBytes); err == nil {
			var cached cachedUsage
			if json.Unmarshal(data, &cached) == nil && cached.Usage != nil && time.Since(cached.CachedAt) < ttl {
				return cached.Usage, nil
			}
		}
	}
	usage, err := fetch()
	if err != nil {
		return nil, err
	}
	if cacheable {
		if data, err := json.Marshal(cachedUsage{CachedAt: time.Now(), Usage: usage}); err == nil {
			_ = fsutil.WriteFileAtomic(path, data, 0o600)
		}
	}
	return usage, nil
}

// usageCachePath returns the cache file and whether caching is possible. A
// missing home directory must never fall back to a relative path (which
// would write into the current working directory).
func usageCachePath(key string) (string, bool) {
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		return "", false
	}
	sum := sha256.Sum256([]byte(key))
	return filepath.Join(home, ".config", "token-usage", "cache", fmt.Sprintf("%x.json", sum[:12])), true
}
