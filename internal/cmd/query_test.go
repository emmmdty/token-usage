package cmd

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/emmmdty/token-usage/internal/config"
	"github.com/emmmdty/token-usage/internal/provider"
)

// One wedged target must not hold the whole report hostage: after the
// overall deadline the run completes, with the unfinished target reported
// as a timeout error.
func TestRunQueryTargetsOverallTimeout(t *testing.T) {
	origTimeout := queryOverallTimeout
	queryOverallTimeout = 100 * time.Millisecond
	t.Cleanup(func() { queryOverallTimeout = origTimeout })

	slow := queryTarget{
		ProviderID: "slow",
		Account:    "a",
		Name:       "slow",
		query: func() (*provider.Usage, error) {
			time.Sleep(2 * time.Second)
			return &provider.Usage{Provider: "slow"}, nil
		},
	}
	fast := queryTarget{
		ProviderID: "fast",
		Account:    "a",
		Name:       "fast",
		query: func() (*provider.Usage, error) {
			return &provider.Usage{Provider: "fast"}, nil
		},
	}

	start := time.Now()
	results := runQueryTargets(config.DefaultTestConfig(), []queryTarget{slow, fast})
	elapsed := time.Since(start)

	if elapsed >= time.Second {
		t.Fatalf("run took %v; the overall timeout should have cut it off at ~100ms", elapsed)
	}

	if len(results) != 2 {
		t.Fatalf("expected 2 results, got %d", len(results))
	}

	// Results must stay in the stable target order regardless of timeouts.
	if results[0].Target.ProviderID != "slow" || results[1].Target.ProviderID != "fast" {
		t.Fatalf("results out of order: %s, %s", results[0].Target.ProviderID, results[1].Target.ProviderID)
	}

	if results[0].Err == nil || !strings.Contains(results[0].Err.Error(), "timed out") {
		t.Errorf("slow target: expected a timeout error, got %+v", results[0].Err)
	}
	if results[1].Err != nil || results[1].Usage == nil {
		t.Errorf("fast target: expected a successful result, got err=%v usage=%v", results[1].Err, results[1].Usage)
	}
}

// A normal (non-wedged) run must be unaffected by the deadline machinery.
func TestRunQueryTargetsNoTimeoutOnHealthyRun(t *testing.T) {
	targets := make([]queryTarget, 10)
	for i := range targets {
		targets[i] = queryTarget{
			ProviderID: "p",
			Account:    string(rune('a' + i)),
			Name:       "p",
			query: func() (*provider.Usage, error) {
				return &provider.Usage{Provider: "p"}, nil
			},
		}
	}
	results := runQueryTargets(config.DefaultTestConfig(), targets)
	if len(results) != len(targets) {
		t.Fatalf("expected %d results, got %d", len(targets), len(results))
	}
	for _, r := range results {
		if r.Err != nil {
			t.Errorf("unexpected error on healthy run: %v", r.Err)
		}
	}
}

func TestRunQueryTargetsStreamReportsEachCompletion(t *testing.T) {
	targets := []queryTarget{
		{
			ProviderID: "slow",
			Account:    "a",
			Name:       "slow",
			query: func() (*provider.Usage, error) {
				time.Sleep(20 * time.Millisecond)
				return &provider.Usage{Provider: "slow"}, nil
			},
		},
		{
			ProviderID: "fast",
			Account:    "b",
			Name:       "fast",
			query: func() (*provider.Usage, error) {
				return &provider.Usage{Provider: "fast"}, nil
			},
		},
	}

	var callbacks []struct {
		idx, done, total int
		provider         string
	}
	results := runQueryTargetsStream(config.DefaultTestConfig(), targets, func(idx int, result queryResult, done, total int) {
		callbacks = append(callbacks, struct {
			idx, done, total int
			provider         string
		}{idx: idx, done: done, total: total, provider: result.Target.ProviderID})
	})

	if len(callbacks) != len(targets) {
		t.Fatalf("got %d completion callbacks, want %d", len(callbacks), len(targets))
	}
	for i, callback := range callbacks {
		if callback.done != i+1 || callback.total != len(targets) {
			t.Fatalf("callback %d progress = %d/%d, want %d/%d", i, callback.done, callback.total, i+1, len(targets))
		}
		if callback.idx < 0 || callback.idx >= len(targets) {
			t.Fatalf("callback %d has invalid target index %d", i, callback.idx)
		}
		if callback.provider != targets[callback.idx].ProviderID {
			t.Fatalf("callback %d provider = %q, target[%d] = %q", i, callback.provider, callback.idx, targets[callback.idx].ProviderID)
		}
	}
	if len(results) != len(targets) || results[0].Err != nil || results[1].Err != nil {
		t.Fatalf("unexpected final results: %+v", results)
	}
}

// The deadline must start before the launch loop: with more targets than
// workers, blocking on the semaphore previously postponed it indefinitely.
func TestRunQueryTargetsTimeoutWithQueuedTargets(t *testing.T) {
	origTimeout := queryOverallTimeout
	queryOverallTimeout = 100 * time.Millisecond
	t.Cleanup(func() { queryOverallTimeout = origTimeout })

	targets := make([]queryTarget, 6)
	for i := range targets {
		targets[i] = queryTarget{
			ProviderID: "slow",
			Account:    string(rune('a' + i)),
			Name:       "slow",
			query: func() (*provider.Usage, error) {
				time.Sleep(2 * time.Second)
				return &provider.Usage{Provider: "slow"}, nil
			},
		}
	}
	cfg := config.DefaultTestConfig()
	cfg.MaxConcurrentRequests = 5

	start := time.Now()
	results := runQueryTargets(cfg, targets)
	if elapsed := time.Since(start); elapsed >= time.Second {
		t.Fatalf("overall timeout ignored: run took %v", elapsed)
	}
	for i, result := range results {
		if result.Err == nil {
			t.Errorf("target %d: expected a timeout error", i)
		}
	}
}

// A source=cli account (Bailian) must route to the official CLI reader
// instead of falling through to the stored-key lookup.
func TestBuildTargetsRoutesBailianCLI(t *testing.T) {
	orig := bailianAvailable
	bailianAvailable = func() bool { return true }
	t.Cleanup(func() { bailianAvailable = orig })

	cfg := config.DefaultTestConfig()
	p := cfg.Providers["bailian"]
	p.Enabled = true
	p.Accounts = map[string]config.Account{"local": {Source: config.SourceCLI}}
	cfg.Providers["bailian"] = p

	targets, notes, err := buildTargets(cfg, "bailian", "")
	if err != nil {
		t.Fatal(err)
	}
	if len(notes) != 0 {
		t.Fatalf("unexpected notes: %v", notes)
	}
	if len(targets) != 1 || targets[0].ProviderID != "bailian" {
		t.Fatalf("expected one bailian target, got %+v", targets)
	}
}

func TestOpencodeAuthKey(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("XDG_DATA_HOME", "")
	dir := filepath.Join(home, ".local", "share", "opencode")
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	auth := `{"opencode-go":{"type":"api","key":"sk-opencode-test"},"minimax-cn":{"type":"api","key":"sk-minimax-test"}}`
	if err := os.WriteFile(filepath.Join(dir, "auth.json"), []byte(auth), 0600); err != nil {
		t.Fatal(err)
	}

	key, err := opencodeAuthKey("opencode-go")
	if err != nil || key != "sk-opencode-test" {
		t.Errorf("opencode-go key = %q, err=%v", key, err)
	}
	if _, err := opencodeAuthKey("missing"); err == nil {
		t.Error("expected an error for a missing auth entry")
	}

	// If XDG_DATA_HOME has auth.json without the requested entry, keep
	// searching the default location instead of failing.
	xdg := filepath.Join(home, "xdg")
	if err := os.MkdirAll(filepath.Join(xdg, "opencode"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(xdg, "opencode", "auth.json"), []byte(`{"other":{"type":"api","key":"sk-other"}}`), 0600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("XDG_DATA_HOME", xdg)
	key, err = opencodeAuthKey("opencode-go")
	if err != nil || key != "sk-opencode-test" {
		t.Errorf("fallback key = %q, err=%v", key, err)
	}
}
