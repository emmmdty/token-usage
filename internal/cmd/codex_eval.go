package cmd

import (
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/emmmdty/token-usage/internal/codex"
	"github.com/emmmdty/token-usage/internal/display"
	"github.com/emmmdty/token-usage/internal/i18n"
	"github.com/emmmdty/token-usage/internal/provider"
	"github.com/spf13/cobra"
)

var (
	codexEvalModel string
	codexEvalDeep  bool
	codexEvalYes   bool
)

var codexEvalCmd = &cobra.Command{
	Use:   "eval",
	Short: "Run low-token Codex degradation probes",
	Long: `Run a low-token, multi-view degradation check against the active Codex
ChatGPT OAuth login. The command sends a few minimal Responses API requests
(audio-input capability, model/engine routing, capability questions, and with
--deep a persistent-mode compatibility probe plus Luna control) and consumes a
small amount of quota. Auth is read-only: tokens are never refreshed, rewritten
or printed. Results are a community heuristic snapshot, not an official OpenAI
verdict.`,
	Args: cobra.NoArgs,
	RunE: func(cmd *cobra.Command, args []string) error {
		cfg, mgr, err := loadCodexConfigAndManager()
		if err != nil {
			return err
		}
		_, doc, err := codex.ReadAuthFile(mgr.ActivePath)
		if err != nil {
			return fmt.Errorf("%s", i18n.T("codex.error.eval_read_auth", mgr.ActivePath, err))
		}
		if doc.AccessToken == "" || doc.RefreshToken == "" ||
			(doc.AuthMode != "" && !strings.EqualFold(doc.AuthMode, "chatgpt")) {
			return errors.New(i18n.T("codex.error.eval_oauth_required"))
		}
		if doc.ExpiredAt(time.Now(), 60*time.Second) {
			return errors.New(i18n.T("codex.error.eval_expired"))
		}
		if doc.AccountID == "" {
			return errors.New(i18n.T("codex.error.eval_account_id"))
		}
		ok, err := confirmDestructive(newStdinReader(), i18n.T("prompt.confirm.codex_eval"), codexEvalYes)
		if err != nil {
			return err
		}
		if !ok {
			printCanceled()
			return nil
		}
		endpoint := ""
		if p, exists := cfg.Providers["codex"]; exists {
			endpoint = p.Endpoint
		}
		evaluator := provider.NewCodexEvaluatorWithEndpoint(doc.AccessToken, doc.AccountID, endpoint)
		report, err := evaluator.Evaluate(commandContext(cmd), provider.CodexEvalOptions{
			Model: codexEvalModel,
			Deep:  codexEvalDeep,
		})
		if err != nil {
			return err
		}
		report.Account = display.MaskAccount(doc.DisplayIdentity())
		sanitizeCodexEvalReport(report)
		if jsonOutput {
			return printJSON(report)
		}
		return writeOutput(renderCodexEvalReport(report))
	},
}

func sanitizeCodexEvalReport(r *provider.CodexEvalReport) {
	if r == nil {
		return
	}
	r.Account = display.SanitizeControl(r.Account)
	r.Model = display.SanitizeControl(r.Model)
	r.Effort = display.SanitizeControl(r.Effort)
	r.Verdict = display.SanitizeControl(r.Verdict)
	r.Confidence = display.SanitizeControl(r.Confidence)
	for i := range r.Reasons {
		r.Reasons[i] = display.SanitizeControl(r.Reasons[i])
	}
	for i := range r.Probes {
		p := &r.Probes[i]
		p.Name = display.SanitizeControl(p.Name)
		p.Model = display.SanitizeControl(p.Model)
		p.Effort = display.SanitizeControl(p.Effort)
		p.Question = display.SanitizeControl(p.Question)
		p.Outcome = display.SanitizeControl(p.Outcome)
		p.StreamOutcome = display.SanitizeControl(p.StreamOutcome)
		p.ServedModel = display.SanitizeControl(p.ServedModel)
		p.SafetyBufferingEnabled = display.SanitizeControl(p.SafetyBufferingEnabled)
		p.SafetyBufferingFasterModel = display.SanitizeControl(p.SafetyBufferingFasterModel)
		p.ErrorCode = display.SanitizeControl(p.ErrorCode)
		p.ErrorType = display.SanitizeControl(p.ErrorType)
		p.ErrorParam = display.SanitizeControl(p.ErrorParam)
		p.ErrorMessage = display.SanitizeControl(p.ErrorMessage)
		p.Answer = display.SanitizeControl(p.Answer)
		for j := range p.EngineIDs {
			p.EngineIDs[j] = display.SanitizeControl(p.EngineIDs[j])
		}
	}
	if r.Capability != nil {
		sanitizeCapabilitySummary(&r.Capability.Target)
		if r.Capability.Control != nil {
			sanitizeCapabilitySummary(r.Capability.Control)
		}
		for i := range r.Capability.SameWrong {
			r.Capability.SameWrong[i] = display.SanitizeControl(r.Capability.SameWrong[i])
		}
	}
}

func sanitizeCapabilitySummary(s *provider.CodexEvalCapabilitySummary) {
	if s == nil {
		return
	}
	s.Model = display.SanitizeControl(s.Model)
	s.Effort = display.SanitizeControl(s.Effort)
	s.Outcome = display.SanitizeControl(s.Outcome)
	for i := range s.Wrong {
		s.Wrong[i] = display.SanitizeControl(s.Wrong[i])
	}
	for i := range s.Invalid {
		s.Invalid[i] = display.SanitizeControl(s.Invalid[i])
	}
}

func codexEvalLabel(prefix, value string) string {
	if value == "" {
		return i18n.T(prefix + ".unknown")
	}
	key := prefix + "." + value
	label := i18n.T(key)
	if label != key {
		return label
	}
	return display.SanitizeControl(value)
}

func renderCodexEvalReport(r *provider.CodexEvalReport) string {
	if r == nil {
		return ""
	}
	var out strings.Builder
	out.WriteString("\n")
	fmt.Fprintf(&out, "  %s\n", i18n.T("output.codex.eval.header",
		codexEvalLabel("output.codex.eval.verdict", r.Verdict),
		codexEvalLabel("output.codex.eval.confidence", r.Confidence),
		display.SanitizeControl(r.Account),
		display.SanitizeControl(r.Model),
		display.SanitizeControl(r.Effort),
		r.Requests,
		r.Usage.TotalTokens,
		r.Usage.InputTokens,
		r.Usage.OutputTokens,
		r.Usage.ReasoningTokens,
		r.DurationMS,
	))
	if len(r.Reasons) > 0 {
		fmt.Fprintf(&out, "  %s\n", i18n.T("output.codex.eval.reasons_header"))
		for _, code := range r.Reasons {
			fmt.Fprintf(&out, "    - %s\n", codexEvalLabel("output.codex.eval.reason", code))
		}
	}
	if r.Capability != nil {
		target := r.Capability.Target
		fmt.Fprintf(&out, "  %s\n", i18n.T("output.codex.eval.capability_header"))
		fmt.Fprintf(&out, "    %s\n", i18n.T("output.codex.eval.capability_target",
			display.SanitizeControl(target.Model),
			target.Correct, r.Capability.Questions, target.Valid, r.Capability.Questions,
			formatCodexEvalIDList(target.Wrong, target.Invalid),
		))
		if r.Capability.Control != nil {
			control := r.Capability.Control
			fmt.Fprintf(&out, "    %s\n", i18n.T("output.codex.eval.capability_control",
				display.SanitizeControl(control.Model),
				control.Correct, r.Capability.Questions, control.Valid, r.Capability.Questions,
				formatCodexEvalIDList(control.Wrong, control.Invalid),
			))
		}
		if len(r.Capability.SameWrong) > 0 {
			fmt.Fprintf(&out, "    %s\n", i18n.T("output.codex.eval.capability_same_wrong", strings.Join(r.Capability.SameWrong, ", ")))
		}
	}
	if len(r.Probes) > 0 {
		fmt.Fprintf(&out, "  %s\n", i18n.T("output.codex.eval.probes_header"))
		for _, p := range r.Probes {
			fmt.Fprintf(&out, "    %s\n", formatCodexEvalProbeLine(p))
		}
	}
	fmt.Fprintf(&out, "  %s\n", i18n.T("output.codex.eval.boundary"))
	return out.String()
}

func formatCodexEvalIDList(wrong, invalid []string) string {
	var parts []string
	if len(wrong) > 0 {
		parts = append(parts, i18n.T("output.codex.eval.wrong_ids", strings.Join(wrong, ", ")))
	}
	if len(invalid) > 0 {
		parts = append(parts, i18n.T("output.codex.eval.invalid_ids", strings.Join(invalid, ", ")))
	}
	if len(parts) == 0 {
		return i18n.T("output.codex.eval.no_wrong_answers")
	}
	return strings.Join(parts, "; ")
}

func formatCodexEvalProbeLine(p provider.CodexEvalProbe) string {
	var parts []string
	name := codexEvalLabel("output.codex.eval.probe", p.Name)
	if p.Question != "" {
		name += "/" + p.Question
	}
	parts = append(parts, fmt.Sprintf("[%s] %s", codexEvalLabel("output.codex.eval.outcome", p.Outcome), name))
	if p.Model != "" {
		parts = append(parts, p.Model)
	}
	if p.HTTPStatus != 0 {
		parts = append(parts, fmt.Sprintf("HTTP=%d", p.HTTPStatus))
	}
	if p.StreamOutcome != "" {
		parts = append(parts, "stream="+p.StreamOutcome)
	}
	if p.Correct != nil {
		if *p.Correct {
			parts = append(parts, i18n.T("output.codex.eval.correct_yes"))
		} else {
			parts = append(parts, i18n.T("output.codex.eval.correct_no"))
		}
	}
	if p.TTFTMS != nil {
		parts = append(parts, fmt.Sprintf("ttft=%dms", *p.TTFTMS))
	}
	parts = append(parts, fmt.Sprintf("duration=%dms", p.DurationMS))
	if p.ServedModel != "" {
		parts = append(parts, "served="+p.ServedModel)
	}
	if len(p.EngineIDs) > 0 {
		parts = append(parts, "engine="+strings.Join(p.EngineIDs, ","))
	}
	if p.Usage.TotalTokens > 0 {
		parts = append(parts, fmt.Sprintf("tokens=%d", p.Usage.TotalTokens))
	}
	if p.ErrorCode != "" || p.ErrorType != "" || p.ErrorMessage != "" {
		code := p.ErrorCode
		if code == "" {
			code = p.ErrorType
		}
		errText := "error=" + code
		if p.ErrorMessage != "" {
			msg := p.ErrorMessage
			if len([]rune(msg)) > 100 {
				msg = string([]rune(msg)[:100]) + "..."
			}
			if code != "" {
				errText += ": "
			}
			errText += msg
		}
		parts = append(parts, errText)
	}
	return strings.Join(parts, " · ")
}

func init() {
	codexEvalCmd.Flags().StringVar(&codexEvalModel, "model", "", i18n.T("flag.model"))
	codexEvalCmd.Flags().BoolVar(&codexEvalDeep, "deep", false, i18n.T("flag.deep"))
	codexEvalCmd.Flags().BoolVar(&codexEvalYes, "yes", false, i18n.T("flag.yes"))
	codexCmd.AddCommand(codexEvalCmd)
}
