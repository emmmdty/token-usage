package cmd

import (
	"bufio"
	"fmt"
	"sort"
	"strings"

	"github.com/emmmdty/token-usage/internal/config"
	"github.com/emmmdty/token-usage/internal/display"
	"github.com/emmmdty/token-usage/internal/i18n"
	"github.com/emmmdty/token-usage/internal/provider"
)

// providerTemplate is a selectable custom-provider preset: it fills in the
// query implementation and base URL so users do not have to know them.
type providerTemplate struct {
	ID         string
	Vendor     string
	Mode       providerMode
	Region     providerRegion
	QueryType  string
	BaseURL    string
	KeyHintKey string
}

// DisplayName is the qualified name used when the mode is not already clear
// from a section heading (account pickers, removal prompts, JSON).
func (t providerTemplate) DisplayName() string {
	name := t.Vendor
	switch t.Mode {
	case providerModeTokenPlan:
		name += " · " + i18n.T("provider.mode.token_plan.short")
	case providerModePayG:
		name += " · " + i18n.T("provider.mode.payg.short")
	}
	if region := t.Region.suffix(); region != "" {
		name += region
	}
	return name
}

// ShortName is the vendor name shown inside a mode section, where repeating
// "Token Plan" or "Pay-as-you-go" on every row is noise.
func (t providerTemplate) ShortName() string {
	name := t.Vendor
	if region := t.Region.suffix(); region != "" {
		name += region
	}
	return name
}

// SortKey is language-independent, so 国内/国际 labels do not change
// the alphabetical order when the UI language switches.
func (t providerTemplate) SortKey() string {
	key := t.Vendor
	if t.Region != providerRegionNone {
		key += " " + string(t.Region)
	}
	return key
}

// Common token-plan and pay-as-you-go providers, domestic and international.
// Token-plan templates intentionally come first; menus group by Mode.
var customProviderTemplates = []providerTemplate{
	{ID: "glm-global", Vendor: "Z.ai GLM", Mode: providerModeTokenPlan, Region: providerRegionGlobal, QueryType: "zai-glm", BaseURL: provider.EndpointZaiGlobal, KeyHintKey: "provider.key_hint.zai_glm"},
	{ID: "glm-cn", Vendor: "Z.ai GLM", Mode: providerModeTokenPlan, Region: providerRegionChina, QueryType: "zai-glm", BaseURL: provider.EndpointZaiChina, KeyHintKey: "provider.key_hint.zai_glm"},
	{ID: "kimi", Vendor: "Kimi", Mode: providerModeTokenPlan, QueryType: "kimi", BaseURL: provider.EndpointKimi, KeyHintKey: "provider.key_hint.kimi_token_plan"},
	{ID: "minimax-global", Vendor: "MiniMax", Mode: providerModeTokenPlan, Region: providerRegionGlobal, QueryType: "minimax", BaseURL: provider.EndpointMiniMaxGlobal, KeyHintKey: "provider.key_hint.minimax_token_plan"},
	{ID: "minimax-cn", Vendor: "MiniMax", Mode: providerModeTokenPlan, Region: providerRegionChina, QueryType: "minimax", BaseURL: provider.EndpointMiniMaxChina, KeyHintKey: "provider.key_hint.minimax_token_plan"},
	{ID: "minimax-api", Vendor: "MiniMax", Mode: providerModePayG, Region: providerRegionChina, QueryType: "minimax-balance", BaseURL: provider.EndpointMiniMaxBalance, KeyHintKey: "provider.key_hint.minimax_payg"},
	{ID: "deepseek", Vendor: "DeepSeek", Mode: providerModePayG, QueryType: "deepseek", BaseURL: provider.EndpointDeepSeek, KeyHintKey: "provider.key_hint.deepseek"},
	{ID: "moonshot-cn", Vendor: "Moonshot", Mode: providerModePayG, Region: providerRegionChina, QueryType: "moonshot", BaseURL: provider.EndpointMoonshotChina, KeyHintKey: "provider.key_hint.moonshot"},
	{ID: "moonshot-global", Vendor: "Moonshot", Mode: providerModePayG, Region: providerRegionGlobal, QueryType: "moonshot", BaseURL: provider.EndpointMoonshotGlobal, KeyHintKey: "provider.key_hint.moonshot"},
	{ID: "openrouter", Vendor: "OpenRouter", Mode: providerModePayG, QueryType: "openrouter", BaseURL: provider.EndpointOpenRouter, KeyHintKey: "provider.key_hint.openrouter"},
	{ID: "siliconflow-cn", Vendor: "SiliconFlow", Mode: providerModePayG, Region: providerRegionChina, QueryType: "siliconflow", BaseURL: provider.EndpointSiliconFlowChina, KeyHintKey: "provider.key_hint.siliconflow"},
	{ID: "siliconflow-global", Vendor: "SiliconFlow", Mode: providerModePayG, Region: providerRegionGlobal, QueryType: "siliconflow", BaseURL: provider.EndpointSiliconFlowGlobal, KeyHintKey: "provider.key_hint.siliconflow"},
}

// legacyTemplateDisplayNames maps the names written by older releases to the
// template they belonged to, so an upgrade rewrites the label everywhere
// without touching the user's config file.
var legacyTemplateDisplayNames = map[string]string{
	"Z.ai GLM (Global)":            "glm-global",
	"Z.ai GLM (China)":             "glm-cn",
	"Kimi (Coding Plan)":           "kimi",
	"MiniMax M Plan (Global)":      "minimax-global",
	"MiniMax M Plan (China)":       "minimax-cn",
	"MiniMax API (China, Balance)": "minimax-api",
	"DeepSeek (Balance)":           "deepseek",
	"Moonshot / Kimi API (China)":  "moonshot-cn",
	"Moonshot / Kimi API (Global)": "moonshot-global",
	"OpenRouter":                   "openrouter",
	"SiliconFlow (China)":          "siliconflow-cn",
	"SiliconFlow (Global)":         "siliconflow-global",
}

func isLegacyTemplateName(name string) bool {
	_, ok := legacyTemplateDisplayNames[name]
	return ok
}

// customNameIsCustom reports whether DisplayName was set by the user rather
// than inherited from an old template. Legacy names are replaced at render
// time so configs need no migration.
func customNameIsCustom(name string) bool {
	return name != "" && !isLegacyTemplateName(name)
}

func customTemplate(c config.CustomProvider, id string) (providerTemplate, bool) {
	if t, ok := findTemplate(c.QueryType, c.BaseURL); ok {
		return t, true
	}
	if t, ok := findTemplateByID(id); ok && t.QueryType == c.QueryType {
		return t, true
	}
	return providerTemplate{}, false
}

func templateLabel(t providerTemplate) string {
	return fmt.Sprintf("%s [%s]", t.DisplayName(), t.ID)
}

func customBaseURLOption() string {
	return i18n.T("prompt.provider_template_custom")
}

// pickProviderTemplate shows the built-in template menu.
func pickProviderTemplate(reader *bufio.Reader, title string) (providerTemplate, error) {
	templates := append([]providerTemplate{}, customProviderTemplates...)
	sort.SliceStable(templates, func(i, j int) bool {
		if templates[i].Mode.rank() != templates[j].Mode.rank() {
			return templates[i].Mode.rank() < templates[j].Mode.rank()
		}
		a, b := strings.ToLower(templates[i].SortKey()), strings.ToLower(templates[j].SortKey())
		if a != b {
			return a < b
		}
		return strings.ToLower(templates[i].DisplayName()) < strings.ToLower(templates[j].DisplayName())
	})

	sections := make([]selectSection, 0, len(providerModes))
	for _, mode := range providerModes {
		var items []selectItem
		for i, t := range templates {
			if t.Mode == mode {
				items = append(items, selectItem{Label: templateLabel(t), Value: i})
			}
		}
		if len(items) > 0 {
			sections = append(sections, selectSection{Mode: mode, Title: mode.heading(), Items: items})
		}
	}
	// The manual OpenAI-compatible option belongs at the end, under "Other".
	custom := customBaseURLOption()
	sections = appendSectionItem(sections, providerModeOther, selectItem{Label: custom, Value: len(templates)})

	idx, err := promptSelectSections(reader, title, sections)
	if err != nil {
		return providerTemplate{}, err
	}
	if idx == len(templates) {
		base, err := promptInput(reader, i18n.T("prompt.base_url"))
		if err != nil {
			return providerTemplate{}, err
		}
		return providerTemplate{QueryType: "openai-compatible", BaseURL: strings.TrimSuffix(base, "/")}, nil
	}
	t := templates[idx]
	t.BaseURL = strings.TrimSuffix(t.BaseURL, "/")
	return t, nil
}

func appendSectionItem(sections []selectSection, mode providerMode, item selectItem) []selectSection {
	for i := range sections {
		if sections[i].Mode == mode {
			sections[i].Items = append(sections[i].Items, item)
			return sections
		}
	}
	return append(sections, selectSection{Mode: mode, Title: mode.heading(), Items: []selectItem{item}})
}

// resolveProviderDefinition uses explicit flags when given, otherwise asks
// the user to pick a template. Base URLs are selected, not typed, unless the
// user explicitly picks the "other" option.
func resolveProviderDefinition(reader *bufio.Reader, queryType, baseURL string) (providerTemplate, error) {
	if queryType == "" && baseURL == "" {
		if !stdinIsTerminal() {
			return providerTemplate{}, nonInteractiveTargetError([]string{"--query-type <type>", "--base-url <url>"})
		}
		return pickProviderTemplate(reader, i18n.T("prompt.provider_template"))
	}

	qt := queryType
	if qt == "" {
		opts := append([]string{}, provider.BuiltinKeyQueries...)
		if !stdinIsTerminal() {
			return providerTemplate{}, nonInteractiveTargetError(opts)
		}
		idx, err := promptSelect(reader, i18n.T("prompt.query_impl"), opts)
		if err != nil {
			return providerTemplate{}, err
		}
		qt = opts[idx]
	}
	if _, ok := provider.LookupKeyQuery(qt); !ok {
		return providerTemplate{}, fmt.Errorf("%s", i18n.T("error.provider.unknown_query_type", qt, strings.Join(provider.BuiltinKeyQueries, ", ")))
	}

	if baseURL != "" {
		baseURL = strings.TrimSuffix(baseURL, "/")
		if t, ok := findTemplate(qt, baseURL); ok {
			return t, nil
		}
		return providerTemplate{QueryType: qt, BaseURL: baseURL, Mode: queryTypeMode(qt)}, nil
	}

	var matches []providerTemplate
	for _, t := range customProviderTemplates {
		if t.QueryType == qt {
			matches = append(matches, t)
		}
	}
	if len(matches) > 0 {
		options := make([]string, 0, len(matches)+1)
		for _, t := range matches {
			options = append(options, templateLabel(t))
		}
		options = append(options, customBaseURLOption())
		if !stdinIsTerminal() {
			return providerTemplate{}, nonInteractiveTargetError([]string{"--base-url <url>"})
		}
		idx, err := promptSelect(reader, i18n.T("prompt.provider_base_url"), options)
		if err != nil {
			return providerTemplate{}, err
		}
		if idx < len(matches) {
			return matches[idx], nil
		}
	}

	if !stdinIsTerminal() {
		return providerTemplate{}, nonInteractiveTargetError([]string{"--base-url <url>"})
	}
	base, err := promptInput(reader, i18n.T("prompt.base_url"))
	if err != nil {
		return providerTemplate{}, err
	}
	return providerTemplate{QueryType: qt, BaseURL: strings.TrimSuffix(base, "/"), Mode: queryTypeMode(qt)}, nil
}

func findTemplate(queryType, baseURL string) (providerTemplate, bool) {
	baseURL = strings.TrimSuffix(baseURL, "/")
	for _, t := range customProviderTemplates {
		if t.QueryType == queryType && strings.EqualFold(strings.TrimSuffix(t.BaseURL, "/"), baseURL) {
			return t, true
		}
	}
	return providerTemplate{}, false
}

func findTemplateByID(id string) (providerTemplate, bool) {
	for _, t := range customProviderTemplates {
		if t.ID == id {
			return t, true
		}
	}
	return providerTemplate{}, false
}

// templateConfigured reports whether an equivalent provider already exists,
// identified by suggested id or by the same query implementation + base URL.
func templateConfigured(cfg *config.Config, t providerTemplate) bool {
	if _, ok := cfg.Providers[t.ID]; ok {
		return true
	}
	if _, ok := cfg.Custom[t.ID]; ok {
		return true
	}
	_, ok := findEquivalentProvider(cfg, t)
	return ok
}

// findEquivalentProvider locates an existing custom provider with the same
// query implementation and base URL, regardless of its id. This keeps
// explicit commands from creating a duplicate after a template id changes.
func findEquivalentProvider(cfg *config.Config, t providerTemplate) (string, bool) {
	for id, c := range cfg.Custom {
		if c.QueryType == t.QueryType && strings.EqualFold(
			strings.TrimSuffix(c.BaseURL, "/"), strings.TrimSuffix(t.BaseURL, "/")) {
			return id, true
		}
	}
	return "", false
}

// availableTemplatesForAdd returns templates that are not configured yet,
// sorted by mode (Coding Plan, Token Plan, pay-as-you-go, other), then by vendor name.
func availableTemplatesForAdd(cfg *config.Config) []providerTemplate {
	var out []providerTemplate
	for _, t := range customProviderTemplates {
		if templateConfigured(cfg, t) {
			continue
		}
		out = append(out, t)
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].Mode.rank() != out[j].Mode.rank() {
			return out[i].Mode.rank() < out[j].Mode.rank()
		}
		a, b := strings.ToLower(out[i].SortKey()), strings.ToLower(out[j].SortKey())
		if a != b {
			return a < b
		}
		return strings.ToLower(out[i].DisplayName()) < strings.ToLower(out[j].DisplayName())
	})
	return out
}

// configuredProviderIDs returns every preset and custom provider id, sorted
// by display name (case-insensitive). Grouped views call groupProviderIDs.
func configuredProviderIDs(cfg *config.Config) []string {
	ids := make([]string, 0, len(cfg.Providers)+len(cfg.Custom))
	for id := range cfg.Providers {
		ids = append(ids, id)
	}
	for id := range cfg.Custom {
		ids = append(ids, id)
	}
	sort.SliceStable(ids, func(i, j int) bool {
		a, b := strings.ToLower(providerSortKey(cfg, ids[i])), strings.ToLower(providerSortKey(cfg, ids[j]))
		if a != b {
			return a < b
		}
		return ids[i] < ids[j]
	})
	return ids
}

// providerDisplayName resolves the qualified human name of an existing
// provider. A custom provider without a stored display name inherits the
// matching template's current name (e.g. an old "minimax" entry becomes
// "MiniMax · Token Plan (China)").
func providerDisplayName(cfg *config.Config, id string) string {
	if c, ok := cfg.Custom[id]; ok {
		if t, ok := customTemplate(c, id); ok && !customNameIsCustom(c.DisplayName) {
			return display.SanitizeControl(t.DisplayName())
		}
		if c.DisplayName != "" {
			return display.SanitizeControl(c.DisplayName)
		}
		if name := defaultCustomDisplayName(c.QueryType); name != "" {
			return display.SanitizeControl(name)
		}
		return display.SanitizeControl(id)
	}
	accounts, _, _ := cfg.FindProvider(id)
	return display.SanitizeControl(presetDisplayName(id, planOf(accounts, defaultAccountFor(cfg, id))))
}

// providerLabel renders a provider for interactive menus.
func providerLabel(cfg *config.Config, id string) string {
	return fmt.Sprintf("%s [%s]", providerDisplayName(cfg, id), id)
}

// configuredProviderLabel marks existing providers in the add menu, so a
// template that creates a new provider is not confused with one that just
// adds another account.
func configuredProviderLabel(cfg *config.Config, id string) string {
	label := fmt.Sprintf("%s [%s] · %s", providerDisplayName(cfg, id), id, i18n.T("prompt.provider_configured"))
	enabled := false
	if p, ok := cfg.Providers[id]; ok {
		enabled = p.Enabled
	} else if c, ok := cfg.Custom[id]; ok {
		enabled = c.Enabled
	}
	if !enabled {
		label += " · " + i18n.T("output.provider.list.disabled")
	}
	return label
}

// promptProviderID asks for a provider id, offering the template's suggested
// id as the default.
func promptProviderID(reader *bufio.Reader, def string) (string, error) {
	if !stdinIsTerminal() {
		if def != "" {
			return def, nil
		}
		return "", nonInteractiveTargetError([]string{"<provider-id>"})
	}
	if def == "" {
		return promptInput(reader, i18n.T("prompt.provider_name"))
	}
	return promptInputDefault(reader, i18n.T("prompt.provider_id_default", def), def)
}
