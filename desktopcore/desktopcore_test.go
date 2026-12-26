package desktopcore

import (
	"context"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestDesktopCoreSessionAndAssetHandler(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("TOKEN_USAGE_KEYRING_DISABLED", "1")
	t.Setenv("TOKEN_USAGE_MASTER_PASSWORD", "ci-test-master-password")

	quitCalled := make(chan struct{}, 1)
	sess, err := NewSession(context.Background(), Options{
		RefreshInterval: 5 * time.Minute,
		LowThreshold:    15,
		EnableNotify:    false,
		OnQuit: func() {
			select {
			case quitCalled <- struct{}{}:
			default:
			}
		},
	})
	if err != nil {
		t.Fatalf("NewSession: %v", err)
	}
	defer sess.Close()

	if len(sess.Token()) < 32 {
		t.Fatalf("expected strong random token, got len=%d", len(sess.Token()))
	}

	// Shared AssetsFS must contain index.html, app.js, app.css, icon.svg.
	for _, name := range []string{"index.html", "app.js", "app.css", "icon.svg"} {
		if _, err := fs.Stat(AssetsFS(), name); err != nil {
			t.Errorf("AssetsFS missing %s: %v", name, err)
		}
	}

	handler := NewAssetAPIHandler(sess)

	// 1. Static asset under /assets/ is served without token.
	rrAsset := httptest.NewRecorder()
	handler.ServeHTTP(rrAsset, httptest.NewRequest(http.MethodGet, "/assets/app.js", nil))
	if rrAsset.Code != http.StatusOK || rrAsset.Body.Len() == 0 {
		t.Fatalf("GET /assets/app.js status=%d len=%d", rrAsset.Code, rrAsset.Body.Len())
	}

	// 2. API without token must be rejected with 401.
	rrUnauth := httptest.NewRecorder()
	handler.ServeHTTP(rrUnauth, httptest.NewRequest(http.MethodGet, "/api/v1/meta", nil))
	if rrUnauth.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 without token, got %d", rrUnauth.Code)
	}

	// 3. API with per-process Bearer token succeeds.
	reqMeta := httptest.NewRequest(http.MethodGet, "/api/v1/meta", nil)
	reqMeta.Header.Set("Authorization", "Bearer "+sess.Token())
	rrMeta := httptest.NewRecorder()
	handler.ServeHTTP(rrMeta, reqMeta)
	if rrMeta.Code != http.StatusOK {
		t.Fatalf("GET /api/v1/meta status=%d body=%s", rrMeta.Code, rrMeta.Body.String())
	}

	// 4. Autostart status endpoint works read-only.
	reqAuto := httptest.NewRequest(http.MethodGet, "/api/v1/autostart", nil)
	reqAuto.Header.Set("Authorization", "Bearer "+sess.Token())
	rrAuto := httptest.NewRecorder()
	handler.ServeHTTP(rrAuto, reqAuto)
	if rrAuto.Code != http.StatusOK {
		t.Fatalf("GET /api/v1/autostart status=%d body=%s", rrAuto.Code, rrAuto.Body.String())
	}

	// 5. Authorized quit triggers OnQuit.
	reqQuit := httptest.NewRequest(http.MethodPost, "/api/v1/actions/quit", nil)
	reqQuit.Header.Set("Authorization", "Bearer "+sess.Token())
	rrQuit := httptest.NewRecorder()
	handler.ServeHTTP(rrQuit, reqQuit)
	if rrQuit.Code != http.StatusOK {
		t.Fatalf("POST /api/v1/actions/quit status=%d", rrQuit.Code)
	}
	select {
	case <-quitCalled:
	case <-time.After(time.Second):
		t.Fatal("expected OnQuit callback to fire")
	}
}
