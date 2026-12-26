package cmd

import (
	"bufio"
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/emmmdty/token-usage/internal/config"
	"github.com/emmmdty/token-usage/internal/models"
)

func TestGUIQuotaCachedAndStreamAndPreferences(t *testing.T) {
	_, h, cfgPath := newGUITestServer(t)

	// 1. Cached endpoint on fresh home is read-only and returns cached=false.
	rr := guiDo(t, h, http.MethodGet, "/api/v1/quota/cached", "")
	if rr.Code != http.StatusOK {
		t.Fatalf("GET /quota/cached status=%d body=%s", rr.Code, rr.Body.String())
	}
	var cachedResp guiQuotaResponse
	guiDecode(t, rr, &cachedResp)
	if cachedResp.Cached || len(cachedResp.Accounts) != 0 {
		t.Fatalf("expected uncached empty response, got %+v", cachedResp)
	}

	// 2. Save a custom provider pointing to mock server + seed a snapshot.
	srv := newMockOpenAICompat(t)
	cfg := config.DefaultTestConfig()
	cfg.Custom["myai"] = config.CustomProvider{
		QueryType:   "openai-compatible",
		BaseURL:     srv.URL,
		DisplayName: "MyAI",
		Enabled:     true,
		Accounts:    map[string]config.Account{},
	}
	if err := config.SaveConfig(cfg, cfgPath); err != nil {
		t.Fatal(err)
	}
	// Store API key via add-key or directly via auth.
	rrAdd := guiAddKey(t, h, `{"provider_id":"myai","account":"main","api_key":"sk-good-1234567890"}`)
	if rrAdd.Code != http.StatusOK {
		t.Fatalf("add-key status=%d body=%s", rrAdd.Code, rrAdd.Body.String())
	}

	// Seed a cached snapshot so /quota/stream emits snapshot -> item -> done.
	saveOverviewSnapshot([]accountResult{
		{
			Provider:        "myai",
			ProviderDisplay: "MyAI",
			ProviderShort:   "MyAI",
			Mode:            string(providerModeTokenPlan),
			Account:         "main",
			AccountDisplay:  "main",
			Name:            "MyAI",
			Usage: &models.Usage{
				Monthly: makeQuotaWindow("ok", 50, time.Now().Add(24*time.Hour)),
			},
		},
	}, false)

	// 3. Test /quota/cached returns seeded snapshot.
	rrCached := guiDo(t, h, http.MethodGet, "/api/v1/quota/cached", "")
	if rrCached.Code != http.StatusOK {
		t.Fatalf("GET /quota/cached status=%d", rrCached.Code)
	}
	guiDecode(t, rrCached, &cachedResp)
	if !cachedResp.Cached || len(cachedResp.Accounts) != 1 || cachedResp.Accounts[0].Provider != "myai" {
		t.Fatalf("unexpected cached response: %+v", cachedResp)
	}

	// 4. Test /quota/stream emits NDJSON frames: snapshot, item, done.
	rrStream := guiDo(t, h, http.MethodGet, "/api/v1/quota/stream", "")
	if rrStream.Code != http.StatusOK {
		t.Fatalf("GET /quota/stream status=%d body=%s", rrStream.Code, rrStream.Body.String())
	}
	if ct := rrStream.Header().Get("Content-Type"); !strings.HasPrefix(ct, "application/x-ndjson") {
		t.Fatalf("unexpected stream Content-Type: %q", ct)
	}
	var types []string
	scanner := bufio.NewScanner(strings.NewReader(rrStream.Body.String()))
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" {
			continue
		}
		var ev guiStreamEvent
		if err := json.Unmarshal([]byte(line), &ev); err != nil {
			t.Fatalf("decode stream event %q: %v", line, err)
		}
		types = append(types, ev.Type)
	}
	joined := strings.Join(types, ",")
	if !strings.Contains(joined, "snapshot") || !strings.Contains(joined, "item") || !strings.HasSuffix(joined, "done") {
		t.Fatalf("expected snapshot -> item -> done stream sequence, got: %s", joined)
	}

	// 5. Test pin & hide preferences endpoint.
	rrPin := guiDo(t, h, http.MethodPost, "/api/v1/actions/preferences/accounts", `{"provider":"myai","account":"main","pinned":true}`)
	if rrPin.Code != http.StatusOK {
		t.Fatalf("POST /preferences/accounts pin status=%d body=%s", rrPin.Code, rrPin.Body.String())
	}
	var prefResp struct {
		OK             bool     `json:"ok"`
		PinnedAccounts []string `json:"pinned_accounts"`
		HiddenAccounts []string `json:"hidden_accounts"`
	}
	guiDecode(t, rrPin, &prefResp)
	if !prefResp.OK || len(prefResp.PinnedAccounts) != 1 || prefResp.PinnedAccounts[0] != "myai/main" {
		t.Fatalf("unexpected pin response: %+v", prefResp)
	}

	// Hiding auto-unpins.
	rrHide := guiDo(t, h, http.MethodPost, "/api/v1/actions/preferences/accounts", `{"provider":"myai","account":"main","hidden":true}`)
	if rrHide.Code != http.StatusOK {
		t.Fatalf("POST /preferences/accounts hide status=%d body=%s", rrHide.Code, rrHide.Body.String())
	}
	guiDecode(t, rrHide, &prefResp)
	if len(prefResp.PinnedAccounts) != 0 || len(prefResp.HiddenAccounts) != 1 || prefResp.HiddenAccounts[0] != "myai/main" {
		t.Fatalf("expected hide to auto-unpin, got %+v", prefResp)
	}
}
