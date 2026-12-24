package provider

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"
)

type evalTestRequest struct {
	Authorization string
	AccountID     string
	Originator    string
	UserAgent     string
	TimingHeader  string
	Path          string
	Body          map[string]any
	Model         string
	Effort        string
	MaxOut        int
	Audio         bool
	Prompt        string
}

type evalTestResponse struct {
	Status  int
	Headers map[string]string
	Body    string
}

type evalTestServer struct {
	*httptest.Server
	mu       sync.Mutex
	requests []evalTestRequest
}

func startEvalTestServer(t *testing.T, respond func(call int, req evalTestRequest) evalTestResponse) *evalTestServer {
	t.Helper()
	s := &evalTestServer{}
	s.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body map[string]any
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Errorf("decode request body: %v", err)
			http.Error(w, "bad json", http.StatusBadRequest)
			return
		}
		req := evalTestRequest{
			Authorization: r.Header.Get("Authorization"),
			AccountID:     r.Header.Get("ChatGPT-Account-ID"),
			Originator:    r.Header.Get("originator"),
			UserAgent:     r.Header.Get("User-Agent"),
			TimingHeader:  r.Header.Get("x-responsesapi-include-timing-metrics"),
			Path:          r.URL.Path,
			Body:          body,
			Model:         evalMapString(body, "model"),
			MaxOut:        evalMapInt(body, "max_output_tokens"),
		}
		if effort := evalMap(body["reasoning"]); effort != nil {
			req.Effort = evalMapString(effort, "effort")
		}
		if input, ok := body["input"].([]any); ok && len(input) > 0 {
			if msg, ok := input[0].(map[string]any); ok {
				if content, ok := msg["content"].([]any); ok {
					for _, part := range content {
						pm, _ := part.(map[string]any)
						switch evalMapString(pm, "type") {
						case "input_text":
							req.Prompt = evalMapString(pm, "text")
						case "input_audio":
							req.Audio = true
						}
					}
				}
			}
		}
		s.mu.Lock()
		s.requests = append(s.requests, req)
		call := len(s.requests)
		s.mu.Unlock()
		resp := respond(call, req)
		if resp.Status == 0 {
			resp.Status = http.StatusOK
		}
		for k, v := range resp.Headers {
			w.Header().Set(k, v)
		}
		if resp.Headers["Content-Type"] == "" {
			w.Header().Set("Content-Type", "text/event-stream")
		}
		w.WriteHeader(resp.Status)
		_, _ = w.Write([]byte(resp.Body))
	}))
	t.Cleanup(s.Close)
	return s
}

func (s *evalTestServer) Requests() []evalTestRequest {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]evalTestRequest{}, s.requests...)
}

func newEvalTestEvaluator(serverURL string) *CodexEvaluator {
	e := NewCodexEvaluatorWithEndpoint("eval-secret-token", "acct-eval-secret", serverURL)
	e.pace = 0
	e.probeTimeout = 3 * time.Second
	e.client.Timeout = 3 * time.Second
	return e
}

func evalSSEEventJSON(t *testing.T, event map[string]any) string {
	t.Helper()
	data, err := json.Marshal(event)
	if err != nil {
		t.Fatal(err)
	}
	return "data: " + string(data) + "\n\n"
}

func evalCompletedBody(t *testing.T, model, engineID, text string, inputTokens, outputTokens, reasoningTokens int) string {
	t.Helper()
	var b strings.Builder
	created := map[string]any{
		"type": "response.created",
		"response": map[string]any{
			"id":    "resp_test",
			"model": model,
		},
	}
	b.WriteString(evalSSEEventJSON(t, created))
	if engineID != "" {
		b.WriteString(evalSSEEventJSON(t, map[string]any{
			"type": "responsesapi.websocket_timing",
			"timing_metrics": map[string]any{
				"engine_ids": engineID,
			},
		}))
	}
	if text != "" {
		b.WriteString(evalSSEEventJSON(t, map[string]any{
			"type":  "response.output_text.delta",
			"delta": text,
		}))
	}
	completed := map[string]any{
		"type": "response.completed",
		"response": map[string]any{
			"id":    "resp_test",
			"model": model,
			"usage": map[string]any{
				"input_tokens":  inputTokens,
				"output_tokens": outputTokens,
				"total_tokens":  inputTokens + outputTokens,
				"output_tokens_details": map[string]any{
					"reasoning_tokens": reasoningTokens,
				},
			},
		},
	}
	b.WriteString(evalSSEEventJSON(t, completed))
	return b.String()
}

func evalCapabilityAnswer(prompt string) string {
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
	default:
		return "?"
	}
}

func evalHealthyHandler(t *testing.T) func(call int, req evalTestRequest) evalTestResponse {
	t.Helper()
	return func(call int, req evalTestRequest) evalTestResponse {
		if req.Audio {
			return evalTestResponse{
				Headers: map[string]string{
					"openai-model":                          "gpt-6.3-astra",
					"x-codex-safety-buffering-enabled":      "true",
					"x-codex-safety-buffering-faster-model": "gpt-6.3-astra",
				},
				Body: evalCompletedBody(t, "gpt-6.3-astra", "gpt63astra-codex-1", "ok", 30, 5, 0),
			}
		}
		if req.MaxOut == 1024 {
			answer := evalCapabilityAnswer(req.Prompt)
			return evalTestResponse{
				Headers: map[string]string{"openai-model": "gpt-6.3-astra"},
				Body:    evalCompletedBody(t, "gpt-6.3-astra", "gpt63astra-codex-1", answer, 20, 8, 4),
			}
		}
		return evalTestResponse{
			Headers: map[string]string{"openai-model": "gpt-6.3-astra"},
			Body:    evalCompletedBody(t, "gpt-6.3-astra", "gpt63astra-codex-1", "ok", 10, 2, 0),
		}
	}
}

func TestCodexEvalHealthyPathAndRequestShape(t *testing.T) {
	srv := startEvalTestServer(t, evalHealthyHandler(t))
	e := newEvalTestEvaluator(srv.URL)
	report, err := e.Evaluate(context.Background(), CodexEvalOptions{})
	if err != nil {
		t.Fatalf("Evaluate: %v", err)
	}
	if report.Verdict != codexEvalVerdictHealthy || report.Confidence != "high" {
		t.Fatalf("verdict=%s confidence=%s reasons=%v", report.Verdict, report.Confidence, report.Reasons)
	}
	if report.Requests != 7 || len(report.Probes) != 7 {
		t.Fatalf("requests=%d probes=%d", report.Requests, len(report.Probes))
	}
	if report.Usage.TotalTokens != 35+6*28 || report.Usage.InputTokens != 30+6*20 {
		t.Fatalf("usage=%+v", report.Usage)
	}
	if report.Capability == nil || report.Capability.Target.Valid != 6 || report.Capability.Target.Correct != 6 {
		t.Fatalf("capability=%+v", report.Capability)
	}
	if report.Capability.ControlRan || report.Capability.Control != nil {
		t.Fatalf("control should not run when target is all correct: %+v", report.Capability)
	}
	reasons := strings.Join(report.Reasons, ",")
	if !strings.Contains(reasons, "audio_passed") || !strings.Contains(reasons, "capability_all_correct") {
		t.Fatalf("reasons=%v", report.Reasons)
	}
	if strings.Contains(reasons, "route_unverified") || strings.Contains(reasons, "audio_unsupported") {
		t.Fatalf("unexpected reasons=%v", report.Reasons)
	}
	reqs := srv.Requests()
	if len(reqs) != 7 {
		t.Fatalf("server requests=%d", len(reqs))
	}
	for i, req := range reqs {
		if req.Path != EndpointCodexResponsesPath {
			t.Errorf("req %d path=%s", i, req.Path)
		}
		if req.Authorization != "Bearer eval-secret-token" || req.AccountID != "acct-eval-secret" {
			t.Errorf("req %d auth headers not set", i)
		}
		if req.Originator != "codex_cli_rs" || req.UserAgent != codexClientUA || req.TimingHeader != "true" {
			t.Errorf("req %d headers: %+v", i, req)
		}
	}
	if !reqs[0].Audio || reqs[0].MaxOut != 16 || reqs[0].Effort != codexEvalAudioEffort || reqs[0].Model != CodexEvalDefaultModel {
		t.Errorf("audio request=%+v", reqs[0])
	}
	for i := 1; i < len(reqs); i++ {
		if reqs[i].Audio || reqs[i].MaxOut != 1024 || reqs[i].Effort != CodexEvalCapabilityEffort {
			t.Errorf("capability request %d=%+v", i, reqs[i])
		}
	}
	data, err := json.Marshal(report)
	if err != nil {
		t.Fatal(err)
	}
	blob := string(data)
	for _, secret := range []string{"eval-secret-token", "acct-eval-secret"} {
		if strings.Contains(blob, secret) {
			t.Fatalf("report leaked %q", secret)
		}
	}
}

func TestCodexEvalAudioUnsupportedEarlyStop(t *testing.T) {
	srv := startEvalTestServer(t, func(call int, req evalTestRequest) evalTestResponse {
		if call != 1 || !req.Audio {
			t.Errorf("unexpected call %d audio=%v", call, req.Audio)
		}
		return evalTestResponse{
			Status:  http.StatusBadRequest,
			Headers: map[string]string{"Content-Type": "application/json"},
			Body:    `{"error":{"code":"invalid_value","message":"Audio input is not supported by this model.","param":"input[0].content[1]","type":"invalid_request_error"}}`,
		}
	})
	e := newEvalTestEvaluator(srv.URL)
	report, err := e.Evaluate(context.Background(), CodexEvalOptions{})
	if err != nil {
		t.Fatalf("Evaluate: %v", err)
	}
	if report.Verdict != codexEvalVerdictDegraded || report.Confidence != "medium" {
		t.Fatalf("verdict=%s confidence=%s reasons=%v", report.Verdict, report.Confidence, report.Reasons)
	}
	if report.Requests != 1 || len(srv.Requests()) != 1 {
		t.Fatalf("expected early stop after 1 request, got report=%d server=%d", report.Requests, len(srv.Requests()))
	}
	if report.Capability != nil {
		t.Fatalf("capability should be absent on early stop: %+v", report.Capability)
	}
	if report.Probes[0].Outcome != "unsupported" || report.Probes[0].ErrorCode != "invalid_value" {
		t.Fatalf("probe=%+v", report.Probes[0])
	}
	if !strings.Contains(strings.Join(report.Reasons, ","), "audio_unsupported") {
		t.Fatalf("reasons=%v", report.Reasons)
	}
}

func TestCodexEvalAudioUnsupportedViaSSEError(t *testing.T) {
	srv := startEvalTestServer(t, func(call int, req evalTestRequest) evalTestResponse {
		var b strings.Builder
		b.WriteString(evalSSEEventJSON(t, map[string]any{
			"type": "response.created",
			"response": map[string]any{
				"model": "gpt-6.3-astra",
			},
		}))
		b.WriteString(evalSSEEventJSON(t, map[string]any{
			"type": "response.failed",
			"response": map[string]any{
				"error": map[string]any{
					"code":    "invalid_value",
					"message": "Audio input is not available.",
				},
			},
		}))
		return evalTestResponse{Body: b.String()}
	})
	e := newEvalTestEvaluator(srv.URL)
	report, err := e.Evaluate(context.Background(), CodexEvalOptions{})
	if err != nil {
		t.Fatalf("Evaluate: %v", err)
	}
	if report.Verdict != codexEvalVerdictDegraded || report.Requests != 1 {
		t.Fatalf("verdict=%s requests=%d reasons=%v", report.Verdict, report.Requests, report.Reasons)
	}
	if report.Probes[0].Outcome != "unsupported" || report.Probes[0].StreamOutcome != "failed" {
		t.Fatalf("probe=%+v", report.Probes[0])
	}
}

func TestCodexEvalAudioTooShortFallsBackToQuickAndCapability(t *testing.T) {
	srv := startEvalTestServer(t, func(call int, req evalTestRequest) evalTestResponse {
		switch {
		case req.Audio:
			return evalTestResponse{
				Status:  http.StatusBadRequest,
				Headers: map[string]string{"Content-Type": "application/json"},
				Body:    `{"error":{"code":"invalid_value","message":"Audio input is too short."}}`,
			}
		case req.MaxOut == 1024:
			return evalTestResponse{
				Headers: map[string]string{"openai-model": "gpt-6.3-astra"},
				Body:    evalCompletedBody(t, "gpt-6.3-astra", "gpt63astra-codex", evalCapabilityAnswer(req.Prompt), 12, 3, 1),
			}
		default:
			return evalTestResponse{
				Headers: map[string]string{"openai-model": "gpt-6.3-astra"},
				Body:    evalCompletedBody(t, "gpt-6.3-astra", "gpt63astra-codex", "ok", 8, 1, 0),
			}
		}
	})
	e := newEvalTestEvaluator(srv.URL)
	report, err := e.Evaluate(context.Background(), CodexEvalOptions{})
	if err != nil {
		t.Fatalf("Evaluate: %v", err)
	}
	if report.Verdict != codexEvalVerdictHealthy || report.Requests != 8 {
		t.Fatalf("verdict=%s requests=%d reasons=%v", report.Verdict, report.Requests, report.Reasons)
	}
	if report.Probes[0].Name != "audio" || report.Probes[0].Outcome != "inconclusive" {
		t.Fatalf("audio probe=%+v", report.Probes[0])
	}
	if report.Probes[1].Name != "quick" || report.Probes[1].Outcome != "pass" {
		t.Fatalf("quick probe=%+v", report.Probes[1])
	}
	reasons := strings.Join(report.Reasons, ",")
	if !strings.Contains(reasons, "audio_inconclusive") || !strings.Contains(reasons, "quick_passed") {
		t.Fatalf("reasons=%v", report.Reasons)
	}
}

func TestCodexEvalCapacityErrorIsFlaggedSeparately(t *testing.T) {
	srv := startEvalTestServer(t, func(call int, req evalTestRequest) evalTestResponse {
		return evalTestResponse{
			Status:  http.StatusBadRequest,
			Headers: map[string]string{"Content-Type": "application/json"},
			Body:    `{"error":{"code":"server_is_overloaded","message":"Selected model is at capacity. Please try a different model."}}`,
		}
	})
	e := newEvalTestEvaluator(srv.URL)
	report, err := e.Evaluate(context.Background(), CodexEvalOptions{})
	if err != nil {
		t.Fatalf("Evaluate: %v", err)
	}
	if report.Verdict != codexEvalVerdictSuspicious || !report.CapacityFlagged {
		t.Fatalf("verdict=%s capacity=%v reasons=%v", report.Verdict, report.CapacityFlagged, report.Reasons)
	}
	if report.Requests != 1 || report.Probes[0].Outcome != "capacity" {
		t.Fatalf("requests=%d probe=%+v", report.Requests, report.Probes[0])
	}
	if !strings.Contains(strings.Join(report.Reasons, ","), "capacity_flagged") {
		t.Fatalf("reasons=%v", report.Reasons)
	}
}

func TestCodexEvalEngineLunaIsDegraded(t *testing.T) {
	srv := startEvalTestServer(t, func(call int, req evalTestRequest) evalTestResponse {
		if req.Audio {
			return evalTestResponse{
				Headers: map[string]string{"openai-model": "gpt-6.3-astra"},
				Body:    evalCompletedBody(t, "gpt-6.3-astra", "gpt56lun-codex-1", "ok", 30, 5, 0),
			}
		}
		return evalTestResponse{
			Headers: map[string]string{"openai-model": "gpt-6.3-astra"},
			Body:    evalCompletedBody(t, "gpt-6.3-astra", "gpt56lun-codex-1", evalCapabilityAnswer(req.Prompt), 20, 4, 2),
		}
	})
	e := newEvalTestEvaluator(srv.URL)
	report, err := e.Evaluate(context.Background(), CodexEvalOptions{})
	if err != nil {
		t.Fatalf("Evaluate: %v", err)
	}
	if report.Verdict != codexEvalVerdictDegraded || report.Confidence != "high" {
		t.Fatalf("verdict=%s confidence=%s reasons=%v", report.Verdict, report.Confidence, report.Reasons)
	}
	if !strings.Contains(strings.Join(report.Reasons, ","), "route_engine_luna") {
		t.Fatalf("reasons=%v", report.Reasons)
	}
	if report.Probes[0].EngineIDs[0] != "gpt56lun-codex-1" {
		t.Fatalf("engine ids=%v", report.Probes[0].EngineIDs)
	}
}

func TestCodexEvalCapabilityDifferential(t *testing.T) {
	wrongPrompts := func(prompt string) string {
		if strings.Contains(prompt, "水箱") {
			return "99"
		}
		if strings.Contains(prompt, "说谎") {
			return "A"
		}
		return evalCapabilityAnswer(prompt)
	}
	cases := []struct {
		name        string
		targetFn    func(string) string
		controlFn   func(string) string
		wantVerdict string
		wantReason  string
		wantSame    []string
	}{
		{
			name:        "two_same_wrong_is_degraded",
			targetFn:    wrongPrompts,
			controlFn:   wrongPrompts,
			wantVerdict: codexEvalVerdictDegraded,
			wantReason:  "capability_same_wrong",
			wantSame:    []string{"tank", "logic"},
		},
		{
			name: "one_same_wrong_is_suspicious",
			targetFn: func(p string) string {
				if strings.Contains(p, "水箱") {
					return "99"
				}
				return evalCapabilityAnswer(p)
			},
			controlFn: func(p string) string {
				if strings.Contains(p, "水箱") {
					return "99"
				}
				return evalCapabilityAnswer(p)
			},
			wantVerdict: codexEvalVerdictSuspicious,
			wantReason:  "capability_single_same_wrong",
			wantSame:    []string{"tank"},
		},
		{
			name: "target_wrong_control_ok_is_suspicious",
			targetFn: func(p string) string {
				if strings.Contains(p, "水箱") {
					return "99"
				}
				return evalCapabilityAnswer(p)
			},
			controlFn:   evalCapabilityAnswer,
			wantVerdict: codexEvalVerdictSuspicious,
			wantReason:  "capability_wrong",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			srv := startEvalTestServer(t, func(call int, req evalTestRequest) evalTestResponse {
				if req.Audio {
					return evalTestResponse{
						Headers: map[string]string{"openai-model": "gpt-6.3-astra"},
						Body:    evalCompletedBody(t, "gpt-6.3-astra", "gpt63astra-codex", "ok", 20, 2, 0),
					}
				}
				model := req.Model
				var answer string
				if model == CodexEvalControlModel {
					answer = tc.controlFn(req.Prompt)
				} else {
					answer = tc.targetFn(req.Prompt)
				}
				return evalTestResponse{
					Headers: map[string]string{"openai-model": model},
					Body:    evalCompletedBody(t, model, "", answer, 10, 4, 2),
				}
			})
			e := newEvalTestEvaluator(srv.URL)
			report, err := e.Evaluate(context.Background(), CodexEvalOptions{})
			if err != nil {
				t.Fatalf("Evaluate: %v", err)
			}
			if report.Verdict != tc.wantVerdict {
				t.Fatalf("verdict=%s confidence=%s reasons=%v", report.Verdict, report.Confidence, report.Reasons)
			}
			if !strings.Contains(strings.Join(report.Reasons, ","), tc.wantReason) {
				t.Fatalf("reasons=%v", report.Reasons)
			}
			if report.Capability == nil || !report.Capability.ControlRan || report.Capability.Control == nil {
				t.Fatalf("control not run: %+v", report.Capability)
			}
			if strings.Join(report.Capability.SameWrong, ",") != strings.Join(tc.wantSame, ",") {
				t.Fatalf("same wrong=%v want %v", report.Capability.SameWrong, tc.wantSame)
			}
			for _, req := range srv.Requests() {
				if req.MaxOut == 1024 && req.Effort != CodexEvalCapabilityEffort {
					t.Fatalf("capability effort=%s", req.Effort)
				}
			}
		})
	}
}

func TestCodexEvalCapability429RetriesOnce(t *testing.T) {
	capCalls := 0
	srv := startEvalTestServer(t, func(call int, req evalTestRequest) evalTestResponse {
		if req.Audio {
			return evalTestResponse{
				Headers: map[string]string{"openai-model": "gpt-6.3-astra"},
				Body:    evalCompletedBody(t, "gpt-6.3-astra", "gpt63astra-codex", "ok", 10, 2, 0),
			}
		}
		capCalls++
		if capCalls == 2 {
			return evalTestResponse{
				Status:  http.StatusTooManyRequests,
				Headers: map[string]string{"Content-Type": "application/json", "Retry-After": "1"},
				Body:    `{"error":{"code":"rate_limit_exceeded","message":"too many requests"}}`,
			}
		}
		return evalTestResponse{
			Headers: map[string]string{"openai-model": "gpt-6.3-astra"},
			Body:    evalCompletedBody(t, "gpt-6.3-astra", "", evalCapabilityAnswer(req.Prompt), 10, 4, 2),
		}
	})
	e := newEvalTestEvaluator(srv.URL)
	var waited time.Duration
	e.sleep = func(ctx context.Context, d time.Duration) error {
		waited = d
		return nil
	}
	report, err := e.Evaluate(context.Background(), CodexEvalOptions{})
	if err != nil {
		t.Fatalf("Evaluate: %v", err)
	}
	if report.Verdict != codexEvalVerdictHealthy || report.Requests != 8 {
		t.Fatalf("verdict=%s requests=%d reasons=%v", report.Verdict, report.Requests, report.Reasons)
	}
	if waited != time.Second {
		t.Fatalf("waited=%v want 1s", waited)
	}
	if capCalls != 7 || len(srv.Requests()) != 8 {
		t.Fatalf("capCalls=%d serverRequests=%d", capCalls, len(srv.Requests()))
	}
}

func TestCodexEvalDeepPersistentRejectedIsSuspiciousOnly(t *testing.T) {
	srv := startEvalTestServer(t, func(call int, req evalTestRequest) evalTestResponse {
		if req.Audio {
			return evalTestResponse{
				Headers: map[string]string{"openai-model": "gpt-6.3-astra"},
				Body:    evalCompletedBody(t, "gpt-6.3-astra", "gpt63astra-codex", "ok", 20, 2, 0),
			}
		}
		if req.Effort == codexEvalPersistentEffort {
			return evalTestResponse{
				Status:  http.StatusBadRequest,
				Headers: map[string]string{"Content-Type": "application/json"},
				Body:    `{"error":{"code":"unsupported_value","message":"Unsupported value: 'disabled' is not supported with the 'gpt-6.3-astra' model. Supported values are: 'none', 'low', 'medium', 'high', 'xhigh', and 'max'."}}`,
			}
		}
		answer := evalCapabilityAnswer(req.Prompt)
		return evalTestResponse{
			Headers: map[string]string{"openai-model": req.Model},
			Body:    evalCompletedBody(t, req.Model, "", answer, 10, 4, 2),
		}
	})
	e := newEvalTestEvaluator(srv.URL)
	report, err := e.Evaluate(context.Background(), CodexEvalOptions{Deep: true})
	if err != nil {
		t.Fatalf("Evaluate: %v", err)
	}
	if report.Verdict != codexEvalVerdictSuspicious {
		t.Fatalf("verdict=%s confidence=%s reasons=%v", report.Verdict, report.Confidence, report.Reasons)
	}
	if report.Capability == nil || !report.Capability.ControlRan {
		t.Fatalf("deep should run control: %+v", report.Capability)
	}
	if !strings.Contains(strings.Join(report.Reasons, ","), "persistent_rejected") {
		t.Fatalf("reasons=%v", report.Reasons)
	}
	if report.Requests != 14 {
		t.Fatalf("requests=%d", report.Requests)
	}
	seenPersistent := false
	seenControl := false
	for _, req := range srv.Requests() {
		if req.Effort == codexEvalPersistentEffort {
			seenPersistent = true
		}
		if req.Model == CodexEvalControlModel && req.MaxOut == 1024 {
			seenControl = true
		}
	}
	if !seenPersistent || !seenControl {
		t.Fatalf("missing deep probes persistent=%v control=%v", seenPersistent, seenControl)
	}
}

func TestCodexEvalFatalErrorsStop(t *testing.T) {
	cases := []struct {
		name        string
		status      int
		contentType string
		body        string
		wantReason  string
	}{
		{name: "unauthorized", status: http.StatusUnauthorized, contentType: "application/json", body: `{"error":{"code":"invalid_api_key","message":"bad token"}}`, wantReason: "auth_failed"},
		{name: "rate_limit", status: http.StatusTooManyRequests, contentType: "application/json", body: `{"error":{"code":"rate_limit_exceeded","message":"slow down"}}`, wantReason: "rate_limited"},
		{name: "usage_limit", status: http.StatusTooManyRequests, contentType: "application/json", body: `{"error":{"type":"usage_limit_reached","message":"The usage limit has been reached"}}`, wantReason: "usage_limit"},
		{name: "html_blocked", status: http.StatusOK, contentType: "text/html", body: `<html>blocked</html>`, wantReason: "blocked"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			srv := startEvalTestServer(t, func(call int, req evalTestRequest) evalTestResponse {
				if call != 1 {
					t.Errorf("unexpected extra call %d", call)
				}
				return evalTestResponse{
					Status:  tc.status,
					Headers: map[string]string{"Content-Type": tc.contentType},
					Body:    tc.body,
				}
			})
			e := newEvalTestEvaluator(srv.URL)
			report, err := e.Evaluate(context.Background(), CodexEvalOptions{})
			if err != nil {
				t.Fatalf("Evaluate: %v", err)
			}
			if report.Verdict != codexEvalVerdictInconclusive || report.Requests != 1 {
				t.Fatalf("verdict=%s requests=%d reasons=%v", report.Verdict, report.Requests, report.Reasons)
			}
			if !strings.Contains(strings.Join(report.Reasons, ","), tc.wantReason) {
				t.Fatalf("reasons=%v want %s", report.Reasons, tc.wantReason)
			}
		})
	}
}

func TestCodexEvalStreamTerminalStates(t *testing.T) {
	t.Run("failed_capacity", func(t *testing.T) {
		srv := startEvalTestServer(t, func(call int, req evalTestRequest) evalTestResponse {
			var b strings.Builder
			b.WriteString(evalSSEEventJSON(t, map[string]any{"type": "response.created", "response": map[string]any{"model": "gpt-6.3-astra"}}))
			b.WriteString(evalSSEEventJSON(t, map[string]any{
				"type": "response.failed",
				"response": map[string]any{
					"error": map[string]any{"code": "server_is_overloaded", "message": "Selected model is at capacity."},
				},
			}))
			return evalTestResponse{Body: b.String()}
		})
		e := newEvalTestEvaluator(srv.URL)
		run := e.doProbe(context.Background(), CodexEvalDefaultModel, "low", "hi", 16, false)
		if run.completed || !run.failed || run.streamOutcome != "failed" {
			t.Fatalf("run=%+v", run)
		}
		if !isEvalCapacityError(run.apiErr) {
			t.Fatalf("apiErr=%+v", run.apiErr)
		}
	})
	t.Run("incomplete", func(t *testing.T) {
		srv := startEvalTestServer(t, func(call int, req evalTestRequest) evalTestResponse {
			var b strings.Builder
			b.WriteString(evalSSEEventJSON(t, map[string]any{"type": "response.created", "response": map[string]any{"model": "gpt-6.3-astra"}}))
			b.WriteString(evalSSEEventJSON(t, map[string]any{
				"type": "response.incomplete",
				"response": map[string]any{
					"incomplete_details": map[string]any{"reason": "max_output_tokens"},
				},
			}))
			return evalTestResponse{Body: b.String()}
		})
		e := newEvalTestEvaluator(srv.URL)
		run := e.doProbe(context.Background(), CodexEvalDefaultModel, "low", "hi", 16, false)
		if run.completed || !run.incomplete || run.streamOutcome != "incomplete" || run.apiErr == nil || run.apiErr.Code != "response_incomplete" {
			t.Fatalf("run=%+v apiErr=%+v", run, run.apiErr)
		}
	})
	t.Run("eof_without_terminal", func(t *testing.T) {
		srv := startEvalTestServer(t, func(call int, req evalTestRequest) evalTestResponse {
			var b strings.Builder
			b.WriteString(evalSSEEventJSON(t, map[string]any{"type": "response.created", "response": map[string]any{"model": "gpt-6.3-astra"}}))
			b.WriteString(evalSSEEventJSON(t, map[string]any{"type": "response.output_text.delta", "delta": "ok"}))
			return evalTestResponse{Body: b.String()}
		})
		e := newEvalTestEvaluator(srv.URL)
		run := e.doProbe(context.Background(), CodexEvalDefaultModel, "low", "hi", 16, false)
		if run.completed || !run.incomplete || run.streamOutcome != "incomplete" || run.apiErr == nil || run.apiErr.Code != "stream_incomplete" {
			t.Fatalf("run=%+v apiErr=%+v", run, run.apiErr)
		}
	})
}

func TestCodexEvalScoringAndClassification(t *testing.T) {
	if !scoreCodexEvalAnswer(evalKindInt, "100283", "100,283") || scoreCodexEvalAnswer(evalKindInt, "100283", "100282") {
		t.Fatal("int scoring failed")
	}
	if !scoreCodexEvalAnswer(evalKindDecimal, "0.05", "答案：.05 美元") ||
		!scoreCodexEvalAnswer(evalKindDecimal, "0.05", "5美分") ||
		scoreCodexEvalAnswer(evalKindDecimal, "0.05", "0.5") {
		t.Fatal("decimal scoring failed")
	}
	if !scoreCodexEvalAnswer(evalKindLetter, "B", "答案：B") || scoreCodexEvalAnswer(evalKindLetter, "B", "A") {
		t.Fatal("letter scoring failed")
	}
	if !scoreCodexEvalAnswer(evalKindWords, "10", "one two three four five six seven eight nine moon") ||
		scoreCodexEvalAnswer(evalKindWords, "10", "too few words") {
		t.Fatal("word scoring failed")
	}

	unsupported := &evalAPIError{Source: "http", Status: 400, Code: "invalid_value", Message: "Audio input is not supported by this model."}
	if !isEvalAudioUnsupported(unsupported) {
		t.Fatal("expected audio unsupported")
	}
	if isEvalAudioUnsupported(&evalAPIError{Source: "http", Status: 400, Code: "invalid_value", Message: "Audio input is too short."}) {
		t.Fatal("too-short audio must not be unsupported")
	}
	if !isEvalCapacityError(&evalAPIError{Source: "http", Status: 400, Code: "server_is_overloaded"}) ||
		isEvalCapacityError(&evalAPIError{Source: "http", Status: 503, Code: "upstream_unavailable"}) {
		t.Fatal("capacity classification failed")
	}
	if !isEvalPersistentRejected(&evalAPIError{Source: "http", Status: 400, Code: "unsupported_value", Message: "Unsupported value: 'disabled' is not supported with the 'gpt-6.3-astra' model."}) {
		t.Fatal("persistent rejection not detected")
	}
	if normalizeEvalEngineID("gpt56lun-codex-1") != "gpt56lun" || !isEvalLunaSlug(normalizeEvalEngineID("gpt56lun-codex-1")) {
		t.Fatal("engine normalization failed")
	}
	if !evalSlugsMatch(normalizeEvalSlug("gpt-5.6-luna"), normalizeEvalEngineID("gpt56lun-codex")) {
		t.Fatal("luna alias should match itself")
	}
	if !supportsAudioModel("gpt-6.3-astra") || supportsAudioModel("gpt-6.2-astra") || supportsAudioModel("gpt-6.3-sol") {
		t.Fatal("audio model gate failed")
	}

	dataURL := codexEvalAudioDataURL()
	if !strings.HasPrefix(dataURL, "data:audio/wav;base64,") {
		t.Fatal("bad audio data URL")
	}
	raw, err := base64.StdEncoding.DecodeString(strings.TrimPrefix(dataURL, "data:audio/wav;base64,"))
	if err != nil || len(raw) < 44 || string(raw[:4]) != "RIFF" || string(raw[8:12]) != "WAVE" {
		t.Fatalf("bad wav: err=%v len=%d", err, len(raw))
	}
}

func TestCodexEvalValidationAndTimeout(t *testing.T) {
	if _, err := NewCodexEvaluatorWithEndpoint("", "acct", "").Evaluate(context.Background(), CodexEvalOptions{}); err == nil {
		t.Fatal("expected missing auth error")
	}
	e := newEvalTestEvaluator("http://127.0.0.1:1")
	if _, err := e.Evaluate(context.Background(), CodexEvalOptions{Model: "bad model"}); err == nil {
		t.Fatal("expected invalid model error")
	}
	srv := startEvalTestServer(t, func(call int, req evalTestRequest) evalTestResponse {
		time.Sleep(150 * time.Millisecond)
		return evalTestResponse{Body: evalCompletedBody(t, "gpt-6.3-astra", "", "ok", 1, 1, 0)}
	})
	e = newEvalTestEvaluator(srv.URL)
	e.probeTimeout = 30 * time.Millisecond
	report, err := e.Evaluate(context.Background(), CodexEvalOptions{})
	if err != nil {
		t.Fatalf("Evaluate: %v", err)
	}
	if report.Verdict != codexEvalVerdictInconclusive || report.Requests != 1 {
		t.Fatalf("verdict=%s requests=%d reasons=%v", report.Verdict, report.Requests, report.Reasons)
	}
	if !strings.Contains(strings.Join(report.Reasons, ","), "timeout") && !strings.Contains(strings.Join(report.Reasons, ","), "network_error") {
		t.Fatalf("reasons=%v", report.Reasons)
	}
}
