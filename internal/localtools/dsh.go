package localtools

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/emmmdty/token-usage/internal/config"
	"github.com/emmmdty/token-usage/internal/provider"
	"go.yaml.in/yaml/v3"
)

type dshRecord struct {
	Kind    string         `yaml:"kind"`
	Payload map[string]any `yaml:"payload"`
}

type dshCredentials struct {
	Version int                  `yaml:"version"`
	Records map[string]dshRecord `yaml:"records"`
	Refs    map[string]string    `yaml:"refs"`
}

func scanDSH(homes []string) ([]Candidate, []string) {
	var (
		out  []Candidate
		diag []string
	)
	for _, home := range homes {
		for _, dshHome := range dshHomes(home) {
			path := filepath.Join(dshHome, ".credentials.yaml")
			creds, err := readDSHCredentials(path)
			if err != nil {
				continue
			}
			for name, value := range creds.Refs {
				if value == "" || strings.HasPrefix(value, "enc:") {
					continue
				}
				target, ok, reason := mapDSHRef(name)
				c := Candidate{
					Tool:       "dsh",
					ToolLabel:  "DSH",
					Target:     target,
					SourcePath: path,
					LocalRef:   "ref:" + name,
					LocalHome:  home,
					Secret:     value,
					Kind:       KindAPIKey,
					Supported:  ok,
					Reason:     reason,
				}
				if ok {
					out = append(out, c)
				} else if reason != "" {
					out = append(out, c)
				}
			}
			for key, record := range creds.Records {
				if record.Kind != "grant" {
					continue
				}
				token, _ := record.Payload["token"].(string)
				if token == "" || !strings.Contains(key, "deepseek-account-platform") {
					continue
				}
				out = append(out, Candidate{
					Tool:       "dsh",
					ToolLabel:  "DSH",
					Target:     customTarget("deepseek-dsh", "deepseek-dsh", provider.EndpointDeepSeekPlatform, "payg", "china"),
					SourcePath: path,
					LocalRef:   "record:" + key,
					LocalHome:  home,
					Secret:     token,
					Kind:       KindPlatform,
					Supported:  true,
				})
			}
			_ = diag
		}
	}
	return out, diag
}

func dshHomes(home string) []string {
	var homes []string
	if env := os.Getenv("DSH_HOME"); env != "" && sameHome(home) {
		homes = append(homes, env)
	}
	homes = append(homes, filepath.Join(home, ".dsh"))
	return dedupeStrings(homes)
}

func readDSHCredentials(path string) (*dshCredentials, error) {
	data, err := readLocalToolFile(path)
	if err != nil {
		return nil, err
	}
	var creds dshCredentials
	if err := yaml.Unmarshal(data, &creds); err != nil {
		return nil, err
	}
	return &creds, nil
}

func mapDSHRef(name string) (Target, bool, string) {
	upper := strings.ToUpper(name)
	switch {
	case upper == "OPENCODE_GO_API_KEY":
		return Target{Preset: true, ProviderID: "opencode"}, true, ""
	case strings.Contains(upper, "DEEPSEEK") && strings.HasSuffix(upper, "_API_KEY"):
		return customTarget("deepseek", "deepseek", provider.EndpointDeepSeek, "payg", ""), true, ""
	case strings.Contains(upper, "MINIMAX"):
		if strings.Contains(upper, "CN") || strings.Contains(upper, "CHINA") {
			return customTarget("minimax-cn", "minimax", provider.EndpointMiniMaxChina, "token-plan", "china"), true, ""
		}
		return customTarget("minimax-global", "minimax", provider.EndpointMiniMaxGlobal, "token-plan", "global"), true, ""
	case strings.Contains(upper, "KIMI") && (strings.Contains(upper, "CODING") || strings.Contains(upper, "CODE")):
		return customTarget("kimi", "kimi", provider.EndpointKimi, "token-plan", ""), true, ""
	case strings.Contains(upper, "MOONSHOT"):
		if strings.Contains(upper, "GLOBAL") || strings.Contains(upper, "AI") {
			return customTarget("moonshot-global", "moonshot", provider.EndpointMoonshotGlobal, "payg", "global"), true, ""
		}
		return customTarget("moonshot-cn", "moonshot", provider.EndpointMoonshotChina, "payg", "china"), true, ""
	case strings.Contains(upper, "ZAI") || strings.Contains(upper, "ZHIPU") || strings.Contains(upper, "BIGMODEL"):
		if strings.Contains(upper, "GLOBAL") {
			return customTarget("glm-global", "zai-glm", provider.EndpointZaiGlobal, "token-plan", "global"), true, ""
		}
		return customTarget("glm-cn", "zai-glm", provider.EndpointZaiChina, "token-plan", "china"), true, ""
	case strings.Contains(upper, "OPENROUTER"):
		return customTarget("openrouter", "openrouter", provider.EndpointOpenRouter, "payg", ""), true, ""
	case strings.Contains(upper, "SILICONFLOW"):
		return customTarget("siliconflow-cn", "siliconflow", provider.EndpointSiliconFlowChina, "payg", "china"), true, ""
	case strings.Contains(upper, "ANTHROPIC"):
		return Target{}, false, "Anthropic API keys cannot query Claude subscription quota; use the Claude Code local login"
	case strings.Contains(upper, "OPENAI"):
		return Target{}, false, "OpenAI API keys cannot query Codex subscription quota; use the Codex local login"
	}
	return Target{}, false, ""
}

func resolveDSH(acc config.Account) (string, Kind, error) {
	home := acc.LocalHome
	if home == "" {
		home, _ = os.UserHomeDir()
	}
	var lastErr error
	for _, dshHome := range dshHomes(home) {
		creds, err := readDSHCredentials(filepath.Join(dshHome, ".credentials.yaml"))
		if err != nil {
			lastErr = err
			continue
		}
		ref := acc.LocalRef
		if strings.HasPrefix(ref, "ref:") {
			name := strings.TrimPrefix(ref, "ref:")
			if value := creds.Refs[name]; value != "" {
				if strings.HasPrefix(value, "enc:") {
					lastErr = fmt.Errorf("DSH credential reference %q is encrypted and cannot be used directly", name)
					continue
				}
				return value, KindAPIKey, nil
			}
			// The same login can live in a later DSH home (for example
			// DSH_HOME plus ~/.dsh); keep looking instead of failing on the
			// first credentials file that lacks this ref.
			lastErr = fmt.Errorf("DSH credential reference %q no longer exists", name)
			continue
		}
		if strings.HasPrefix(ref, "record:") {
			key := strings.TrimPrefix(ref, "record:")
			record, ok := creds.Records[key]
			if !ok {
				lastErr = fmt.Errorf("DSH credential record %q no longer exists", key)
				continue
			}
			if token, _ := record.Payload["token"].(string); token != "" {
				return token, KindPlatform, nil
			}
			lastErr = fmt.Errorf("DSH credential record %q has no token", key)
			continue
		}
	}
	if lastErr != nil {
		return "", "", lastErr
	}
	return "", "", fmt.Errorf("DSH credentials not found")
}
