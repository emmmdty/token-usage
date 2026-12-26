package localtools

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/emmmdty/token-usage/internal/config"
	"github.com/emmmdty/token-usage/internal/provider"
)

type zcodeProviderKey struct {
	ID       string
	Name     string
	BaseURL  string
	APIKey   string
	Source   string
	Provider string // legacy | personal
}

func scanZCode(homes []string) ([]Candidate, []string) {
	var (
		out  []Candidate
		diag []string
	)
	for _, home := range homes {
		for _, base := range zcodeBaseDirs(home) {
			providers, err := readZCodeProviders(base)
			if err != nil {
				continue
			}
			for _, p := range providers {
				if p.APIKey == "" {
					continue
				}
				target, ok := mapZCodeProvider(p)
				c := Candidate{
					Tool:        "zcode",
					ToolLabel:   "ZCode",
					Target:      target,
					SourcePath:  filepath.Join(base, p.Source),
					LocalRef:    "zcode:" + p.Provider + ":" + p.ID,
					LocalHome:   home,
					AccountHint: zcodeHint(p),
					Secret:      p.APIKey,
					Kind:        KindAPIKey,
					Supported:   ok,
				}
				if !ok {
					c.Reason = "ZCode provider has no quota query; configure a Z.ai GLM Coding Plan provider"
				}
				out = append(out, c)
			}
			// The desktop login is encrypted with the OS keyring in current
			// builds. Surface it so users know why no account was imported.
			credPath := filepath.Join(base, "v2", "credentials.json")
			if data, err := readLocalToolFile(credPath); err == nil && len(data) > 0 {
				diag = append(diag, "ZCode: OAuth credentials found but encrypted; use a Coding Plan API key or `zcode login` with an API key")
			}
		}
	}
	return out, diag
}

func zcodeBaseDirs(home string) []string {
	var dirs []string
	if env := os.Getenv("ZCODE_DATA_BASE_DIR"); env != "" && sameHome(home) {
		dirs = append(dirs, filepath.Join(env, ".zcode"))
		dirs = append(dirs, env)
	}
	dirs = append(dirs, filepath.Join(home, ".zcode"))
	return dedupeStrings(dirs)
}

func readZCodeProviders(base string) ([]zcodeProviderKey, error) {
	var out []zcodeProviderKey
	// Current CLI/desktop personal provider file.
	personal := filepath.Join(base, "v2", "provider_config.json")
	if data, err := readLocalToolFile(personal); err == nil {
		var doc struct {
			Config struct {
				ProviderConfigRules struct {
					ProviderRules []struct {
						ProviderID   string `json:"providerId"`
						ProviderName string `json:"providerName"`
						Config       struct {
							Access struct {
								Type   string `json:"type"`
								APIKey string `json:"apiKey"`
							} `json:"access"`
							API struct {
								Type    string `json:"type"`
								BaseURL string `json:"baseUrl"`
							} `json:"api"`
						} `json:"config"`
					} `json:"providerRules"`
				} `json:"providerConfigRules"`
			} `json:"config"`
		}
		if json.Unmarshal(data, &doc) == nil {
			for _, rule := range doc.Config.ProviderConfigRules.ProviderRules {
				if rule.Config.Access.APIKey == "" {
					continue
				}
				out = append(out, zcodeProviderKey{
					ID:       rule.ProviderID,
					Name:     rule.ProviderName,
					BaseURL:  rule.Config.API.BaseURL,
					APIKey:   rule.Config.Access.APIKey,
					Source:   filepath.Join("v2", "provider_config.json"),
					Provider: "personal",
				})
			}
		}
	}

	// Legacy CLI config.json.
	legacy := filepath.Join(base, "cli", "config.json")
	if data, err := readLocalToolFile(legacy); err == nil {
		var doc struct {
			Provider map[string]struct {
				Name    string `json:"name"`
				Options struct {
					APIKey  string `json:"apiKey"`
					BaseURL string `json:"baseURL"`
				} `json:"options"`
			} `json:"provider"`
		}
		if json.Unmarshal(data, &doc) == nil {
			for id, p := range doc.Provider {
				if p.Options.APIKey == "" {
					continue
				}
				out = append(out, zcodeProviderKey{
					ID:       id,
					Name:     p.Name,
					BaseURL:  p.Options.BaseURL,
					APIKey:   p.Options.APIKey,
					Source:   filepath.Join("cli", "config.json"),
					Provider: "legacy",
				})
			}
		}
	}
	return out, nil
}

func mapZCodeProvider(p zcodeProviderKey) (Target, bool) {
	joined := strings.ToLower(p.ID + " " + p.Name + " " + p.BaseURL)
	switch {
	case strings.Contains(joined, "api.z.ai"):
		return customTarget("glm-global", "zai-glm", provider.EndpointZaiGlobal, "token-plan", "global"), true
	case strings.Contains(joined, "bigmodel.cn") || strings.Contains(joined, "open.bigmodel.cn"):
		return customTarget("glm-cn", "zai-glm", provider.EndpointZaiChina, "token-plan", "china"), true

	case strings.Contains(joined, "bigmodel"), strings.Contains(joined, "zhipu"), strings.Contains(joined, "zai"), strings.Contains(joined, "glm"):
		return customTarget("glm-cn", "zai-glm", provider.EndpointZaiChina, "token-plan", "china"), true
	}
	if p.BaseURL != "" {
		return customTarget("zcode-"+sanitizeID(p.ID), "openai-compatible", strings.TrimSuffix(p.BaseURL, "/"), "payg", ""), true
	}
	return Target{}, false
}

func zcodeHint(p zcodeProviderKey) string {
	name := strings.TrimSpace(p.Name)
	if name != "" && !strings.EqualFold(name, p.ID) && !strings.Contains(strings.ToLower(name), "zcode") {
		return name
	}
	return ""
}

func resolveZCode(acc config.Account) (string, Kind, error) {
	home := acc.LocalHome
	if home == "" {
		home, _ = os.UserHomeDir()
	}
	parts := strings.SplitN(strings.TrimPrefix(acc.LocalRef, "zcode:"), ":", 2)
	if len(parts) != 2 {
		return "", "", fmt.Errorf("invalid ZCode reference %q", acc.LocalRef)
	}
	for _, base := range zcodeBaseDirs(home) {
		providers, err := readZCodeProviders(base)
		if err != nil {
			continue
		}
		for _, p := range providers {
			if p.Provider == parts[0] && p.ID == parts[1] {
				return p.APIKey, KindAPIKey, nil
			}
		}
	}
	return "", "", fmt.Errorf("ZCode provider key %q no longer exists", acc.LocalRef)
}

func sanitizeID(id string) string {
	id = strings.ToLower(strings.TrimSpace(id))
	id = strings.NewReplacer("/", "-", " ", "-", ":", "-", ".", "-").Replace(id)
	if id == "" {
		return "provider"
	}
	return id
}
