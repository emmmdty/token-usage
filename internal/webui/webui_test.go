package webui

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
)

func testServer(t *testing.T, opts Options) *Server {
	t.Helper()
	if opts.API == nil {
		opts.API = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"api":true}`))
		})
	}
	s, err := New(opts)
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		_ = s.Shutdown(ctx)
	})
	return s
}

func reqFor(s *Server, method, target string) *http.Request {
	req := httptest.NewRequest(method, target, nil)
	req.Host = fmt.Sprintf("127.0.0.1:%d", s.Port())
	return req
}

func serveRequest(s *Server, req *http.Request) *httptest.ResponseRecorder {
	rr := httptest.NewRecorder()
	s.Handler().ServeHTTP(rr, req)
	return rr
}

func assertSecurityHeaders(t *testing.T, rr *httptest.ResponseRecorder) {
	t.Helper()
	want := map[string]string{
		"Content-Security-Policy": "default-src 'self'; script-src 'self'; style-src 'self'; img-src 'self' data:; font-src 'self'; connect-src 'self'; media-src 'none'; object-src 'none'; base-uri 'none'; form-action 'self'; frame-ancestors 'none'",
		"X-Content-Type-Options":  "nosniff",
		"X-Frame-Options":         "DENY",
		"Referrer-Policy":         "no-referrer",
		"Cache-Control":           "no-store",
	}
	for key, value := range want {
		if got := rr.Header().Get(key); got != value {
			t.Errorf("%s = %q, want %q", key, got, value)
		}
	}
	if got := rr.Header().Get("Access-Control-Allow-Origin"); got != "" {
		t.Errorf("unexpected CORS header: %q", got)
	}
}

func TestNewURLAndToken(t *testing.T) {
	s := testServer(t, Options{})
	url := s.URL()
	re := regexp.MustCompile(`^http://127\.0\.0\.1:(\d+)/#token=([A-Za-z0-9_-]+)$`)
	m := re.FindStringSubmatch(url)
	if m == nil {
		t.Fatalf("URL = %q, does not match expected loopback form", url)
	}
	port, err := strconv.Atoi(m[1])
	if err != nil {
		t.Fatalf("parse URL port: %v", err)
	}
	if port != s.Port() {
		t.Errorf("URL port %d != Port() %d", port, s.Port())
	}
	if port == 0 {
		t.Error("ephemeral port must resolve to a nonzero bound port")
	}
	if m[2] != s.Token() {
		t.Errorf("URL token %q != Token() %q", m[2], s.Token())
	}
	if len(s.Token()) != 43 {
		t.Errorf("token length = %d, want 43 (32 random bytes base64url without padding)", len(s.Token()))
	}
	if strings.Contains(url, "0.0.0.0") {
		t.Errorf("URL %q must not advertise a wildcard bind", url)
	}

	other := testServer(t, Options{})
	if other.Token() == s.Token() {
		t.Error("each server must generate its own random token")
	}
}

func TestNewRejectsInvalidOptions(t *testing.T) {
	cases := []Options{
		{API: nil},
		{API: http.NotFoundHandler(), Port: -1},
		{API: http.NotFoundHandler(), Port: 65536},
	}
	for _, opts := range cases {
		s, err := New(opts)
		if err == nil {
			ctx, cancel := context.WithTimeout(context.Background(), time.Second)
			_ = s.Shutdown(ctx)
			cancel()
			t.Errorf("New(%+v) succeeded, want error", opts)
		}
	}
}

func TestHostAllowlist(t *testing.T) {
	s := testServer(t, Options{})
	port := s.Port()

	for _, host := range []string{
		fmt.Sprintf("127.0.0.1:%d", port),
		fmt.Sprintf("localhost:%d", port),
		fmt.Sprintf("LOCALHOST:%d", port),
	} {
		req := reqFor(s, http.MethodGet, "/")
		req.Host = host
		rr := serveRequest(s, req)
		if rr.Code != http.StatusOK {
			t.Errorf("Host %q: status = %d, want 200", host, rr.Code)
		}
		assertSecurityHeaders(t, rr)
	}

	for _, host := range []string{
		"",
		"evil.example",
		fmt.Sprintf("evil.example:%d", port),
		fmt.Sprintf("127.0.0.1:%d", port+1),
		"127.0.0.1",
		"localhost",
		fmt.Sprintf("0.0.0.0:%d", port),
		fmt.Sprintf("[::1]:%d", port),
		fmt.Sprintf("127.0.0.1:%d.evil.example", port),
	} {
		req := reqFor(s, http.MethodGet, "/")
		req.Host = host
		rr := serveRequest(s, req)
		if rr.Code != http.StatusForbidden {
			t.Errorf("Host %q: status = %d, want 403", host, rr.Code)
		}
		assertSecurityHeaders(t, rr)
	}

	// Host rejection applies before API token checks.
	req := reqFor(s, http.MethodGet, "/api/v1/meta")
	req.Host = fmt.Sprintf("evil.example:%d", port)
	req.Header.Set("Authorization", "Bearer "+s.Token())
	if rr := serveRequest(s, req); rr.Code != http.StatusForbidden {
		t.Errorf("API with bad Host: status = %d, want 403", rr.Code)
	}
}

func TestAPIAuthAndForwarding(t *testing.T) {
	var mu sync.Mutex
	var seen []string
	api := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		seen = append(seen, r.URL.Path+"?"+r.URL.RawQuery)
		mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"ok":true}`))
	})
	s := testServer(t, Options{API: api})
	token := s.Token()

	unauthorized := []struct {
		name string
		req  *http.Request
	}{
		{"missing", reqFor(s, http.MethodGet, "/api/v1/meta")},
		{"wrong bearer", func() *http.Request {
			r := reqFor(s, http.MethodGet, "/api/v1/meta")
			r.Header.Set("Authorization", "Bearer wrong-token")
			return r
		}()},
		{"wrong scheme", func() *http.Request {
			r := reqFor(s, http.MethodGet, "/api/v1/meta")
			r.Header.Set("Authorization", "Basic "+token)
			return r
		}()},
		{"wrong x-tu-token", func() *http.Request {
			r := reqFor(s, http.MethodGet, "/api/v1/meta")
			r.Header.Set("X-TU-Token", "wrong-token")
			return r
		}()},
	}
	for _, tc := range unauthorized {
		rr := serveRequest(s, tc.req)
		if rr.Code != http.StatusUnauthorized {
			t.Errorf("%s: status = %d, want 401", tc.name, rr.Code)
		}
		if ct := rr.Header().Get("Content-Type"); !strings.HasPrefix(ct, "application/json") {
			t.Errorf("%s: Content-Type = %q, want JSON", tc.name, ct)
		}
		if !strings.Contains(rr.Body.String(), `"error"`) {
			t.Errorf("%s: body %q is not a JSON error", tc.name, rr.Body.String())
		}
		assertSecurityHeaders(t, rr)
	}
	mu.Lock()
	if len(seen) != 0 {
		t.Errorf("API handler called for unauthorized requests: %v", seen)
	}
	mu.Unlock()

	authorized := []struct {
		name   string
		target string
		setup  func(*http.Request)
	}{
		{"bearer", "/api/v1/meta", func(r *http.Request) {
			r.Header.Set("Authorization", "Bearer "+token)
		}},
		{"bearer lowercase scheme", "/api/v1/meta", func(r *http.Request) {
			r.Header.Set("Authorization", "bearer "+token)
		}},
		{"x-tu-token", "/api/v1/meta", func(r *http.Request) {
			r.Header.Set("X-TU-Token", token)
		}},
		{"query preserved", "/api/v1/quota?refresh=1", func(r *http.Request) {
			r.Header.Set("Authorization", "Bearer "+token)
		}},
	}
	for _, tc := range authorized {
		req := reqFor(s, http.MethodGet, tc.target)
		tc.setup(req)
		rr := serveRequest(s, req)
		if rr.Code != http.StatusOK {
			t.Errorf("%s: status = %d, want 200", tc.name, rr.Code)
		}
		if strings.TrimSpace(rr.Body.String()) != `{"ok":true}` {
			t.Errorf("%s: body = %q, want API response", tc.name, rr.Body.String())
		}
		assertSecurityHeaders(t, rr)
	}

	mu.Lock()
	wantSeen := []string{
		"/api/v1/meta?",
		"/api/v1/meta?",
		"/api/v1/meta?",
		"/api/v1/quota?refresh=1",
	}
	if len(seen) != len(wantSeen) {
		t.Fatalf("API paths = %v, want %v", seen, wantSeen)
	}
	for i := range wantSeen {
		if seen[i] != wantSeen[i] {
			t.Errorf("API path[%d] = %q, want %q", i, seen[i], wantSeen[i])
		}
	}
	mu.Unlock()
}

func TestAPIOriginFetchSiteAndOptions(t *testing.T) {
	apiCalls := 0
	api := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		apiCalls++
		w.WriteHeader(http.StatusOK)
	})
	s := testServer(t, Options{API: api})
	token := s.Token()
	port := s.Port()

	newReq := func(origin string) *http.Request {
		req := reqFor(s, http.MethodGet, "/api/v1/meta")
		req.Header.Set("Authorization", "Bearer "+token)
		if origin != "" {
			req.Header.Set("Origin", origin)
		}
		return req
	}

	for _, origin := range []string{
		fmt.Sprintf("http://127.0.0.1:%d", port),
		fmt.Sprintf("http://localhost:%d", port),
	} {
		if rr := serveRequest(s, newReq(origin)); rr.Code != http.StatusOK {
			t.Errorf("Origin %q: status = %d, want 200", origin, rr.Code)
		}
	}
	before := apiCalls
	for _, origin := range []string{
		"null",
		"http://evil.example",
		fmt.Sprintf("http://127.0.0.1:%d", port+1),
		fmt.Sprintf("http://127.0.0.1:%d.evil.example", port),
		fmt.Sprintf("https://127.0.0.1:%d", port),
	} {
		rr := serveRequest(s, newReq(origin))
		if rr.Code != http.StatusForbidden {
			t.Errorf("Origin %q: status = %d, want 403", origin, rr.Code)
		}
		assertSecurityHeaders(t, rr)
	}
	if apiCalls != before {
		t.Errorf("API handler called %d times for rejected origins", apiCalls-before)
	}

	for _, site := range []string{"cross-site", "Cross-Site"} {
		req := newReq(fmt.Sprintf("http://127.0.0.1:%d", port))
		req.Header.Set("Sec-Fetch-Site", site)
		if rr := serveRequest(s, req); rr.Code != http.StatusForbidden {
			t.Errorf("Sec-Fetch-Site %q: status = %d, want 403", site, rr.Code)
		}
	}
	for _, site := range []string{"same-origin", "none", ""} {
		req := newReq("")
		if site != "" {
			req.Header.Set("Sec-Fetch-Site", site)
		}
		if rr := serveRequest(s, req); rr.Code != http.StatusOK {
			t.Errorf("Sec-Fetch-Site %q: status = %d, want 200", site, rr.Code)
		}
	}

	req := reqFor(s, http.MethodOptions, "/api/v1/meta")
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Origin", fmt.Sprintf("http://127.0.0.1:%d", port))
	rr := serveRequest(s, req)
	if rr.Code != http.StatusForbidden {
		t.Errorf("OPTIONS: status = %d, want 403", rr.Code)
	}
	if got := rr.Header().Get("Access-Control-Allow-Methods"); got != "" {
		t.Errorf("unexpected CORS methods header: %q", got)
	}
	assertSecurityHeaders(t, rr)
}

func TestQuitEndpoint(t *testing.T) {
	apiCalls := 0
	api := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		apiCalls++
		w.WriteHeader(http.StatusOK)
	})

	release := make(chan struct{})
	var releaseOnce sync.Once
	doRelease := func() { releaseOnce.Do(func() { close(release) }) }
	defer doRelease()

	onQuitStarted := make(chan struct{})
	var quitMu sync.Mutex
	onQuitCalls := 0
	s := testServer(t, Options{
		API: api,
		OnQuit: func() {
			quitMu.Lock()
			onQuitCalls++
			quitMu.Unlock()
			close(onQuitStarted)
			<-release
		},
	})
	token := s.Token()

	req := reqFor(s, http.MethodGet, quitPath)
	req.Header.Set("Authorization", "Bearer "+token)
	if rr := serveRequest(s, req); rr.Code != http.StatusMethodNotAllowed {
		t.Errorf("GET quit: status = %d, want 405", rr.Code)
	}

	req = reqFor(s, http.MethodPost, quitPath)
	if rr := serveRequest(s, req); rr.Code != http.StatusUnauthorized {
		t.Errorf("unauthenticated POST quit: status = %d, want 401", rr.Code)
	}

	req = reqFor(s, http.MethodPost, quitPath)
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Origin", "http://evil.example")
	if rr := serveRequest(s, req); rr.Code != http.StatusForbidden {
		t.Errorf("cross-origin POST quit: status = %d, want 403", rr.Code)
	}

	req = reqFor(s, http.MethodPost, quitPath)
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Origin", fmt.Sprintf("http://127.0.0.1:%d", s.Port()))
	done := make(chan *httptest.ResponseRecorder, 1)
	go func() {
		done <- serveRequest(s, req)
	}()

	var rr *httptest.ResponseRecorder
	select {
	case rr = <-done:
	case <-time.After(2 * time.Second):
		doRelease()
		t.Fatal("quit handler blocked waiting for OnQuit")
	}
	if rr.Code != http.StatusOK {
		t.Errorf("POST quit: status = %d, want 200", rr.Code)
	}
	if got := rr.Body.String(); got != `{"ok":true}` {
		t.Errorf("POST quit body = %q, want %q", got, `{"ok":true}`)
	}
	if ct := rr.Header().Get("Content-Type"); !strings.HasPrefix(ct, "application/json") {
		t.Errorf("POST quit Content-Type = %q, want JSON", ct)
	}
	assertSecurityHeaders(t, rr)

	select {
	case <-onQuitStarted:
	case <-time.After(2 * time.Second):
		doRelease()
		t.Fatal("OnQuit was not invoked")
	}
	if apiCalls != 0 {
		t.Errorf("quit endpoint was forwarded to API handler %d times", apiCalls)
	}
	quitMu.Lock()
	if onQuitCalls != 1 {
		t.Errorf("OnQuit called %d times, want 1", onQuitCalls)
	}
	quitMu.Unlock()
	doRelease()
}

func TestStaticAssets(t *testing.T) {
	s := testServer(t, Options{})

	wantIndex, err := assetsFS.ReadFile("assets/index.html")
	if err != nil {
		t.Fatalf("embedded index.html missing: %v", err)
	}
	rr := serveRequest(s, reqFor(s, http.MethodGet, "/"))
	if rr.Code != http.StatusOK {
		t.Fatalf("GET /: status = %d, want 200", rr.Code)
	}
	if ct := rr.Header().Get("Content-Type"); ct != "text/html; charset=utf-8" {
		t.Errorf("GET /: Content-Type = %q", ct)
	}
	if got := rr.Body.Bytes(); string(got) != string(wantIndex) {
		t.Errorf("GET /: body does not match embedded index.html")
	}
	assertSecurityHeaders(t, rr)

	for _, tc := range []struct {
		target      string
		embedded    string
		contentType string
	}{
		{"/assets/app.css", "assets/app.css", "text/css; charset=utf-8"},
		{"/assets/app.js", "assets/app.js", "text/javascript; charset=utf-8"},
	} {
		want, err := assetsFS.ReadFile(tc.embedded)
		if err != nil {
			t.Fatalf("embedded %s missing: %v", tc.embedded, err)
		}
		rr := serveRequest(s, reqFor(s, http.MethodGet, tc.target))
		if rr.Code != http.StatusOK {
			t.Errorf("GET %s: status = %d, want 200", tc.target, rr.Code)
			continue
		}
		if ct := rr.Header().Get("Content-Type"); ct != tc.contentType {
			t.Errorf("GET %s: Content-Type = %q, want %q", tc.target, ct, tc.contentType)
		}
		if rr.Body.String() != string(want) {
			t.Errorf("GET %s: body does not match embedded %s", tc.target, tc.embedded)
		}
		assertSecurityHeaders(t, rr)
	}

	for _, tc := range []struct {
		target   string
		embedded string
	}{
		{"/", "assets/index.html"},
		{"/assets/app.css", "assets/app.css"},
	} {
		want, err := assetsFS.ReadFile(tc.embedded)
		if err != nil {
			t.Fatalf("embedded %s missing: %v", tc.embedded, err)
		}
		rr := serveRequest(s, reqFor(s, http.MethodHead, tc.target))
		if rr.Code != http.StatusOK {
			t.Errorf("HEAD %s: status = %d, want 200", tc.target, rr.Code)
		}
		if rr.Body.Len() != 0 {
			t.Errorf("HEAD %s: body length = %d, want 0", tc.target, rr.Body.Len())
		}
		if got := rr.Header().Get("Content-Length"); got != strconv.Itoa(len(want)) {
			t.Errorf("HEAD %s: Content-Length = %q, want %d", tc.target, got, len(want))
		}
	}

	for _, target := range []string{
		"/nope",
		"/index.html",
		"/assets/",
		"/assets/missing.js",
		"/assets/../index.html",
		"/assets/..%2findex.html",
		"/assets/%2e%2e/index.html",
		"/assets/.hidden",
	} {
		rr := serveRequest(s, reqFor(s, http.MethodGet, target))
		if rr.Code != http.StatusNotFound {
			t.Errorf("GET %s: status = %d, want 404", target, rr.Code)
		}
		assertSecurityHeaders(t, rr)
	}

	for _, target := range []string{"/", "/assets/app.css"} {
		for _, method := range []string{http.MethodPost, http.MethodPut, http.MethodDelete} {
			rr := serveRequest(s, reqFor(s, method, target))
			if rr.Code != http.StatusMethodNotAllowed {
				t.Errorf("%s %s: status = %d, want 405", method, target, rr.Code)
			}
			assertSecurityHeaders(t, rr)
		}
	}
}

func TestContentTypeFor(t *testing.T) {
	cases := map[string]string{
		"index.html":    "text/html; charset=utf-8",
		"app.css":       "text/css; charset=utf-8",
		"app.js":        "text/javascript; charset=utf-8",
		"messages.json": "application/json; charset=utf-8",
		"icon.svg":      "image/svg+xml",
		"icon.png":      "image/png",
		"blob.bin":      "application/octet-stream",
	}
	for name, want := range cases {
		if got := contentTypeFor(name); got != want {
			t.Errorf("contentTypeFor(%q) = %q, want %q", name, got, want)
		}
	}
}

func TestServeAndCancel(t *testing.T) {
	s := testServer(t, Options{})
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	serveErr := make(chan error, 1)
	go func() {
		serveErr <- s.Serve(ctx)
	}()

	client := &http.Client{
		Timeout:   2 * time.Second,
		Transport: &http.Transport{Proxy: nil, DisableKeepAlives: true},
	}
	resp, err := client.Get(fmt.Sprintf("http://127.0.0.1:%d/", s.Port()))
	if err != nil {
		cancel()
		t.Fatalf("GET / over loopback: %v", err)
	}
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		cancel()
		t.Fatalf("GET / over loopback: status = %d, want 200", resp.StatusCode)
	}

	cancel()
	select {
	case err := <-serveErr:
		if err != nil {
			t.Fatalf("Serve returned error after context cancel: %v", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("Serve did not return after context cancel")
	}
}

func TestShutdownUnblocksServe(t *testing.T) {
	s := testServer(t, Options{})
	serveErr := make(chan error, 1)
	go func() {
		serveErr <- s.Serve(context.Background())
	}()

	client := &http.Client{
		Timeout:   2 * time.Second,
		Transport: &http.Transport{Proxy: nil, DisableKeepAlives: true},
	}
	resp, err := client.Get(fmt.Sprintf("http://127.0.0.1:%d/", s.Port()))
	if err != nil {
		t.Fatalf("GET / over loopback: %v", err)
	}
	_ = resp.Body.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	if err := s.Shutdown(ctx); err != nil {
		t.Fatalf("Shutdown: %v", err)
	}

	select {
	case err := <-serveErr:
		if err != nil {
			t.Fatalf("Serve returned error after Shutdown: %v", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("Serve did not return after Shutdown")
	}
}

func TestBrowserCommand(t *testing.T) {
	const url = "http://127.0.0.1:4321/#token=abc"
	noEnv := func(string) string { return "" }
	wslDistro := func(key string) string {
		if key == "WSL_DISTRO_NAME" {
			return "Ubuntu"
		}
		return ""
	}
	wslInterop := func(key string) string {
		if key == "WSL_INTEROP" {
			return "/run/WSL/1_interop"
		}
		return ""
	}
	found := func(name string) (string, error) { return "/usr/bin/" + name, nil }
	onlyCmd := func(name string) (string, error) {
		if name == "cmd.exe" {
			return "/mnt/c/Windows/System32/cmd.exe", nil
		}
		return "", errors.New("not found")
	}
	missing := func(string) (string, error) { return "", errors.New("not found") }

	cases := []struct {
		name     string
		goos     string
		getenv   func(string) string
		findExec func(string) (string, error)
		wantName string
		wantArgs []string
	}{
		{"windows", "windows", noEnv, missing, "rundll32.exe", []string{"url.dll,FileProtocolHandler", url}},
		{"darwin", "darwin", noEnv, missing, "open", []string{url}},
		{"linux", "linux", noEnv, missing, "xdg-open", []string{url}},
		{"wsl distro with wslview", "linux", wslDistro, found, "wslview", []string{url}},
		{"wsl interop with wslview", "linux", wslInterop, found, "wslview", []string{url}},
		{"wsl fallback cmd.exe", "linux", wslDistro, onlyCmd, "cmd.exe", []string{"/c", "start", "", url}},
		{"wsl fallback xdg-open", "linux", wslDistro, missing, "xdg-open", []string{url}},
	}
	for _, tc := range cases {
		name, args := browserCommand(tc.goos, url, tc.getenv, tc.findExec)
		if name != tc.wantName {
			t.Errorf("%s: command = %q, want %q", tc.name, name, tc.wantName)
		}
		if len(args) != len(tc.wantArgs) {
			t.Errorf("%s: args = %q, want %q", tc.name, args, tc.wantArgs)
			continue
		}
		for i := range args {
			if args[i] != tc.wantArgs[i] {
				t.Errorf("%s: args = %q, want %q", tc.name, args, tc.wantArgs)
				break
			}
		}
	}
}
