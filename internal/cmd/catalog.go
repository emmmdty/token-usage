package cmd

import (
	"sort"
	"strings"

	"github.com/emmmdty/token-usage/internal/config"
	"github.com/emmmdty/token-usage/internal/i18n"
)

// providerMode is the commercial model behind a provider. Token-plan
// subscriptions come first everywhere: users looking for a plan they already
// pay for should not have to scroll past pay-as-you-go balances.
type providerMode string

const (
	providerModeCodingPlan providerMode = "coding-plan"
	providerModeTokenPlan  providerMode = "token-plan"
	providerModePayG       providerMode = "payg"
	providerModeOther      providerMode = "other"
)

// providerModes is the canonical display order.
var providerModes = []providerMode{providerModeCodingPlan, providerModeTokenPlan, providerModePayG, providerModeOther}

func (m providerMode) rank() int {
	switch m {
	case providerModeCodingPlan:
		return 0
	case providerModeTokenPlan:
		return 1
	case providerModePayG:
		return 2
	default:
		return 3
	}
}

func (m providerMode) label() string {
	switch m {
	case providerModeCodingPlan:
		return i18n.T("provider.mode.coding_plan")
	case providerModeTokenPlan:
		return i18n.T("provider.mode.token_plan")
	case providerModePayG:
		return i18n.T("provider.mode.payg")
	default:
		return i18n.T("provider.mode.other")
	}
}

func (m providerMode) heading() string {
	switch m {
	case providerModeCodingPlan:
		return i18n.T("provider.mode.coding_plan.heading")
	case providerModeTokenPlan:
		return i18n.T("provider.mode.token_plan.heading")
	case providerModePayG:
		return i18n.T("provider.mode.payg.heading")
	default:
		return i18n.T("provider.mode.other.heading")
	}
}

type providerRegion string

const (
	providerRegionNone   providerRegion = ""
	providerRegionChina  providerRegion = "china"
	providerRegionGlobal providerRegion = "global"
)

func (r providerRegion) label() string {
	switch r {
	case providerRegionChina:
		return i18n.T("provider.region.china")
	case providerRegionGlobal:
		return i18n.T("provider.region.global")
	default:
		return ""
	}
}

// suffix renders the region with typography that matches the language:
// full-width parentheses around Chinese labels, ASCII parentheses otherwise.
func (r providerRegion) suffix() string {
	label := r.label()
	if label == "" {
		return ""
	}
	if i18n.GetLanguage() == "zh" {
		return "（" + label + "）"
	}
	return " (" + label + ")"
}

// providerModeOf resolves the mode of an existing provider. Templates are
// matched by query implementation + base URL so old configs keep working
// without a schema change.
func providerModeOf(cfg *config.Config, id string) providerMode {
	if c, ok := cfg.Custom[id]; ok {
		if t, ok := findTemplate(c.QueryType, c.BaseURL); ok {
			return t.Mode
		}
		return queryTypeMode(c.QueryType)
	}
	switch id {
	case "volcengine", "bailian":
		return providerModeCodingPlan
	}
	return providerModeTokenPlan
}

func queryTypeMode(queryType string) providerMode {
	switch queryType {
	case "zai-glm", "kimi", "minimax":
		return providerModeTokenPlan
	case "minimax-balance", "deepseek", "deepseek-dsh", "moonshot", "siliconflow", "openrouter":
		return providerModePayG
	default:
		return providerModeOther
	}
}

// providerKeyHint explains which key belongs to this provider. The confusing
// pairs are Kimi subscription vs Moonshot API and MiniMax Token Plan vs
// MiniMax pay-as-you-go.
func providerKeyHint(cfg *config.Config, id string) string {
	c, ok := cfg.Custom[id]
	if !ok {
		return ""
	}
	t, ok := customTemplate(c, id)
	if !ok || t.KeyHintKey == "" {
		return ""
	}
	return i18n.T(t.KeyHintKey)
}

// accountSourceLabel distinguishes a custom API key read from opencode's
// local auth.json from a native OAuth/CLI login. Both use source=local, but
// calling a Kimi/MiniMax subscription key "local login" is misleading.
func accountSourceLabel(acc config.Account) string {
	if acc.Source == config.SourceLocal && acc.OpencodeAuth != "" {
		return i18n.T("output.account.list.source_opencode_auth")
	}
	if acc.Source == config.SourceLocal && acc.LocalTool != "" {
		return i18n.T("output.account.list.source_local_tool", localToolLabel(acc.LocalTool))
	}
	return sourceLabel(acc.Source)
}

func localToolLabel(tool string) string {
	switch tool {
	case "opencode":
		return "OpenCode"
	case "dsh":
		return "DSH"
	case "mcode":
		return "MiniMax Code"
	case "zcode":
		return "ZCode"
	case "kimi-code":
		return "Kimi Code"
	default:
		return tool
	}
}

// sourceLabel turns config source ids into user-facing labels.
func sourceLabel(source string) string {
	if source == "" {
		source = config.SourceManual
	}
	switch source {
	case config.SourceManual:
		return i18n.T("output.account.list.source_manual")
	case config.SourceLocal:
		return i18n.T("output.account.list.source_local")
	case config.SourceArkcli:
		return i18n.T("output.account.list.source_arkcli")
	case config.SourceCLI:
		return i18n.T("output.account.list.source_cli")
	default:
		return source
	}
}

// providerShortName is what tables show: vendor plus region, without the
// mode suffix (the mode is already a section heading). Kimi and MiniMax are
// shown by name, never as KCP/MMP abbreviations.
func providerShortName(cfg *config.Config, id string) string {
	if c, ok := cfg.Custom[id]; ok {
		if t, ok := customTemplate(c, id); ok && !customNameIsCustom(c.DisplayName) {
			return t.ShortName()
		}
		if c.DisplayName != "" {
			return c.DisplayName
		}
		if name := defaultCustomDisplayName(c.QueryType); name != "" {
			return name
		}
		return id
	}
	accounts, _, _ := cfg.FindProvider(id)
	return presetShortName(id, planOf(accounts, defaultAccountFor(cfg, id)))
}

// providerSortKey is the language-independent key used for alphabetical
// ordering. Chinese UI labels such as 火山引擎 otherwise sort by codepoint;
// the brand name "Volcano Engine" keeps every view in a predictable order.
func providerSortKey(cfg *config.Config, id string) string {
	if c, ok := cfg.Custom[id]; ok {
		if t, ok := customTemplate(c, id); ok && !customNameIsCustom(c.DisplayName) {
			key := t.Vendor
			if t.Region != providerRegionNone {
				key += " " + string(t.Region)
			}
			return key
		}
		if c.DisplayName != "" {
			return c.DisplayName
		}
		if name := defaultCustomDisplayName(c.QueryType); name != "" {
			return name
		}
		return id
	}
	switch id {
	case "opencode":
		return "OpenCode Go"
	case "claude":
		return "Claude"
	case "codex":
		return "Codex"
	case "antigravity":
		return "Gemini"
	case "volcengine":
		return "Volcano Engine"
	case "bailian":
		return "Alibaba Bailian"
	}
	return id
}

// providerGroup is one section of providers, always ordered Token Plan then
// pay-as-you-go then other.
type providerGroup struct {
	Mode providerMode
	IDs  []string
}

// groupProviderIDs groups and sorts ids by mode, then by the vendor name
// users actually see. It is used by `ls`, `provider list` and the quota
// table so every view uses the same order.
func groupProviderIDs(cfg *config.Config, ids []string) []providerGroup {
	byMode := map[providerMode][]string{}
	for _, id := range ids {
		m := providerModeOf(cfg, id)
		byMode[m] = append(byMode[m], id)
	}
	out := make([]providerGroup, 0, len(providerModes))
	for _, mode := range providerModes {
		list := byMode[mode]
		if len(list) == 0 {
			continue
		}
		sort.SliceStable(list, func(i, j int) bool {
			an, bn := strings.ToLower(providerSortKey(cfg, list[i])), strings.ToLower(providerSortKey(cfg, list[j]))
			if an != bn {
				return an < bn
			}
			af, bf := strings.ToLower(providerDisplayName(cfg, list[i])), strings.ToLower(providerDisplayName(cfg, list[j]))
			if af != bf {
				return af < bf
			}
			return list[i] < list[j]
		})
		out = append(out, providerGroup{Mode: mode, IDs: list})
	}
	return out
}
