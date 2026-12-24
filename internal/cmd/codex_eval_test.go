package cmd

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/emmmdty/token-usage/internal/config"
	"github.com/emmmdty/token-usage/internal/display"
	"github.com/emmmdty/token-usage/internal/provider"
)

func setupCodexEvalTest(t *testing.T, serverURL string, authRaw []byte) {
	t.Helper()
	isolateHome(t)
	home, _ := os.UserHomeDir()
	authPath := filepath.Join(home, ".codex", "auth.json")
	if err := os.MkdirAll(filepath.Dir(authPath), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(authPath, authRaw, 0600); err != nil {
		t.Fatal(err)
	}
	cfg := config.DefaultTestConfig()
	cx := cfg.Providers["codex"]
	cx.Endpoint = serverURL
	cfg.Providers["codex"] = cx
	cfgPath := filepath.Join(t.TempDir(), "config.yaml")
	if err := config.SaveConfig(cfg, cfgPath); err != nil {
		t.Fatal(err)
	}
	origGet := getConfigPath
	getConfigPath = func() (string, error) { return cfgPath, nil }
	origOut, origJSON, origModel, origDeep, origYes := outputFile, jsonOutput, codexEvalModel, codexEvalDeep, codexEvalYes
	origTTY := stdinIsTerminal
	stdinIsTerminal = func() bool { return false }
	t.Cleanup(func() {
		getConfigPath = origGet
		outputFile, jsonOutput, codexEvalModel, codexEvalDeep, codexEvalYes = origOut, origJSON, origModel, origDeep, origYes
		stdinIsTerminal = origTTY
	})
	outputFile = ""
	jsonOutput = false
	codexEvalModel = ""
	codexEvalDeep = false
	codexEvalYes = false
}

func codexEvalTestSSE(events ...string) string {
	var b strings.Builder
	for _, ev := range events {
		b.WriteString("data: ")
		b.WriteString(ev)
		b.WriteString("\n\n")
	}
	return b.String()
}

func codexEvalAnswerFromPrompt(prompt string) string {
	switch {
	case strings.Contains(prompt, "347"):
		return "100283"
	case strings.Contains(prompt, "水箱"):
		return "15"
	case strings.Contains(prompt, "说谎"):
		return "B"
	case strings.Contains(prompt, "17+25"):
		return "498"
	case strings.Contains(prompt, "ten words"):
		return "one two three four five six seven eight nine moon"
	case strings.Contains(prompt, "球拍"):
		return "0.05"
	}
	return "?"
}

func codexEvalFakeServer(t *testing.T) *httptest.Server {
	t.Helper()
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != provider.EndpointCodexResponsesPath {
			t.Errorf("unexpected path %s", r.URL.Path)
			http.NotFound(w, r)
			return
		}
		if !strings.HasPrefix(r.Header.Get("Authorization"), "Bearer ") {
			t.Errorf("missing bearer auth")
		}
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		model, _ := body["model"].(string)
		audio := false
		prompt := ""
		if input, ok := body["input"].([]any); ok && len(input) > 0 {
			if msg, ok := input[0].(map[string]any); ok {
				if content, ok := msg["content"].([]any); ok {
					for _, part := range content {
						pm, _ := part.(map[string]any)
						if pm["type"] == "input_audio" {
							audio = true
						}
						if pm["type"] == "input_text" {
							prompt, _ = pm["text"].(string)
						}
					}
				}
			}
		}
		if audio {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusBadRequest)
			fmt.Fprint(w, `{"error":{"code":"invalid_value","message":"Audio input is not supported by this model."}}`)
			return
		}
		text := "ok"
		maxOut := 0
		if v, ok := body["max_output_tokens"].(float64); ok {
			maxOut = int(v)
		}
		if maxOut == 1024 {
			text = codexEvalAnswerFromPrompt(prompt)
		}
		w.Header().Set("Content-Type", "text/event-stream")
		w.Header().Set("openai-model", model)
		fmt.Fprint(w, codexEvalTestSSE(
			fmt.Sprintf(`{"type":"response.created","response":{"model":%q}}`, model),
			fmt.Sprintf(`{"type":"response.output_text.delta","delta":%q}`, text),
			fmt.Sprintf(`{"type":"response.completed","response":{"model":%q,"usage":{"input_tokens":10,"output_tokens":2,"total_tokens":12}}}`, model),
		))
	}))
}

func TestCodexEvalCommandJSONSuccessAndMasking(t *testing.T) {
	server := codexEvalFakeServer(t)
	defer server.Close()
	authRaw := cmdTestAuth(t, "0b8r40a@example.com", "acct-secret-id", "refresh-secret")
	setupCodexEvalTest(t, server.URL, authRaw)
	outPath := filepath.Join(t.TempDir(), "eval.json")
	outputFile = outPath
	jsonOutput = true
	codexEvalYes = true
	home, _ := os.UserHomeDir()
	authBefore, _ := os.ReadFile(filepath.Join(home, ".codex", "auth.json"))

	if err := codexEvalCmd.RunE(codexEvalCmd, nil); err != nil {
		t.Fatalf("RunE: %v", err)
	}
	authAfter, _ := os.ReadFile(filepath.Join(home, ".codex", "auth.json"))
	if string(authBefore) != string(authAfter) {
		t.Fatal("eval modified active auth.json")
	}
	data, err := os.ReadFile(outPath)
	if err != nil {
		t.Fatal(err)
	}
	text := string(data)
	for _, secret := range []string{"refresh-secret", "acct-secret-id", "0b8r40a@example.com"} {
		if strings.Contains(text, secret) {
			t.Fatalf("eval output leaked %q: %s", secret, text)
		}
	}
	var report provider.CodexEvalReport
	if err := json.Unmarshal(data, &report); err != nil {
		t.Fatalf("decode report: %v\n%s", err, text)
	}
	if report.Verdict != "degraded" || report.Account != display.MaskAccount("0b8r40a@example.com") {
		t.Fatalf("report=%+v", report)
	}
	if report.Requests != 1 {
		t.Fatalf("requests=%d", report.Requests)
	}
}

func TestCodexEvalCommandRequiresYesAndValidOAuth(t *testing.T) {
	calls := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		http.Error(w, "should not be called", http.StatusInternalServerError)
	}))
	defer server.Close()

	t.Run("non_interactive_requires_yes", func(t *testing.T) {
		calls = 0
		setupCodexEvalTest(t, server.URL, cmdTestAuth(t, "a@example.com", "acct", "refresh"))
		codexEvalYes = false
		if err := codexEvalCmd.RunE(codexEvalCmd, nil); err == nil {
			t.Fatal("expected error without --yes")
		}
		if calls != 0 {
			t.Fatalf("server called %d times", calls)
		}
	})
	t.Run("expired_token_zero_requests", func(t *testing.T) {
		calls = 0
		setupCodexEvalTest(t, server.URL, cmdTestAuthAt(t, "a@example.com", "acct", "refresh", time.Now().Add(-time.Hour)))
		codexEvalYes = true
		if err := codexEvalCmd.RunE(codexEvalCmd, nil); err == nil {
			t.Fatal("expected expired token error")
		}
		if calls != 0 {
			t.Fatalf("server called %d times", calls)
		}
	})
	t.Run("missing_refresh_rejected", func(t *testing.T) {
		calls = 0
		raw := cmdTestAuth(t, "a@example.com", "acct", "")
		setupCodexEvalTest(t, server.URL, raw)
		codexEvalYes = true
		if err := codexEvalCmd.RunE(codexEvalCmd, nil); err == nil {
			t.Fatal("expected oauth error")
		}
		if calls != 0 {
			t.Fatalf("server called %d times", calls)
		}
	})
}

func TestCodexEvalSanitizeAndRender(t *testing.T) {
	report := &provider.CodexEvalReport{
		Account:    "bad\x1b[31m",
		Model:      "gpt-6.3-astra\n",
		Effort:     "medium",
		Verdict:    "degraded",
		Confidence: "medium",
		Reasons:    []string{"audio_unsupported"},
		Probes: []provider.CodexEvalProbe{{
			Name:         "audio",
			Model:        "gpt-6.3-astra",
			Outcome:      "unsupported",
			ErrorMessage: "bad\x1b[2J\x1b[H",
		}},
	}
	sanitizeCodexEvalReport(report)
	rendered := renderCodexEvalReport(report)
	if strings.ContainsAny(rendered, "\x1b") {
		t.Fatalf("render kept control chars: %q", rendered)
	}
	if !strings.Contains(rendered, "audio input was rejected") && !strings.Contains(rendered, "音频") {
		// localized reason label should appear rather than the raw code
		t.Fatalf("render missing reason: %s", rendered)
	}
}
