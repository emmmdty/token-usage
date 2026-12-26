// Package desktopcore exports the minimal, pure-Go façade needed by the
// standalone desktop application module (desktop/) to reuse token-usage's
// embedded web assets, authenticated API handler, system tray, and OS
// notification engine without pulling Wails or CGO into the CLI module.
package desktopcore

import (
	"context"
	"io/fs"
	"net/http"
	"path"
	"strconv"
	"strings"

	"github.com/emmmdty/token-usage/internal/cmd"
	"github.com/emmmdty/token-usage/internal/version"
	"github.com/emmmdty/token-usage/internal/webui"
)

// Options aliases cmd.DesktopSessionOptions for external desktop shells.
type Options = cmd.DesktopSessionOptions

// Session aliases cmd.DesktopSession for external desktop shells.
type Session = cmd.DesktopSession

// NewSession initializes an embedded desktop session backed by the CLI core.
func NewSession(ctx context.Context, opts Options) (*Session, error) {
	return cmd.NewDesktopSession(ctx, opts)
}

// AssetsFS returns the embedded frontend assets (index.html, app.css, app.js,
// icon.svg) shared between `tu gui` and the standalone desktop app.
func AssetsFS() fs.FS {
	return webui.AssetsFS()
}

// Version returns the application semantic version string.
func Version() string {
	return version.Version
}

// DesktopSecurityHeaders applies defensive browser-isolation headers for
// embedded desktop WebView responses while staying compatible with Wails'
// injected runtime script.
func DesktopSecurityHeaders(h http.Header) {
	h.Set("Content-Security-Policy", "default-src 'self'; script-src 'self' 'unsafe-inline'; style-src 'self' 'unsafe-inline'; img-src 'self' data:; font-src 'self'; connect-src 'self'; media-src 'none'; object-src 'none'; base-uri 'none'; form-action 'self'; frame-ancestors 'none'")
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("X-Frame-Options", "DENY")
	h.Set("Referrer-Policy", "no-referrer")
	h.Set("Cache-Control", "no-store")
}

// NewAssetAPIHandler wraps the session's /api/v1/* handler and /assets/*
// static files so Wails' AssetServer serves both the exact embedded web UI
// and authenticated in-process API routes with zero file duplication.
func NewAssetAPIHandler(session *Session) http.Handler {
	api := session.APIHandler()
	assets := webui.AssetsFS()
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "/api/") {
			api.ServeHTTP(w, r)
			return
		}
		DesktopSecurityHeaders(w.Header())
		if strings.HasPrefix(r.URL.Path, "/assets/") && (r.Method == http.MethodGet || r.Method == http.MethodHead) {
			name := strings.TrimPrefix(r.URL.Path, "/assets/")
			if name != "" && !strings.HasPrefix(name, ".") && !strings.Contains(name, "..") && !strings.ContainsAny(name, "/\\\x00") {
				if data, err := fs.ReadFile(assets, name); err == nil {
					w.Header().Set("Content-Type", assetContentType(name))
					w.Header().Set("Content-Length", strconv.Itoa(len(data)))
					w.WriteHeader(http.StatusOK)
					if r.Method != http.MethodHead {
						_, _ = w.Write(data)
					}
					return
				}
			}
		}
		http.NotFound(w, r)
	})
}

func assetContentType(name string) string {
	switch strings.ToLower(path.Ext(name)) {
	case ".html", ".htm":
		return "text/html; charset=utf-8"
	case ".css":
		return "text/css; charset=utf-8"
	case ".js":
		return "text/javascript; charset=utf-8"
	case ".svg":
		return "image/svg+xml"
	case ".png":
		return "image/png"
	default:
		return "application/octet-stream"
	}
}
