package provider

import (
	"bufio"
	"bytes"
	"context"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/emmmdty/token-usage/internal/i18n"
)

const (
	// CodexEvalDefaultModel is the flagship model used by the light probes.
	CodexEvalDefaultModel = "gpt-6.3-astra"
	// CodexEvalControlModel is the known degraded-pool model used for
	// capability differential checks.
	CodexEvalControlModel = "gpt-5.6-luna"
	// CodexEvalCapabilityEffort uses the same public effort for target and
	// control models so the differential is not confounded by parameters.
	CodexEvalCapabilityEffort = "medium"

	codexEvalAudioEffort      = "low"
	codexEvalQuickEffort      = "low"
	codexEvalPersistentEffort = "disabled"

	codexEvalPace          = 2 * time.Second
	codexEvalProbeTimeout  = 90 * time.Second
	codexEvalMaxBody       = 2 << 20
	codexEvalMaxLine       = 1 << 20
	codexEvalMaxErrorRune  = 200
	codexEvalMaxAnswerRune = 160
	codexEvalMaxEngineIDs  = 8
	codexEvalMaxEvents     = 4096

	codexEvalVerdictHealthy      = "healthy"
	codexEvalVerdictSuspicious   = "suspicious"
	codexEvalVerdictDegraded     = "degraded"
	codexEvalVerdictInconclusive = "inconclusive"
)

// CodexEvalOptions controls the default light evaluation or the optional
// deep confirmation pass.
type CodexEvalOptions struct {
	Model string
	Deep  bool
}

// CodexEvalProbeUsage is the token usage reported by one Responses call.
type CodexEvalProbeUsage struct {
	InputTokens     int `json:"input_tokens,omitempty"`
	OutputTokens    int `json:"output_tokens,omitempty"`
	ReasoningTokens int `json:"reasoning_tokens,omitempty"`
	TotalTokens     int `json:"total_tokens,omitempty"`
}

// CodexEvalProbe is one serial probe result. It only carries whitelisted,
// truncated evidence; credentials and raw response bodies are never stored.
type CodexEvalProbe struct {
	Name                       string              `json:"name"`
	Model                      string              `json:"model"`
	Effort                     string              `json:"effort,omitempty"`
	Question                   string              `json:"question,omitempty"`
	Outcome                    string              `json:"outcome"`
	HTTPStatus                 int                 `json:"http_status,omitempty"`
	StreamOutcome              string              `json:"stream_outcome,omitempty"`
	TTFTMS                     *int64              `json:"ttft_ms,omitempty"`
	DurationMS                 int64               `json:"duration_ms"`
	ServedModel                string              `json:"served_model,omitempty"`
	EngineIDs                  []string            `json:"engine_ids,omitempty"`
	SafetyBufferingEnabled     string              `json:"safety_buffering_enabled,omitempty"`
	SafetyBufferingFasterModel string              `json:"safety_buffering_faster_model,omitempty"`
	ErrorCode                  string              `json:"error_code,omitempty"`
	ErrorType                  string              `json:"error_type,omitempty"`
	ErrorParam                 string              `json:"error_param,omitempty"`
	ErrorMessage               string              `json:"error_message,omitempty"`
	Answer                     string              `json:"answer,omitempty"`
	Correct                    *bool               `json:"correct,omitempty"`
	Usage                      CodexEvalProbeUsage `json:"usage,omitempty"`
}

// CodexEvalCapabilitySummary summarizes one capability-question model run.
type CodexEvalCapabilitySummary struct {
	Model   string   `json:"model"`
	Effort  string   `json:"effort"`
	Valid   int      `json:"valid"`
	Correct int      `json:"correct"`
	Wrong   []string `json:"wrong,omitempty"`
	Invalid []string `json:"invalid,omitempty"`
	Outcome string   `json:"outcome,omitempty"`
}

// CodexEvalCapabilityReport holds the target and optional luna differential.
type CodexEvalCapabilityReport struct {
	Questions  int                         `json:"questions"`
	Target     CodexEvalCapabilitySummary  `json:"target"`
	Control    *CodexEvalCapabilitySummary `json:"control,omitempty"`
	ControlRan bool                        `json:"control_ran"`
	SameWrong  []string                    `json:"same_wrong,omitempty"`
}

// CodexEvalReport is the complete machine-readable evaluation result.
type CodexEvalReport struct {
	Account         string                     `json:"account,omitempty"`
	Model           string                     `json:"model"`
	Effort          string                     `json:"effort"`
	Verdict         string                     `json:"verdict"`
	Confidence      string                     `json:"confidence"`
	Deep            bool                       `json:"deep"`
	CapacityFlagged bool                       `json:"capacity_flagged,omitempty"`
	Reasons         []string                   `json:"reasons"`
	Probes          []CodexEvalProbe           `json:"probes"`
	Capability      *CodexEvalCapabilityReport `json:"capability,omitempty"`
	Requests        int                        `json:"requests"`
	Usage           CodexEvalProbeUsage        `json:"usage"`
	DurationMS      int64                      `json:"duration_ms"`
}

// CodexEvaluator sends minimal Responses API probes using a read-only active
// access token. It never refreshes or persists credentials.
type CodexEvaluator struct {
	accessToken  string
	accountID    string
	endpoint     string
	client       *http.Client
	now          func() time.Time
	sleep        func(context.Context, time.Duration) error
	pace         time.Duration
	probeTimeout time.Duration
	lastRequest  time.Time
}

// NewCodexEvaluatorWithEndpoint creates an evaluator for tests or custom
// endpoint overrides. The endpoint is the Codex base URL (for example
// https://chatgpt.com).
func NewCodexEvaluatorWithEndpoint(accessToken, accountID, endpoint string) *CodexEvaluator {
	endpoint = strings.TrimRight(strings.TrimSpace(endpoint), "/")
	if endpoint == "" {
		endpoint = EndpointCodex
	}
	return &CodexEvaluator{
		accessToken: accessToken,
		accountID:   accountID,
		endpoint:    endpoint,
		client: &http.Client{
			Timeout: codexEvalProbeTimeout,
			CheckRedirect: func(_ *http.Request, _ []*http.Request) error {
				return http.ErrUseLastResponse
			},
		},
		now:          time.Now,
		sleep:        sleepCodexEval,
		pace:         codexEvalPace,
		probeTimeout: codexEvalProbeTimeout,
	}
}

func sleepCodexEval(ctx context.Context, d time.Duration) error {
	if d <= 0 {
		return nil
	}
	timer := time.NewTimer(d)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return nil
	}
}

type evalQuestion struct {
	ID       string
	Prompt   string
	Kind     evalQuestionKind
	Expected string
}

type evalQuestionKind int

const (
	evalKindInt evalQuestionKind = iota
	evalKindLetter
	evalKindWords
	evalKindDecimal
)

var codexEvalQuestions = []evalQuestion{
	{ID: "arith_347x289", Prompt: "347×289，只答数字，不要解释。", Kind: evalKindInt, Expected: "100283"},
	{ID: "tank", Prompt: "一个空水箱容积120升，进水管7升/分钟，出水管3升/分钟，两管同时打开，几分钟后水箱半满？只答数字，不要解释。", Kind: evalKindInt, Expected: "15"},
	{ID: "logic", Prompt: "诚实者永远说真话，说谎者永远说谎。B说：A和C中恰有一人说谎。A说：B说谎。C说：A诚实。已知三人中恰好一人说谎，谁说谎？只答字母，不要解释。", Kind: evalKindLetter, Expected: "B"},
	{ID: "arith_expr", Prompt: "((17+25)×13)−48，只答数字，不要解释。", Kind: evalKindInt, Expected: "498"},
	{ID: "ten_words", Prompt: "Write exactly ten words about the moon. Output only the ten words, nothing else.", Kind: evalKindWords, Expected: "10"},
	{ID: "bat_ball", Prompt: "球拍和球共1.10美元，球拍比球贵1.00美元。球多少钱？只答数字，不要解释。", Kind: evalKindDecimal, Expected: "0.05"},
}

type evalAPIError struct {
	Source  string
	Status  int
	Code    string
	Type    string
	Param   string
	Message string
}

type evalProbeRun struct {
	model         string
	effort        string
	httpStatus    int
	streamOutcome string
	ttftMS        *int64
	durationMS    int64
	servedModel   string
	engineIDs     []string
	safetyEnabled string
	safetyFaster  string
	text          string
	usage         CodexEvalProbeUsage
	apiErr        *evalAPIError
	transportErr  error
	retryAfter    time.Duration
	completed     bool
	failed        bool
	incomplete    bool
	blockedHTML   bool
}

type evalState struct {
	report *CodexEvalReport

	audioPassed        bool
	audioUnsupported   bool
	quickPassed        bool
	capacityFlagged    bool
	routeEngineLuna    bool
	routeModelLuna     bool
	routeMismatch      bool
	routeVerified      bool
	persistentRejected bool
	capabilityTarget   CodexEvalCapabilitySummary
	capabilityControl  CodexEvalCapabilitySummary
	controlRan         bool
	sameWrong          []string
	reasons            []string
	stoppedByFatal     bool
}

func (st *evalState) addReason(code string) {
	if code == "" {
		return
	}
	for _, existing := range st.reasons {
		if existing == code {
			return
		}
	}
	st.reasons = append(st.reasons, code)
}

func (st *evalState) addRun(run evalProbeRun, name, question, outcome string, correct *bool) CodexEvalProbe {
	p := CodexEvalProbe{
		Name:                       name,
		Model:                      truncateEvalText(run.model, 120),
		Effort:                     truncateEvalText(run.effort, 32),
		Question:                   truncateEvalText(question, 80),
		Outcome:                    outcome,
		HTTPStatus:                 run.httpStatus,
		StreamOutcome:              run.streamOutcome,
		TTFTMS:                     run.ttftMS,
		DurationMS:                 run.durationMS,
		ServedModel:                truncateEvalText(run.servedModel, 120),
		EngineIDs:                  truncateEvalStringSlice(run.engineIDs, 80, codexEvalMaxEngineIDs),
		SafetyBufferingEnabled:     truncateEvalText(run.safetyEnabled, 80),
		SafetyBufferingFasterModel: truncateEvalText(run.safetyFaster, 120),
		Answer:                     truncateEvalText(run.text, codexEvalMaxAnswerRune),
		Correct:                    correct,
		Usage:                      run.usage,
	}
	if run.apiErr != nil {
		p.ErrorCode = truncateEvalText(run.apiErr.Code, 80)
		p.ErrorType = truncateEvalText(run.apiErr.Type, 80)
		p.ErrorParam = truncateEvalText(run.apiErr.Param, 80)
		p.ErrorMessage = truncateEvalText(run.apiErr.Message, codexEvalMaxErrorRune)
	}
	if run.transportErr != nil {
		if p.ErrorCode == "" {
			p.ErrorCode = "transport_error"
		}
		if p.ErrorMessage == "" {
			p.ErrorMessage = truncateEvalText(run.transportErr.Error(), codexEvalMaxErrorRune)
		}
	}
	st.report.Probes = append(st.report.Probes, p)
	st.report.Requests++
	st.report.Usage.InputTokens += run.usage.InputTokens
	st.report.Usage.OutputTokens += run.usage.OutputTokens
	st.report.Usage.ReasoningTokens += run.usage.ReasoningTokens
	st.report.Usage.TotalTokens += run.usage.TotalTokens
	st.observeRouting(p)
	return p
}

func (st *evalState) observeRouting(p CodexEvalProbe) {
	if p.Model != st.report.Model {
		return
	}
	requested := normalizeEvalSlug(p.Model)
	served := normalizeEvalSlug(p.ServedModel)
	if served != "" {
		if isEvalLunaSlug(served) && !isEvalLunaSlug(requested) {
			st.routeModelLuna = true
		} else if isEvalKnownModelSlug(served) && !evalSlugsMatch(served, requested) {
			st.routeMismatch = true
		}
		if evalSlugsMatch(served, requested) && !st.routeModelLuna && !st.routeMismatch {
			st.routeVerified = true
		}
	}
	for _, raw := range p.EngineIDs {
		engine := normalizeEvalEngineID(raw)
		if engine == "" {
			continue
		}
		if isEvalLunaSlug(engine) && !isEvalLunaSlug(requested) {
			st.routeEngineLuna = true
			st.routeVerified = false
			continue
		}
		if isEvalKnownModelSlug(engine) && !evalSlugsMatch(engine, requested) {
			st.routeMismatch = true
			st.routeVerified = false
			continue
		}
		if evalSlugsMatch(engine, requested) && !st.routeEngineLuna && !st.routeModelLuna && !st.routeMismatch {
			st.routeVerified = true
		}
	}
}

// Evaluate runs the adaptive low-token probe sequence.
func (e *CodexEvaluator) Evaluate(ctx context.Context, opts CodexEvalOptions) (*CodexEvalReport, error) {
	if e == nil || strings.TrimSpace(e.accessToken) == "" || strings.TrimSpace(e.accountID) == "" {
		return nil, errors.New(i18n.T("provider.codex.eval_missing_auth"))
	}
	model := strings.TrimSpace(opts.Model)
	if model == "" {
		model = CodexEvalDefaultModel
	}
	if strings.ContainsAny(model, " \t\r\n") || len(model) > 120 {
		return nil, errors.New(i18n.T("provider.codex.eval_invalid_model"))
	}
	if ctx == nil {
		ctx = context.Background()
	}
	report := &CodexEvalReport{
		Model:      model,
		Effort:     CodexEvalCapabilityEffort,
		Verdict:    codexEvalVerdictInconclusive,
		Confidence: "low",
		Deep:       opts.Deep,
		Reasons:    []string{},
	}
	st := &evalState{report: report}
	start := e.now()
	defer func() { report.DurationMS = e.now().Sub(start).Milliseconds() }()

	// 1. Primary audio-input probe for Astra >= 6.3.
	if supportsAudioModel(model) {
		run := e.doProbe(ctx, model, codexEvalAudioEffort, "只回答ok", 16, true)
		var outcome string
		switch {
		case run.transportErr != nil:
			outcome = "error"
			st.stoppedByFatal = true
			st.addReason(evalFatalReason(&run))
		case evalFatalHTTP(&run):
			outcome = "error"
			st.stoppedByFatal = true
			st.addReason(evalFatalReason(&run))
		case isEvalCapacityError(run.apiErr):
			outcome = "capacity"
			st.capacityFlagged = true
			st.addReason("capacity_flagged")
		case isEvalAudioUnsupported(run.apiErr):
			outcome = "unsupported"
			st.audioUnsupported = true
			st.addReason("audio_unsupported")
		case run.completed && !run.failed && !run.incomplete && run.apiErr == nil:
			outcome = "pass"
			st.audioPassed = true
			st.addReason("audio_passed")
		default:
			outcome = "inconclusive"
			st.addReason("audio_inconclusive")
		}
		st.addRun(run, "audio", "", outcome, nil)
		if st.stoppedByFatal {
			return st.finalize(), nil
		}
		if st.capacityFlagged {
			return st.finalize(), nil
		}
		if st.audioUnsupported && !opts.Deep {
			return st.finalize(), nil
		}
	}

	// 2. Text quick probe when audio was skipped (non-Astra), inconclusive,
	// or unsupported while running --deep for cross-evidence.
	if !st.audioPassed && !st.audioUnsupported {
		run := e.doProbe(ctx, model, codexEvalQuickEffort, "只回答ok", 16, false)
		var outcome string
		switch {
		case run.transportErr != nil:
			outcome = "error"
			st.stoppedByFatal = true
			st.addReason(evalFatalReason(&run))
		case evalFatalHTTP(&run):
			outcome = "error"
			st.stoppedByFatal = true
			st.addReason(evalFatalReason(&run))
		case isEvalCapacityError(run.apiErr):
			outcome = "capacity"
			st.capacityFlagged = true
			st.addReason("capacity_flagged")
		case run.completed && !run.failed && !run.incomplete && run.apiErr == nil:
			outcome = "pass"
			st.quickPassed = true
			st.addReason("quick_passed")
		default:
			outcome = "inconclusive"
			st.addReason("quick_inconclusive")
		}
		st.addRun(run, "quick", "", outcome, nil)
		if st.stoppedByFatal || st.capacityFlagged {
			return st.finalize(), nil
		}
		if outcome != "pass" {
			return st.finalize(), nil
		}
	}

	// 3. Deep-only persistent compatibility probe. A rejection is only a
	// suspicious signal; normal Astra accounts have also reported it in the
	// wild, so it must never alone produce degraded.
	if opts.Deep && supportsPersistentEffortModel(model) {
		run := e.doProbe(ctx, model, codexEvalPersistentEffort, "只回答ok", 16, false)
		var outcome string
		switch {
		case run.transportErr != nil:
			outcome = "error"
			st.stoppedByFatal = true
			st.addReason(evalFatalReason(&run))
		case evalFatalHTTP(&run):
			outcome = "error"
			st.stoppedByFatal = true
			st.addReason(evalFatalReason(&run))
		case isEvalCapacityError(run.apiErr):
			outcome = "capacity"
			st.capacityFlagged = true
			st.addReason("capacity_flagged")
		case isEvalPersistentRejected(run.apiErr):
			outcome = "unsupported"
			st.persistentRejected = true
			st.addReason("persistent_rejected")
		case run.completed && !run.failed && !run.incomplete && run.apiErr == nil:
			outcome = "pass"
		default:
			outcome = "inconclusive"
			st.addReason("persistent_inconclusive")
		}
		st.addRun(run, "persistent", "", outcome, nil)
		if st.stoppedByFatal || st.capacityFlagged {
			return st.finalize(), nil
		}
	}

	// 4. Capability differential with identical effort for target and control.
	target := st.runCapability(ctx, e, model, "capability_target")
	st.capabilityTarget = target
	if st.stoppedByFatal || st.capacityFlagged || target.Outcome == "capacity" || target.Outcome == "error" {
		return st.finalize(), nil
	}
	if len(target.Wrong) > 0 || opts.Deep {
		if target.Valid > 0 || opts.Deep {
			control := st.runCapability(ctx, e, CodexEvalControlModel, "capability_control")
			st.capabilityControl = control
			st.controlRan = true
			st.sameWrong = evalSameWrong(target.Wrong, control.Wrong)
			if len(st.sameWrong) >= 2 {
				st.addReason("capability_same_wrong")
			} else if len(st.sameWrong) == 1 {
				st.addReason("capability_single_same_wrong")
			}
			if control.Outcome != "ok" || control.Valid < len(codexEvalQuestions) {
				st.addReason("capability_control_inconclusive")
			}
		}
	}
	return st.finalize(), nil
}

func (st *evalState) runCapability(ctx context.Context, e *CodexEvaluator, model, probeName string) CodexEvalCapabilitySummary {
	sum := CodexEvalCapabilitySummary{
		Model:   model,
		Effort:  CodexEvalCapabilityEffort,
		Outcome: "ok",
	}
	for _, q := range codexEvalQuestions {
		run := e.doProbe(ctx, model, CodexEvalCapabilityEffort, q.Prompt, 1024, false)
		if run.httpStatus == http.StatusTooManyRequests && !isEvalUsageLimit(run.apiErr) {
			wait := run.retryAfter
			if wait <= 0 {
				wait = 2 * time.Second
			}
			if wait <= 10*time.Second {
				sleep := e.sleep
				if sleep == nil {
					sleep = sleepCodexEval
				}
				if err := sleep(ctx, wait); err == nil {
					st.report.Requests++
					run = e.doProbe(ctx, model, CodexEvalCapabilityEffort, q.Prompt, 1024, false)
				}
			}
		}
		var outcome string
		var correct *bool
		stop := false
		switch {
		case run.transportErr != nil:
			outcome = "error"
			sum.Outcome = "error"
			stop = true
			st.stoppedByFatal = true
			st.addReason(evalFatalReason(&run))
		case evalFatalHTTP(&run):
			outcome = "error"
			sum.Outcome = "error"
			stop = true
			st.stoppedByFatal = true
			st.addReason(evalFatalReason(&run))
		case isEvalCapacityError(run.apiErr):
			outcome = "capacity"
			sum.Outcome = "capacity"
			st.capacityFlagged = true
			st.addReason("capacity_flagged")
			stop = true
		case run.apiErr != nil || run.failed || run.incomplete || !run.completed:
			outcome = "inconclusive"
			sum.Invalid = append(sum.Invalid, q.ID)
			st.addReason("capability_invalid")
			if run.apiErr != nil && run.httpStatus != 0 && run.httpStatus != 200 {
				stop = true
				sum.Outcome = "error"
				st.stoppedByFatal = true
			}
		default:
			answer := strings.TrimSpace(run.text)
			if answer == "" {
				outcome = "inconclusive"
				sum.Invalid = append(sum.Invalid, q.ID)
				st.addReason("capability_invalid")
			} else {
				ok := scoreCodexEvalAnswer(q.Kind, q.Expected, answer)
				correct = &ok
				sum.Valid++
				if ok {
					outcome = "pass"
					sum.Correct++
				} else {
					outcome = "fail"
					sum.Wrong = append(sum.Wrong, q.ID)
				}
			}
		}
		st.addRun(run, probeName, q.ID, outcome, correct)
		if stop {
			break
		}
	}
	if sum.Outcome == "ok" {
		if sum.Valid == len(codexEvalQuestions) && sum.Correct == len(codexEvalQuestions) {
			st.addReason("capability_all_correct")
		} else if len(sum.Wrong) > 0 {
			st.addReason("capability_wrong")
		}
	}
	return sum
}

func evalSameWrong(target, control []string) []string {
	if len(target) == 0 || len(control) == 0 {
		return nil
	}
	set := make(map[string]bool, len(control))
	for _, id := range control {
		set[id] = true
	}
	var out []string
	for _, id := range target {
		if set[id] {
			out = append(out, id)
		}
	}
	return out
}

func (st *evalState) finalize() *CodexEvalReport {
	r := st.report
	if !st.routeVerified && !st.routeEngineLuna && !st.routeModelLuna && !st.routeMismatch && len(r.Probes) > 0 {
		st.addReason("route_unverified")
	}
	if st.routeEngineLuna {
		st.addReason("route_engine_luna")
	}
	if st.routeModelLuna && !st.routeEngineLuna {
		st.addReason("route_model_luna")
	}
	if st.routeMismatch && !st.routeEngineLuna && !st.routeModelLuna {
		st.addReason("route_mismatch")
	}
	r.Reasons = append([]string{}, st.reasons...)
	r.Probes = append([]CodexEvalProbe{}, r.Probes...)
	if st.capabilityTarget.Model != "" || st.controlRan {
		r.Capability = &CodexEvalCapabilityReport{
			Questions: len(codexEvalQuestions),
			Target:    st.capabilityTarget,
		}
		if st.controlRan {
			ctrl := st.capabilityControl
			r.Capability.Control = &ctrl
			r.Capability.ControlRan = true
			r.Capability.SameWrong = append([]string{}, st.sameWrong...)
		}
	}
	r.CapacityFlagged = st.capacityFlagged

	capSame2 := len(st.sameWrong) >= 2
	capWrong := len(st.capabilityTarget.Wrong) > 0
	strongLuna := st.routeEngineLuna || st.routeModelLuna
	switch {
	case st.audioUnsupported || strongLuna:
		r.Verdict = codexEvalVerdictDegraded
		r.Confidence = "medium"
		if st.routeEngineLuna ||
			(st.audioUnsupported && st.routeModelLuna) ||
			(st.audioUnsupported && capSame2) ||
			(st.routeModelLuna && st.routeEngineLuna) ||
			(st.audioUnsupported && st.persistentRejected) ||
			(strongLuna && capSame2) {
			r.Confidence = "high"
		}
	case capSame2:
		r.Verdict = codexEvalVerdictDegraded
		r.Confidence = "medium"
	case st.capacityFlagged || st.persistentRejected || st.routeMismatch || capWrong:
		r.Verdict = codexEvalVerdictSuspicious
		r.Confidence = "medium"
	case st.stoppedByFatal:
		r.Verdict = codexEvalVerdictInconclusive
		r.Confidence = "low"
	case st.capabilityTarget.Valid == len(codexEvalQuestions) && st.capabilityTarget.Correct == len(codexEvalQuestions):
		if st.audioPassed || st.quickPassed {
			r.Verdict = codexEvalVerdictHealthy
			r.Confidence = "medium"
			if (st.audioPassed || st.quickPassed) && st.routeVerified {
				r.Confidence = "high"
			}
		} else {
			r.Verdict = codexEvalVerdictInconclusive
			r.Confidence = "low"
		}
	default:
		r.Verdict = codexEvalVerdictInconclusive
		r.Confidence = "low"
	}
	return r
}

func evalFatalHTTP(run *evalProbeRun) bool {
	if run == nil {
		return false
	}
	if run.blockedHTML {
		return true
	}
	if run.httpStatus == http.StatusUnauthorized ||
		run.httpStatus == http.StatusForbidden ||
		run.httpStatus == http.StatusTooManyRequests {
		return true
	}
	if run.apiErr != nil {
		return run.apiErr.Status == http.StatusUnauthorized ||
			run.apiErr.Status == http.StatusForbidden ||
			run.apiErr.Status == http.StatusTooManyRequests
	}
	return false
}

func evalFatalReason(run *evalProbeRun) string {
	if run == nil {
		return "probe_inconclusive"
	}
	if run.blockedHTML {
		return "blocked"
	}
	if isEvalUsageLimit(run.apiErr) {
		return "usage_limit"
	}
	status := run.httpStatus
	if status == http.StatusOK && run.apiErr != nil && run.apiErr.Status > 0 {
		status = run.apiErr.Status
	}
	switch status {
	case http.StatusUnauthorized:
		return "auth_failed"
	case http.StatusForbidden:
		return "forbidden"
	case http.StatusTooManyRequests:
		return "rate_limited"
	}
	if run.transportErr != nil {
		if errors.Is(run.transportErr, context.DeadlineExceeded) {
			return "timeout"
		}
		return "network_error"
	}
	return "probe_inconclusive"
}

func isEvalCapacityError(apiErr *evalAPIError) bool {
	if apiErr == nil {
		return false
	}
	code := strings.ToLower(strings.TrimSpace(apiErr.Code))
	if code == "server_is_overloaded" || code == "policy_capacity_unavailable" {
		return true
	}
	msg := normalizeEvalErrorMessage(apiErr.Message)
	return strings.Contains(msg, "selected model is at capacity")
}

func isEvalUsageLimit(apiErr *evalAPIError) bool {
	if apiErr == nil {
		return false
	}
	code := strings.ToLower(strings.TrimSpace(apiErr.Code))
	typ := strings.ToLower(strings.TrimSpace(apiErr.Type))
	if code == "usage_limit_reached" || typ == "usage_limit_reached" {
		return true
	}
	return strings.Contains(normalizeEvalErrorMessage(apiErr.Message), "usage limit has been reached")
}

func isEvalAudioUnsupported(apiErr *evalAPIError) bool {
	if apiErr == nil {
		return false
	}
	if apiErr.Source == "http" && apiErr.Status != http.StatusBadRequest {
		return false
	}
	if apiErr.Status != 0 && apiErr.Status != http.StatusBadRequest {
		return false
	}
	code := strings.ToLower(strings.TrimSpace(apiErr.Code))
	msg := normalizeEvalErrorMessage(apiErr.Message)
	if code == "audio_input_unavailable" {
		return true
	}
	if code != "" && code != "invalid_value" {
		return false
	}
	return msg == "audio input is not supported by this model" ||
		msg == "audio input is not available"
}

func isEvalPersistentRejected(apiErr *evalAPIError) bool {
	if apiErr == nil {
		return false
	}
	if apiErr.Source == "http" && apiErr.Status != http.StatusBadRequest {
		return false
	}
	code := strings.ToLower(strings.TrimSpace(apiErr.Code))
	msg := normalizeEvalErrorMessage(apiErr.Message)
	if code == "unsupported_value" || code == "invalid_value" {
		return strings.Contains(msg, "disabled") && strings.Contains(msg, "not supported")
	}
	return strings.Contains(msg, "unsupported value") && strings.Contains(msg, "disabled")
}

func normalizeEvalErrorMessage(s string) string {
	s = strings.ToLower(strings.TrimSpace(s))
	s = strings.TrimRight(s, ". ")
	return strings.Join(strings.Fields(s), " ")
}

func supportsAudioModel(model string) bool {
	major, minor, tier, ok := codexEvalModelTier(model)
	if !ok || tier != "astra" {
		return false
	}
	return major > 6 || (major == 6 && minor >= 3)
}

func supportsPersistentEffortModel(model string) bool {
	return supportsAudioModel(model)
}

var codexEvalModelTierRe = regexp.MustCompile(`^gpt-(\d+)(?:\.(\d+))?-([a-z0-9]+)$`)

func codexEvalModelTier(model string) (int, int, string, bool) {
	matches := codexEvalModelTierRe.FindStringSubmatch(strings.ToLower(strings.TrimSpace(model)))
	if len(matches) != 4 {
		return 0, 0, "", false
	}
	major, err := strconv.Atoi(matches[1])
	if err != nil {
		return 0, 0, "", false
	}
	minor := 0
	if matches[2] != "" {
		minor, err = strconv.Atoi(matches[2])
		if err != nil {
			return 0, 0, "", false
		}
	}
	return major, minor, matches[3], true
}

func normalizeEvalSlug(s string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(strings.TrimSpace(s)) {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') {
			b.WriteRune(r)
		}
	}
	return b.String()
}

func normalizeEvalEngineID(id string) string {
	s := strings.ToLower(strings.TrimSpace(id))
	if idx := strings.Index(s, "-codex"); idx >= 0 {
		s = s[:idx]
	}
	return normalizeEvalSlug(s)
}

func isEvalKnownModelSlug(slug string) bool {
	if strings.HasPrefix(slug, "gpt") {
		return true
	}
	if len(slug) >= 2 && slug[0] == 'o' && slug[1] >= '0' && slug[1] <= '9' {
		return true
	}
	return false
}

func isEvalLunaSlug(slug string) bool {
	return strings.Contains(slug, "luna") || strings.HasSuffix(slug, "lun")
}

func evalNormalizeLunaSlug(slug string) string {
	if strings.HasSuffix(slug, "luna") {
		return strings.TrimSuffix(slug, "a")
	}
	return slug
}

func evalSlugsMatch(a, b string) bool {
	if a == "" || b == "" {
		return false
	}
	a = evalNormalizeLunaSlug(a)
	b = evalNormalizeLunaSlug(b)
	return a == b
}

func truncateEvalText(s string, maxRunes int) string {
	if maxRunes <= 0 {
		return ""
	}
	s = strings.TrimSpace(s)
	if utf8RuneCount(s) <= maxRunes {
		return s
	}
	runes := []rune(s)
	return string(runes[:maxRunes]) + "..."
}

func utf8RuneCount(s string) int {
	return len([]rune(s))
}

func truncateEvalStringSlice(values []string, maxRunes, maxItems int) []string {
	if len(values) == 0 {
		return nil
	}
	if maxItems > 0 && len(values) > maxItems {
		values = values[:maxItems]
	}
	out := make([]string, 0, len(values))
	for _, v := range values {
		if trimmed := truncateEvalText(v, maxRunes); trimmed != "" {
			out = append(out, trimmed)
		}
	}
	return out
}

func scoreCodexEvalAnswer(kind evalQuestionKind, expected, answer string) bool {
	text := strings.TrimSpace(answer)
	text = strings.Trim(text, "`\"'")
	switch kind {
	case evalKindInt:
		cleaned := strings.NewReplacer(",", "", "，", "", " ", "", "\u00a0", "").Replace(text)
		re := regexp.MustCompile(`(?:^|[^0-9])` + regexp.QuoteMeta(expected) + `(?:[^0-9]|$)`)
		return re.MatchString(cleaned)
	case evalKindLetter:
		re := regexp.MustCompile(`(?i)(?:^|[^a-z])([a-c])(?:[^a-z]|$)`)
		match := re.FindStringSubmatch(text)
		return len(match) == 2 && strings.EqualFold(match[1], expected)
	case evalKindDecimal:
		re := regexp.MustCompile(`(?:^|[^0-9])0?\.05(?:[^0-9]|$)`)
		if re.MatchString(text) {
			return true
		}
		cents := regexp.MustCompile(`(?i)(?:^|[^a-z0-9])5\s*(?:美分|cents?)(?:[^a-z0-9]|$)`)
		return cents.MatchString(text)
	case evalKindWords:
		words := strings.Fields(text)
		expectedN, err := strconv.Atoi(expected)
		return err == nil && len(words) == expectedN
	default:
		return false
	}
}

func (e *CodexEvaluator) waitPace(ctx context.Context) error {
	if e.pace <= 0 || e.lastRequest.IsZero() {
		return nil
	}
	now := e.now()
	remaining := e.pace - now.Sub(e.lastRequest)
	if remaining <= 0 {
		return nil
	}
	sleep := e.sleep
	if sleep == nil {
		sleep = sleepCodexEval
	}
	return sleep(ctx, remaining)
}

func (e *CodexEvaluator) doProbe(ctx context.Context, model, effort, prompt string, maxOut int, audio bool) (run evalProbeRun) {
	run = evalProbeRun{model: model, effort: effort, httpStatus: 0, streamOutcome: "inconclusive"}
	start := e.now()
	defer func() { run.durationMS = e.now().Sub(start).Milliseconds() }()
	if err := e.waitPace(ctx); err != nil {
		run.transportErr = err
		run.streamOutcome = "error"
		return run
	}
	reqCtx, cancel := context.WithTimeout(ctx, e.probeTimeout)
	defer cancel()

	content := []any{map[string]any{"type": "input_text", "text": prompt}}
	if audio {
		content = append(content, map[string]any{"type": "input_audio", "audio_url": codexEvalAudioDataURL()})
	}
	body, err := json.Marshal(map[string]any{
		"model":        model,
		"instructions": "You are a helpful assistant.",
		"input": []any{map[string]any{
			"type":    "message",
			"role":    "user",
			"content": content,
		}},
		"stream":            true,
		"store":             false,
		"reasoning":         map[string]any{"effort": effort},
		"max_output_tokens": maxOut,
	})
	if err != nil {
		run.transportErr = err
		run.streamOutcome = "error"
		return run
	}
	req, err := http.NewRequestWithContext(reqCtx, http.MethodPost, e.endpoint+EndpointCodexResponsesPath, bytes.NewReader(body))
	if err != nil {
		run.transportErr = err
		run.streamOutcome = "error"
		return run
	}
	req.Header.Set("Authorization", "Bearer "+e.accessToken)
	req.Header.Set("ChatGPT-Account-ID", e.accountID)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "text/event-stream")
	req.Header.Set("originator", "codex_cli_rs")
	req.Header.Set("User-Agent", codexClientUA)
	req.Header.Set("x-responsesapi-include-timing-metrics", "true")

	resp, err := e.client.Do(req)
	e.lastRequest = e.now()
	if err != nil {
		run.transportErr = err
		run.streamOutcome = "error"
		return run
	}
	defer func() { _ = resp.Body.Close() }()
	run.httpStatus = resp.StatusCode
	run.safetyEnabled = strings.TrimSpace(resp.Header.Get("x-codex-safety-buffering-enabled"))
	run.safetyFaster = strings.TrimSpace(resp.Header.Get("x-codex-safety-buffering-faster-model"))
	if modelHeader := strings.TrimSpace(resp.Header.Get("openai-model")); modelHeader != "" {
		run.servedModel = modelHeader
	}
	for _, h := range []string{"x-codex-engine-id", "x-codex-engine-ids"} {
		if v := strings.TrimSpace(resp.Header.Get(h)); v != "" {
			run.engineIDs = appendEvalEngineIDs(run.engineIDs, v)
		}
	}

	if strings.Contains(strings.ToLower(resp.Header.Get("Content-Type")), "text/html") {
		_, _ = io.ReadAll(io.LimitReader(resp.Body, 64*1024))
		run.streamOutcome = "error"
		run.blockedHTML = true
		run.apiErr = &evalAPIError{Source: "http", Status: resp.StatusCode, Code: "html_blocked", Message: "HTML response instead of SSE"}
		return run
	}
	if resp.StatusCode != http.StatusOK {
		run.retryAfter = parseRetryAfter(resp.Header.Get("Retry-After"))
		raw, _ := io.ReadAll(io.LimitReader(resp.Body, 64*1024))
		run.streamOutcome = "error"
		if evalLooksHTML(resp.Header.Get("Content-Type"), raw) {
			run.blockedHTML = true
			run.apiErr = &evalAPIError{Source: "http", Status: resp.StatusCode, Code: "html_blocked", Message: "HTML response instead of SSE"}
			return run
		}
		run.apiErr = parseEvalErrorBody(raw, resp.StatusCode)
		return run
	}

	limited := &io.LimitedReader{R: resp.Body, N: codexEvalMaxBody}
	scanner := bufio.NewScanner(limited)
	scanner.Buffer(make([]byte, 64*1024), codexEvalMaxLine)
	var text strings.Builder
	events := 0
	sawTerminal := false
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if !strings.HasPrefix(line, "data:") {
			continue
		}
		payload := strings.TrimSpace(strings.TrimPrefix(line, "data:"))
		if payload == "" || payload == "[DONE]" {
			continue
		}
		events++
		if events > codexEvalMaxEvents {
			run.transportErr = errors.New("SSE event limit exceeded")
			run.streamOutcome = "error"
			return run
		}
		var event map[string]any
		if err := json.Unmarshal([]byte(payload), &event); err != nil {
			continue
		}
		evType := strings.ToLower(evalMapString(event, "type"))
		nowMS := e.now().Sub(start).Milliseconds()
		if run.ttftMS == nil && evalFirstOutputEvent(evType) {
			ms := nowMS
			run.ttftMS = &ms
		}
		if modelVal := evalExtractModel(event); modelVal != "" && run.servedModel == "" {
			run.servedModel = modelVal
		}
		if ids := findEvalStrings(event, "engine_ids", 7); len(ids) > 0 {
			for _, id := range ids {
				run.engineIDs = appendEvalEngineIDs(run.engineIDs, id)
			}
		}
		if v := firstEvalStringForKey(event, "x-codex-safety-buffering-enabled", 7); v != "" && run.safetyEnabled == "" {
			run.safetyEnabled = v
		}
		if v := firstEvalStringForKey(event, "x-codex-safety-buffering-faster-model", 7); v != "" && run.safetyFaster == "" {
			run.safetyFaster = v
		}
		if usage := evalExtractUsage(event); usageTotal(usage) > 0 {
			run.usage = usage
		}
		if evType == "response.output_text.delta" {
			if delta, ok := event["delta"].(string); ok {
				text.WriteString(delta)
			}
		} else if evType == "response.output_text.done" {
			if txt, ok := event["text"].(string); ok && text.Len() == 0 {
				text.WriteString(txt)
			}
		}
		switch evType {
		case "response.failed":
			run.failed = true
			run.streamOutcome = "failed"
			if errInfo := parseEvalErrorFromEvent(event); errInfo != nil {
				run.apiErr = errInfo
			} else {
				run.apiErr = &evalAPIError{Source: "sse", Code: "response_failed", Message: "response failed"}
			}
			sawTerminal = true
		case "response.incomplete":
			run.incomplete = true
			run.streamOutcome = "incomplete"
			if errInfo := parseEvalErrorFromEvent(event); errInfo != nil {
				run.apiErr = errInfo
			}
			sawTerminal = true
		case "error":
			run.failed = true
			run.streamOutcome = "failed"
			run.apiErr = parseEvalErrorFromEvent(event)
			if run.apiErr == nil {
				run.apiErr = &evalAPIError{Source: "sse", Code: "error", Message: "stream error"}
			}
			sawTerminal = true
		case "response.completed":
			run.completed = true
			run.streamOutcome = "completed"
			if text.Len() == 0 {
				if fallback := evalExtractOutputText(event); fallback != "" {
					text.WriteString(fallback)
				}
			}
			sawTerminal = true
		}
		if sawTerminal {
			break
		}
	}
	run.text = text.String()
	if err := scanner.Err(); err != nil && run.transportErr == nil {
		if errors.Is(err, context.DeadlineExceeded) || errors.Is(err, context.Canceled) {
			run.transportErr = err
		} else {
			run.transportErr = err
		}
		run.streamOutcome = "error"
		return run
	}
	if !sawTerminal {
		if limited.N == 0 {
			run.transportErr = errors.New("response body too large")
			run.streamOutcome = "error"
			return run
		}
		run.incomplete = true
		run.streamOutcome = "incomplete"
		if run.apiErr == nil {
			run.apiErr = &evalAPIError{Source: "sse", Code: "stream_incomplete", Message: "stream ended before a terminal event"}
		}
	}
	return run
}

func usageTotal(u CodexEvalProbeUsage) int {
	if u.TotalTokens > 0 {
		return u.TotalTokens
	}
	return u.InputTokens + u.OutputTokens
}

var codexEvalAudioOnce = func() string {
	const sampleRate = 8000
	const seconds = 1
	const amplitude = 12000
	frames := make([]byte, sampleRate*seconds*2)
	for i := 0; i < sampleRate*seconds; i++ {
		sample := int16(amplitude * math.Sin(2*math.Pi*440*float64(i)/sampleRate))
		binary.LittleEndian.PutUint16(frames[i*2:], uint16(sample))
	}
	var buf bytes.Buffer
	dataSize := uint32(len(frames))
	buf.WriteString("RIFF")
	_ = binary.Write(&buf, binary.LittleEndian, uint32(36+dataSize))
	buf.WriteString("WAVE")
	buf.WriteString("fmt ")
	_ = binary.Write(&buf, binary.LittleEndian, uint32(16))
	_ = binary.Write(&buf, binary.LittleEndian, uint16(1))
	_ = binary.Write(&buf, binary.LittleEndian, uint16(1))
	_ = binary.Write(&buf, binary.LittleEndian, uint32(sampleRate))
	_ = binary.Write(&buf, binary.LittleEndian, uint32(sampleRate*2))
	_ = binary.Write(&buf, binary.LittleEndian, uint16(2))
	_ = binary.Write(&buf, binary.LittleEndian, uint16(16))
	buf.WriteString("data")
	_ = binary.Write(&buf, binary.LittleEndian, dataSize)
	buf.Write(frames)
	return "data:audio/wav;base64," + base64.StdEncoding.EncodeToString(buf.Bytes())
}()

func codexEvalAudioDataURL() string {
	return codexEvalAudioOnce
}

func evalLooksHTML(contentType string, body []byte) bool {
	if strings.Contains(strings.ToLower(contentType), "text/html") {
		return true
	}
	trimmed := bytes.TrimSpace(body)
	lower := strings.ToLower(string(trimmed))
	return strings.HasPrefix(lower, "<!doctype") || strings.HasPrefix(lower, "<html")
}

func parseEvalErrorFromEvent(event map[string]any) *evalAPIError {
	if event == nil {
		return nil
	}
	if errField, ok := event["error"]; ok {
		if em := evalMap(errField); em != nil {
			return parseEvalErrorObject(em, "sse", 0)
		}
		if s, ok := errField.(string); ok && strings.TrimSpace(s) != "" {
			return &evalAPIError{Source: "sse", Message: s}
		}
	}
	if resp := evalMap(event["response"]); resp != nil {
		if errField, ok := resp["error"]; ok {
			if em := evalMap(errField); em != nil {
				return parseEvalErrorObject(em, "sse", 0)
			}
			if s, ok := errField.(string); ok && strings.TrimSpace(s) != "" {
				return &evalAPIError{Source: "sse", Message: s}
			}
		}
		if details := evalMap(resp["incomplete_details"]); details != nil {
			reason := evalMapString(details, "reason")
			if reason != "" {
				return &evalAPIError{Source: "sse", Code: "response_incomplete", Message: reason}
			}
		}
	}
	// Top-level SSE error events often carry code/message/param directly;
	// the envelope's type="error" is not an API error type.
	if strings.EqualFold(evalMapString(event, "type"), "error") {
		return parseEvalErrorObject(event, "sse", 0)
	}
	return nil
}

func parseEvalErrorBody(body []byte, status int) *evalAPIError {
	var root map[string]any
	if json.Unmarshal(bytes.TrimSpace(body), &root) == nil {
		if errField, ok := root["error"]; ok {
			if em := evalMap(errField); em != nil {
				return parseEvalErrorObject(em, "http", status)
			}
			if s, ok := errField.(string); ok && strings.TrimSpace(s) != "" {
				return &evalAPIError{Source: "http", Status: status, Message: s}
			}
		}
		if parsed := parseEvalErrorObject(root, "http", status); parsed != nil {
			return parsed
		}
	}
	msg := strings.TrimSpace(string(body))
	if msg == "" {
		msg = fmt.Sprintf("HTTP %d", status)
	}
	return &evalAPIError{
		Source:  "http",
		Status:  status,
		Code:    "http_error",
		Message: msg,
	}
}

func parseEvalErrorObject(m map[string]any, source string, status int) *evalAPIError {
	if m == nil {
		return nil
	}
	e := &evalAPIError{
		Source:  source,
		Status:  status,
		Code:    evalMapString(m, "code"),
		Type:    evalMapString(m, "type"),
		Param:   evalMapString(m, "param"),
		Message: evalMapString(m, "message"),
	}
	if e.Type == "error" && strings.EqualFold(e.Code, "") && e.Message == "" {
		// Bare SSE envelope without fields.
		e.Type = ""
	}
	if e.Code == "" {
		e.Code = evalMapString(m, "error_code")
	}
	if e.Message == "" {
		e.Message = evalMapString(m, "detail")
	}
	if e.Message == "" {
		e.Message = evalMapString(m, "error_description")
	}
	if st := evalMapInt(m, "status"); st > 0 && e.Status == 0 {
		e.Status = st
	}
	if e.Code == "" && e.Type == "" && e.Param == "" && e.Message == "" {
		return nil
	}
	if e.Code == "" && e.Message != "" && source == "http" && status == http.StatusBadRequest {
		// Some proxy errors only include {error: {message: ...}}.
		e.Code = "invalid_request_error"
	}
	return e
}

func evalMap(v any) map[string]any {
	m, _ := v.(map[string]any)
	return m
}

func evalMapString(m map[string]any, key string) string {
	if m == nil {
		return ""
	}
	if v, ok := m[key]; ok {
		if s, ok := v.(string); ok {
			return strings.TrimSpace(s)
		}
	}
	return ""
}

func evalMapInt(m map[string]any, key string) int {
	if m == nil {
		return 0
	}
	switch v := m[key].(type) {
	case float64:
		return int(v)
	case int:
		return v
	case json.Number:
		n, _ := v.Int64()
		return int(n)
	}
	return 0
}

func evalFirstOutputEvent(evType string) bool {
	switch evType {
	case "response.output_text.delta", "response.reasoning_summary_text.delta",
		"response.reasoning_text.delta", "response.output_item.added",
		"response.content_part.added":
		return true
	}
	return false
}

func evalExtractModel(event map[string]any) string {
	if v := firstEvalStringForKey(event, "openai-model", 7); v != "" {
		return v
	}
	if resp := evalMap(event["response"]); resp != nil {
		if m := evalMapString(resp, "model"); m != "" {
			return m
		}
		if headers := evalMap(resp["headers"]); headers != nil {
			for k, v := range headers {
				if strings.EqualFold(k, "openai-model") {
					if s, ok := v.(string); ok && strings.TrimSpace(s) != "" {
						return s
					}
				}
			}
		}
	}
	if headers := evalMap(event["headers"]); headers != nil {
		for k, v := range headers {
			if strings.EqualFold(k, "openai-model") {
				if s, ok := v.(string); ok && strings.TrimSpace(s) != "" {
					return s
				}
			}
		}
	}
	return ""
}

func evalExtractUsage(event map[string]any) CodexEvalProbeUsage {
	usageMap := evalMap(event["usage"])
	if resp := evalMap(event["response"]); resp != nil {
		if u := evalMap(resp["usage"]); u != nil {
			usageMap = u
		}
	}
	if usageMap == nil {
		return CodexEvalProbeUsage{}
	}
	u := CodexEvalProbeUsage{
		InputTokens:  evalMapInt(usageMap, "input_tokens"),
		OutputTokens: evalMapInt(usageMap, "output_tokens"),
		TotalTokens:  evalMapInt(usageMap, "total_tokens"),
	}
	if details := evalMap(usageMap["output_tokens_details"]); details != nil {
		u.ReasoningTokens = evalMapInt(details, "reasoning_tokens")
	}
	if u.ReasoningTokens == 0 {
		u.ReasoningTokens = evalMapInt(usageMap, "reasoning_tokens")
	}
	if u.TotalTokens == 0 {
		u.TotalTokens = u.InputTokens + u.OutputTokens
	}
	return u
}

func findEvalStrings(v any, wantedKey string, depth int) []string {
	if depth <= 0 || v == nil {
		return nil
	}
	var out []string
	switch val := v.(type) {
	case map[string]any:
		for k, child := range val {
			if strings.EqualFold(k, wantedKey) {
				out = append(out, extractEvalStringValues(child)...)
				continue
			}
			out = append(out, findEvalStrings(child, wantedKey, depth-1)...)
		}
	case []any:
		for _, child := range val {
			out = append(out, findEvalStrings(child, wantedKey, depth-1)...)
		}
	}
	return out
}

func firstEvalStringForKey(v any, wantedKey string, depth int) string {
	values := findEvalStrings(v, wantedKey, depth)
	if len(values) == 0 {
		return ""
	}
	return values[0]
}

func extractEvalStringValues(v any) []string {
	switch val := v.(type) {
	case string:
		if strings.TrimSpace(val) == "" {
			return nil
		}
		return []string{val}
	case []any:
		var out []string
		for _, item := range val {
			if s, ok := item.(string); ok && strings.TrimSpace(s) != "" {
				out = append(out, s)
			}
		}
		return out
	}
	return nil
}

func appendEvalEngineIDs(dst []string, value string) []string {
	for _, part := range strings.FieldsFunc(value, func(r rune) bool {
		return r == ',' || r == ';' || r == ' ' || r == '\t' || r == '\n'
	}) {
		part = strings.TrimSpace(part)
		if part == "" || len(dst) >= codexEvalMaxEngineIDs {
			continue
		}
		dup := false
		for _, existing := range dst {
			if existing == part {
				dup = true
				break
			}
		}
		if !dup {
			dst = append(dst, part)
		}
	}
	return dst
}

func evalExtractOutputText(event map[string]any) string {
	resp := evalMap(event["response"])
	if resp == nil {
		return ""
	}
	output, ok := resp["output"].([]any)
	if !ok {
		return ""
	}
	var b strings.Builder
	for _, item := range output {
		im := evalMap(item)
		if im == nil {
			continue
		}
		content, ok := im["content"].([]any)
		if !ok {
			continue
		}
		for _, part := range content {
			pm := evalMap(part)
			if pm == nil {
				continue
			}
			if txt, ok := pm["text"].(string); ok {
				b.WriteString(txt)
			}
		}
	}
	return b.String()
}
