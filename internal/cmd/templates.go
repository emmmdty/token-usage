package cmd

import (
	"bufio"
	"fmt"
	"sort"
	"strings"

	"github.com/emmmdty/token-usage/internal/config"
	"github.com/emmmdty/token-usage/internal/i18n"
	"github.com/emmmdty/token-usage/internal/provider"
)

// providerTemplate is a selectable custom-provider preset: it fills in the
// query implementation and base URL so users do not have to know them.
type providerTemplate struct {
	ID          string
	DisplayName string
	QueryType   string
	BaseURL     string
}

// Common coding-plan / balance providers, domestic and international.
var customProviderTemplates = []providerTemplate{
	{"glm-global", "Z.ai GLM (Global)", "zai-glm", "https://api.z.ai"},
	{"glm-cn", "Z.ai GLM (China)", "zai-glm", "https://open.bigmodel.cn"},
	{"kimi", "Kimi (Coding Plan)", "kimi", "https://api.kimi.com"},
	{"minimax-global", "MiniMax M Plan (Global)", "minimax", "https://api.minimax.io"},
	{"minimax-cn", "MiniMax M Plan (China)", "minimax", "https://api.minimaxi.com"},
	{"minimax-api", "MiniMax API (China, Balance)", "minimax-balance", "https://www.minimaxi.com"},
	{"deepseek", "DeepSeek (Balance)", "deepseek", "https://api.deepseek.com"},
	{"moonshot-cn", "Moonshot / Kimi API (China)", "moonshot", "https://api.moonshot.cn"},
	{"moonshot-global", "Moonshot / Kimi API (Global)", "moonshot", "https://api.moonshot.ai"},
	{"openrouter", "OpenRouter", "openrouter", "https://openrouter.ai/api/v1"},
	{"siliconflow-cn", "SiliconFlow (China)", "siliconflow", "https://api.siliconflow.cn"},
	{"siliconflow-global", "SiliconFlow (Global)", "siliconflow", "https://api.siliconflow.com"},
}

func templateLabel(t providerTemplate) string {
	return fmt.Sprintf("%s [%s]", t.DisplayName, t.ID)
}

func customBaseURLOption() string {
	return i18n.T("prompt.provider_template_custom")
}

// pickProviderTemplate shows the built-in template menu.
func pickProviderTemplate(reader *bufio.Reader, title string) (providerTemplate, error) {
	options := make([]string, 0, len(customProviderTemplates)+1)
	for _, t := range customProviderTemplates {
		options = append(options, templateLabel(t))
	}
	options = append(options, customBaseURLOption())

	idx, err := promptSelect(reader, title, options)
	if err != nil {
		return providerTemplate{}, err
	}
	if idx == len(customProviderTemplates) {
		base, err := promptInput(reader, i18n.T("prompt.base_url"))
		if err != nil {
			return providerTemplate{}, err
		}
		return providerTemplate{QueryType: "openai-compatible", BaseURL: strings.TrimSuffix(base, "/")}, nil
	}
	t := customProviderTemplates[idx]
	t.BaseURL = strings.TrimSuffix(t.BaseURL, "/")
	return t, nil
}

// resolveProviderDefinition uses explicit flags when given, otherwise asks
// the user to pick a template. Base URLs are selected, not typed, unless the
// user explicitly picks the "other" option.
func resolveProviderDefinition(reader *bufio.Reader, queryType, baseURL string) (providerTemplate, error) {
	if queryType == "" && baseURL == "" {
		return pickProviderTemplate(reader, i18n.T("prompt.provider_template"))
	}

	qt := queryType
	if qt == "" {
		opts := append([]string{}, provider.BuiltinKeyQueries...)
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
		return providerTemplate{QueryType: qt, BaseURL: baseURL}, nil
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
		idx, err := promptSelect(reader, i18n.T("prompt.provider_base_url"), options)
		if err != nil {
			return providerTemplate{}, err
		}
		if idx < len(matches) {
			return matches[idx], nil
		}
	}

	base, err := promptInput(reader, i18n.T("prompt.base_url"))
	if err != nil {
		return providerTemplate{}, err
	}
	return providerTemplate{QueryType: qt, BaseURL: strings.TrimSuffix(base, "/")}, nil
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
	for _, c := range cfg.Custom {
		if c.QueryType == t.QueryType && strings.EqualFold(
			strings.TrimSuffix(c.BaseURL, "/"), strings.TrimSuffix(t.BaseURL, "/")) {
			return true
		}
	}
	return false
}

// availableTemplatesForAdd returns templates that are not configured yet,
// sorted by display name (case-insensitive).
func availableTemplatesForAdd(cfg *config.Config) []providerTemplate {
	var out []providerTemplate
	for _, t := range customProviderTemplates {
		if templateConfigured(cfg, t) {
			continue
		}
		out = append(out, t)
	}
	sort.SliceStable(out, func(i, j int) bool {
		a, b := strings.ToLower(out[i].DisplayName), strings.ToLower(out[j].DisplayName)
		if a != b {
			return a < b
		}
		return out[i].ID < out[j].ID
	})
	return out
}

// configuredProviderIDs returns every preset and custom provider id, sorted
// by display name (case-insensitive) so local providers lead the menus.
func configuredProviderIDs(cfg *config.Config) []string {
	ids := make([]string, 0, len(cfg.Providers)+len(cfg.Custom))
	for id := range cfg.Providers {
		ids = append(ids, id)
	}
	for id := range cfg.Custom {
		ids = append(ids, id)
	}
	sort.SliceStable(ids, func(i, j int) bool {
		a, b := strings.ToLower(providerDisplayName(cfg, ids[i])), strings.ToLower(providerDisplayName(cfg, ids[j]))
		if a != b {
			return a < b
		}
		return ids[i] < ids[j]
	})
	return ids
}

// providerDisplayName resolves the human name of an existing provider. A
// custom provider without a stored display name inherits the matching
// template's name (e.g. an old "minimax" entry becomes "MiniMax M Plan
// (China)").
func providerDisplayName(cfg *config.Config, id string) string {
	if c, ok := cfg.Custom[id]; ok {
		if c.DisplayName != "" {
			return c.DisplayName
		}
		if t, ok := findTemplate(c.QueryType, c.BaseURL); ok {
			return t.DisplayName
		}
	}
	accounts, _, _ := cfg.FindProvider(id)
	return displayName(id, planOf(accounts, defaultAccountFor(cfg, id)), customPtr(cfg, id))
}

// providerLabel renders a provider for interactive menus.
func providerLabel(cfg *config.Config, id string) string {
	return fmt.Sprintf("%s [%s]", providerDisplayName(cfg, id), id)
}

// promptProviderID asks for a provider id, offering the template's suggested
// id as the default.
func promptProviderID(reader *bufio.Reader, def string) (string, error) {
	if def == "" {
		return promptInput(reader, i18n.T("prompt.provider_name"))
	}
	return promptInputDefault(reader, i18n.T("prompt.provider_id_default", def), def)
}
