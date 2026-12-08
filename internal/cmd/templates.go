package cmd

import (
	"bufio"
	"fmt"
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
	{"glm", "Z.ai GLM (Coding Plan)", "zai-glm", "https://api.z.ai"},
	{"glm-cn", "Z.ai GLM / BigModel (China)", "zai-glm", "https://open.bigmodel.cn"},
	{"kimi", "Kimi (Coding Plan)", "kimi", "https://api.kimi.com"},
	{"minimax", "MiniMax M Plan (Global)", "minimax", "https://api.minimax.io"},
	{"minimax-cn", "MiniMax M Plan (China)", "minimax", "https://api.minimaxi.com"},
	{"deepseek", "DeepSeek (balance)", "deepseek", "https://api.deepseek.com"},
	{"moonshot", "Moonshot / Kimi API (China balance)", "moonshot", "https://api.moonshot.cn"},
	{"moonshot-global", "Moonshot / Kimi API (Global balance)", "moonshot", "https://api.moonshot.ai"},
	{"openrouter", "OpenRouter (credits)", "openrouter", "https://openrouter.ai/api/v1"},
	{"siliconflow", "SiliconFlow (China balance)", "siliconflow", "https://api.siliconflow.cn"},
	{"siliconflow-global", "SiliconFlow (Global balance)", "siliconflow", "https://api.siliconflow.com"},
}

func templateLabel(t providerTemplate) string {
	return fmt.Sprintf("%s  (%s)", t.DisplayName, t.BaseURL)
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

// availableTemplatesForAdd returns templates whose suggested provider id is
// not configured yet. Existing providers are offered separately.
func availableTemplatesForAdd(cfg *config.Config) []providerTemplate {
	var out []providerTemplate
	for _, t := range customProviderTemplates {
		if _, ok := cfg.Providers[t.ID]; ok {
			continue
		}
		if _, ok := cfg.Custom[t.ID]; ok {
			continue
		}
		out = append(out, t)
	}
	return out
}

// promptProviderID asks for a provider id, offering the template's suggested
// id as the default.
func promptProviderID(reader *bufio.Reader, def string) (string, error) {
	if def == "" {
		return promptInput(reader, i18n.T("prompt.provider_name"))
	}
	return promptInputDefault(reader, i18n.T("prompt.provider_id_default", def), def)
}
