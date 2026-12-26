package webui

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"embed"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"net"
	"net/http"
	"path"
	"strconv"
	"strings"
	"sync"
	"time"
)

//go:embed assets
var assetsFS embed.FS

// AssetsFS returns the embedded frontend assets rooted at the assets directory
// (index.html, app.css, app.js, icon.svg) so desktop shells can reuse them
// without duplicating static files.
func AssetsFS() fs.FS {
	sub, err := fs.Sub(assetsFS, "assets")
	if err != nil {
		return assetsFS
	}
	return sub
}

const (
	quitPath = "/api/v1/actions/quit"

	contentSecurityPolicy = "default-src 'self'; script-src 'self'; style-src 'self'; img-src 'self' data:; font-src 'self'; connect-src 'self'; media-src 'none'; object-src 'none'; base-uri 'none'; form-action 'self'; frame-ancestors 'none'"
)

// Options configures a local web UI server.
type Options struct {
	API    http.Handler // mounted at /api/; required
	Port   int          // 0 picks an ephemeral loopback port
	OnQuit func()       // optional; called asynchronously after an authorized quit request
}

// Server is a loopback-only HTTP server for the embedded GUI and API.
type Server struct {
	api    http.Handler
	onQuit func()
	token  string
	port   int

	listener net.Listener
	httpSrv  *http.Server
	handler  http.Handler

	quitOnce sync.Once
}

// New creates a server bound to 127.0.0.1. The listener is bound immediately
// so Port and URL are valid before Serve is called.
func New(opts Options) (*Server, error) {
	if opts.API == nil {
		return nil, errors.New("webui: API handler is required")
	}
	if opts.Port < 0 || opts.Port > 65535 {
		return nil, fmt.Errorf("webui: invalid port %d", opts.Port)
	}

	rawToken := make([]byte, 32)
	if _, err := rand.Read(rawToken); err != nil {
		return nil, fmt.Errorf("webui: generate token: %w", err)
	}
	token := base64.RawURLEncoding.EncodeToString(rawToken)

	listener, err := net.Listen("tcp", net.JoinHostPort("127.0.0.1", strconv.Itoa(opts.Port)))
	if err != nil {
		return nil, fmt.Errorf("webui: listen: %w", err)
	}
	tcpAddr, ok := listener.Addr().(*net.TCPAddr)
	if !ok {
		_ = listener.Close()
		return nil, errors.New("webui: unexpected listener address")
	}

	s := &Server{
		api:      opts.API,
		onQuit:   opts.OnQuit,
		token:    token,
		port:     tcpAddr.Port,
		listener: listener,
	}
	s.handler = http.HandlerFunc(s.handle)
	s.httpSrv = &http.Server{
		Handler:           s.handler,
		ReadHeaderTimeout: 10 * time.Second,
		IdleTimeout:       60 * time.Second,
	}
	return s, nil
}

// URL returns the loopback URL including the session token fragment.
func (s *Server) URL() string {
	return fmt.Sprintf("http://127.0.0.1:%d/#token=%s", s.port, s.token)
}

// Token returns the per-process API token.
func (s *Server) Token() string { return s.token }

// Port returns the bound loopback port.
func (s *Server) Port() int { return s.port }

// Handler returns the HTTP handler including all security middleware.
func (s *Server) Handler() http.Handler { return s.handler }

// Serve serves requests until ctx is canceled or Shutdown is called. It
// returns nil after a clean shutdown.
func (s *Server) Serve(ctx context.Context) error {
	serveErr := make(chan error, 1)
	go func() {
		serveErr <- s.httpSrv.Serve(s.listener)
	}()

	select {
	case <-ctx.Done():
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		shutdownErr := s.Shutdown(shutdownCtx)
		err := <-serveErr
		if shutdownErr != nil {
			return shutdownErr
		}
		if err != nil && !errors.Is(err, http.ErrServerClosed) && !errors.Is(err, net.ErrClosed) {
			return err
		}
		return nil
	case err := <-serveErr:
		if err == nil || errors.Is(err, http.ErrServerClosed) || errors.Is(err, net.ErrClosed) {
			return nil
		}
		return err
	}
}

// Shutdown gracefully stops the HTTP server and releases the listener.
func (s *Server) Shutdown(ctx context.Context) error {
	err := s.httpSrv.Shutdown(ctx)
	if closeErr := s.listener.Close(); closeErr != nil && !errors.Is(closeErr, net.ErrClosed) && err == nil {
		err = closeErr
	}
	return err
}

func (s *Server) handle(w http.ResponseWriter, r *http.Request) {
	defer func() {
		if recover() != nil {
			writeError(w, http.StatusInternalServerError, "internal error")
		}
	}()
	setSecurityHeaders(w)

	if !s.hostAllowed(r.Host) {
		writeError(w, http.StatusForbidden, "forbidden")
		return
	}

	if strings.HasPrefix(r.URL.Path, "/api/") {
		if !s.originAllowed(r) {
			writeError(w, http.StatusForbidden, "forbidden")
			return
		}
		if strings.EqualFold(strings.TrimSpace(r.Header.Get("Sec-Fetch-Site")), "cross-site") {
			writeError(w, http.StatusForbidden, "forbidden")
			return
		}
		if r.Method == http.MethodOptions {
			writeError(w, http.StatusForbidden, "forbidden")
			return
		}
		if !s.authorized(r) {
			writeError(w, http.StatusUnauthorized, "unauthorized")
			return
		}
		if r.URL.Path == quitPath {
			s.handleQuit(w, r)
			return
		}
		s.api.ServeHTTP(w, r)
		return
	}

	s.serveStatic(w, r)
}

func (s *Server) handleQuit(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		w.Header().Set("Allow", http.MethodPost)
		writeError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write([]byte(`{"ok":true}`))
	if flusher, ok := w.(http.Flusher); ok {
		flusher.Flush()
	}
	s.quitOnce.Do(func() {
		if s.onQuit != nil {
			go s.onQuit()
		}
	})
}

func (s *Server) serveStatic(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		w.Header().Set("Allow", "GET, HEAD")
		writeError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}

	var name string
	switch {
	case r.URL.Path == "/":
		name = "assets/index.html"
	case strings.HasPrefix(r.URL.Path, "/assets/"):
		asset := strings.TrimPrefix(r.URL.Path, "/assets/")
		if !validAssetName(asset) {
			writeError(w, http.StatusNotFound, "not found")
			return
		}
		name = "assets/" + asset
	default:
		writeError(w, http.StatusNotFound, "not found")
		return
	}

	data, err := assetsFS.ReadFile(name)
	if err != nil {
		writeError(w, http.StatusNotFound, "not found")
		return
	}
	w.Header().Set("Content-Type", contentTypeFor(name))
	w.Header().Set("Content-Length", strconv.Itoa(len(data)))
	w.WriteHeader(http.StatusOK)
	if r.Method != http.MethodHead {
		_, _ = w.Write(data)
	}
}

func validAssetName(name string) bool {
	if name == "" || name == "." || name == ".." {
		return false
	}
	if strings.HasPrefix(name, ".") || strings.Contains(name, "..") {
		return false
	}
	if strings.ContainsAny(name, "/\\\x00") {
		return false
	}
	return true
}

func contentTypeFor(name string) string {
	switch strings.ToLower(path.Ext(name)) {
	case ".html", ".htm":
		return "text/html; charset=utf-8"
	case ".css":
		return "text/css; charset=utf-8"
	case ".js":
		return "text/javascript; charset=utf-8"
	case ".json":
		return "application/json; charset=utf-8"
	case ".svg":
		return "image/svg+xml"
	case ".png":
		return "image/png"
	case ".ico":
		return "image/x-icon"
	case ".woff":
		return "font/woff"
	case ".woff2":
		return "font/woff2"
	default:
		return "application/octet-stream"
	}
}

func setSecurityHeaders(w http.ResponseWriter) {
	h := w.Header()
	h.Set("Content-Security-Policy", contentSecurityPolicy)
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("X-Frame-Options", "DENY")
	h.Set("Referrer-Policy", "no-referrer")
	h.Set("Cache-Control", "no-store")
}

func (s *Server) hostAllowed(host string) bool {
	hostname, port, err := net.SplitHostPort(host)
	if err != nil {
		return false
	}
	if port != strconv.Itoa(s.port) {
		return false
	}
	switch strings.ToLower(hostname) {
	case "127.0.0.1", "localhost":
		return true
	default:
		return false
	}
}

func (s *Server) originAllowed(r *http.Request) bool {
	origin := r.Header.Get("Origin")
	if origin == "" {
		return true
	}
	port := strconv.Itoa(s.port)
	return origin == "http://127.0.0.1:"+port || origin == "http://localhost:"+port
}

func (s *Server) authorized(r *http.Request) bool {
	expected := sha256.Sum256([]byte(s.token))
	matches := func(candidate string) bool {
		got := sha256.Sum256([]byte(candidate))
		return subtle.ConstantTimeCompare(got[:], expected[:]) == 1
	}

	if auth := r.Header.Get("Authorization"); auth != "" {
		if scheme, value, ok := strings.Cut(auth, " "); ok && strings.EqualFold(scheme, "Bearer") {
			if matches(strings.TrimSpace(value)) {
				return true
			}
		}
	}
	return matches(r.Header.Get("X-TU-Token"))
}

func writeError(w http.ResponseWriter, status int, message string) {
	body, _ := json.Marshal(struct {
		Error string `json:"error"`
	}{Error: message})
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_, _ = w.Write(body)
}
