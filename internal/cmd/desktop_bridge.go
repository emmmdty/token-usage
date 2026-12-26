package cmd

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/emmmdty/token-usage/internal/auth"
	"github.com/emmmdty/token-usage/internal/config"
	"github.com/emmmdty/token-usage/internal/desktop"
	"github.com/emmmdty/token-usage/internal/display"
	"github.com/emmmdty/token-usage/internal/i18n"
	"github.com/emmmdty/token-usage/internal/lockfile"
)

// DesktopSessionOptions configures an embedded desktop runtime session hosted
// by a native GUI shell (such as Wails).
type DesktopSessionOptions struct {
	RefreshInterval time.Duration
	LowThreshold    int
	EnableNotify    bool
	OnOpenDashboard func()
	OnQuit          func()
}

// DesktopSession owns the in-process API router, per-process auth token,
// background cache warmer, native system tray, and OS alert evaluator for the
// native desktop application.
type DesktopSession struct {
	ctx        context.Context
	cancel     context.CancelFunc
	token      string
	backend    *guiBackend
	apiHandler http.Handler
	tray       desktop.TrayController
	evaluator  *desktop.AlertEvaluator
	lock       *lockfile.Lock
	opts       DesktopSessionOptions

	refreshMu sync.Mutex
	closeOnce sync.Once
}

// NewDesktopSession initializes the embedded desktop backend, acquires the
// single-instance tray lock, and prepares the authenticated in-process HTTP
// handler shared with the Wails AssetServer.
func NewDesktopSession(parent context.Context, opts DesktopSessionOptions) (*DesktopSession, error) {
	if parent == nil {
		parent = context.Background()
	}
	if opts.RefreshInterval < time.Minute {
		opts.RefreshInterval = 5 * time.Minute
	}
	if opts.LowThreshold <= 0 || opts.LowThreshold > 99 {
		opts.LowThreshold = 15
	}

	resolveLanguage()

	lockPath, err := trayLockPath()
	if err != nil {
		return nil, err
	}
	lock, err := lockfile.TryAcquire(lockPath)
	if err != nil {
		return nil, errors.New(i18n.T("error.tray.already_running"))
	}

	rawToken := make([]byte, 32)
	if _, err := rand.Read(rawToken); err != nil {
		_ = lock.Release()
		return nil, fmt.Errorf("generate desktop token: %w", err)
	}
	token := base64.RawURLEncoding.EncodeToString(rawToken)

	auth.SetMasterPasswordPrompt(func() (string, error) {
		return "", auth.ErrMasterPasswordLocked
	})

	ctx, cancel := context.WithCancel(parent)
	backend := &guiBackend{baseCtx: ctx, desktopApp: true}

	s := &DesktopSession{
		ctx:       ctx,
		cancel:    cancel,
		token:     token,
		backend:   backend,
		evaluator: desktop.NewAlertEvaluator(float64(opts.LowThreshold), 2*time.Hour),
		lock:      lock,
		opts:      opts,
	}
	s.apiHandler = s.wrapAPI(backend.routes())

	s.tray = desktop.NewTray(desktop.TrayLabels{
		OpenDashboard: i18n.T("tray.menu.open"),
		RefreshNow:    i18n.T("tray.menu.refresh"),
		SwitchCodex:   i18n.T("tray.menu.switch_codex"),
		SwitchGemini:  i18n.T("tray.menu.switch_gemini"),
		Quit:          i18n.T("tray.menu.quit"),
	}, desktop.TrayCallbacks{
		OnOpenDashboard: opts.OnOpenDashboard,
		OnRefresh:       func() { go s.RefreshNow() },
		OnSwitchAccount: s.SwitchAccount,
		OnQuit: func() {
			if opts.OnQuit != nil {
				opts.OnQuit()
			}
		},
	})

	// Seed tray state immediately from cached overview snapshot when present.
	if cfgPath, err := getConfigPath(); err == nil {
		if cfg, err := config.LoadConfig(cfgPath); err == nil {
			if snap, ok := loadOverviewSnapshot(); ok {
				cached := filterSnapshotAccounts(cfg, snap, "", "")
				st, _ := buildTrayState(cfg, cached)
				s.tray.Update(st)
			}
		}
	}

	return s, nil
}

// Token returns the per-process random token exposed only to the desktop
// WebView via IPC binding.
func (s *DesktopSession) Token() string { return s.token }

// TraySupported reports whether the current platform attaches a native system
// tray icon that can restore or quit a hidden window.
func (s *DesktopSession) TraySupported() bool {
	return s != nil && s.tray != nil && s.tray.NativeSupported()
}

// APIHandler returns the token-protected /api/v1/* handler for Wails'
// AssetServer.
func (s *DesktopSession) APIHandler() http.Handler { return s.apiHandler }

// StartBackground launches the native system tray loop (on Windows) and the
// periodic warm-cache + OS notification loop.
func (s *DesktopSession) StartBackground() {
	go func() {
		_ = s.tray.Run(s.ctx)
	}()
	go func() {
		s.RefreshNow()
		ticker := time.NewTicker(s.opts.RefreshInterval)
		defer ticker.Stop()
		for {
			select {
			case <-s.ctx.Done():
				return
			case <-ticker.C:
				s.RefreshNow()
			}
		}
	}()
}

// RefreshNow refreshes the local quota snapshot cache, updates the tray
// tooltip/menu, and dispatches deduplicated OS alerts when enabled.
func (s *DesktopSession) RefreshNow() {
	if !s.refreshMu.TryLock() {
		return
	}
	defer s.refreshMu.Unlock()

	cfgPath, err := getConfigPath()
	if err != nil {
		return
	}
	cfg, err := config.LoadConfig(cfgPath)
	if err != nil {
		return
	}
	if s.backend.configureAuthAndLocked(cfg) {
		return
	}
	s.backend.quotaMu.Lock()
	results, qErr := fetchAndRender(cfg, "", "", true)
	s.backend.quotaMu.Unlock()
	if qErr != nil {
		return
	}
	trayState, alertSnaps := buildTrayState(cfg, results)
	s.tray.Update(trayState)
	if s.opts.EnableNotify {
		for _, a := range s.evaluator.Evaluate(alertSnaps, time.Now()) {
			_ = desktop.Notify(a.Title, a.Body)
		}
	}
}

// SwitchAccount performs a safe managed Codex or Antigravity account switch
// triggered from the native system tray menu.
func (s *DesktopSession) SwitchAccount(providerID, account string) {
	cfgPath, err := getConfigPath()
	if err != nil {
		return
	}
	cfg, err := config.LoadConfig(cfgPath)
	if err != nil {
		return
	}
	s.backend.writeMu.Lock()
	var switchErr error
	switch providerID {
	case "codex":
		if mgr, mErr := newCodexManager(cfg); mErr == nil {
			_, switchErr = mgr.Switch(s.ctx, account)
		} else {
			switchErr = mErr
		}
	case "antigravity":
		if mgr, mErr := newAgyManager(cfg); mErr == nil {
			_, switchErr = mgr.Switch(s.ctx, account)
		} else {
			switchErr = mErr
		}
	}
	s.backend.writeMu.Unlock()

	if s.opts.EnableNotify {
		if switchErr != nil {
			_ = desktop.Notify(i18n.T("tray.alert.switch_failed_title"), display.SanitizeControl(switchErr.Error()))
		} else {
			_ = desktop.Notify(i18n.T("tray.alert.switch_ok_title"), i18n.T("tray.alert.switch_ok_body", providerID, display.MaskAccount(account)))
		}
	}
	go s.RefreshNow()
}

// Close shuts down background loops, releases the single-instance lock, and
// restores the default auth prompt hook.
func (s *DesktopSession) Close() {
	s.closeOnce.Do(func() {
		s.cancel()
		s.backend.shutdown()
		auth.SetMasterPasswordPrompt(nil)
		if s.lock != nil {
			_ = s.lock.Release()
		}
	})
}

func (s *DesktopSession) wrapAPI(next http.Handler) http.Handler {
	expected := sha256.Sum256([]byte(s.token))
	matches := func(candidate string) bool {
		got := sha256.Sum256([]byte(candidate))
		return subtle.ConstantTimeCompare(got[:], expected[:]) == 1
	}

	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("Content-Security-Policy", "default-src 'self'; script-src 'self' 'unsafe-inline'; style-src 'self' 'unsafe-inline'; img-src 'self' data:; font-src 'self'; connect-src 'self'; media-src 'none'; object-src 'none'; base-uri 'none'; form-action 'self'; frame-ancestors 'none'")
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("X-Frame-Options", "DENY")
		h.Set("Referrer-Policy", "no-referrer")
		h.Set("Cache-Control", "no-store")

		defer func() {
			if rec := recover(); rec != nil {
				writeDesktopErr(w, http.StatusInternalServerError, "internal server error")
			}
		}()

		if strings.EqualFold(strings.TrimSpace(r.Header.Get("Sec-Fetch-Site")), "cross-site") {
			writeDesktopErr(w, http.StatusForbidden, "forbidden")
			return
		}
		if r.Method == http.MethodOptions {
			writeDesktopErr(w, http.StatusForbidden, "forbidden")
			return
		}
		authorized := false
		if authHeader := r.Header.Get("Authorization"); authHeader != "" {
			if scheme, value, ok := strings.Cut(authHeader, " "); ok && strings.EqualFold(scheme, "Bearer") {
				authorized = matches(strings.TrimSpace(value))
			}
		}
		if !authorized {
			authorized = matches(r.Header.Get("X-TU-Token"))
		}
		if !authorized {
			writeDesktopErr(w, http.StatusUnauthorized, "unauthorized")
			return
		}
		if r.URL.Path == "/api/v1/actions/quit" {
			if r.Method != http.MethodPost {
				w.Header().Set("Allow", http.MethodPost)
				writeDesktopErr(w, http.StatusMethodNotAllowed, "method not allowed")
				return
			}
			w.Header().Set("Content-Type", "application/json; charset=utf-8")
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte(`{"ok":true}`))
			if s.opts.OnQuit != nil {
				go s.opts.OnQuit()
			}
			return
		}
		next.ServeHTTP(w, r)
	})
}

func writeDesktopErr(w http.ResponseWriter, status int, msg string) {
	body, _ := json.Marshal(struct {
		Error string `json:"error"`
	}{Error: msg})
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_, _ = w.Write(body)
}
