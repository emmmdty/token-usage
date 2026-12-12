package localtools

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"

	"github.com/emmmdty/token-usage/internal/config"
)

// scanClaude and scanCodex discover the official CLI logins. They are
// separate detectors so `ScanTools(["claude"])` never leaks Codex rows (and
// vice versa); a full scan still dedupes the two passes.
func scanClaude(homes []string) ([]Candidate, []string) {
	return scanNative(homes, "claude")
}

func scanCodex(homes []string) ([]Candidate, []string) {
	return scanNative(homes, "codex")
}

func scanNative(homes []string, tool string) ([]Candidate, []string) {
	var out []Candidate
	for _, home := range homes {
		switch tool {
		case "claude":
			claudePath := filepath.Join(home, ".claude", ".credentials.json")
			if token := readClaudeToken(claudePath); token != "" {
				out = append(out, Candidate{
					Tool: "claude", ToolLabel: "Claude Code",
					Target:     Target{Preset: true, ProviderID: "claude"},
					SourcePath: claudePath, LocalRef: "file", LocalHome: home,
					Secret: token, Kind: KindOAuth, Active: true, Supported: true,
				})
			}
		case "codex":
			codexPath := filepath.Join(home, ".codex", "auth.json")
			if token := readCodexToken(codexPath); token != "" {
				out = append(out, Candidate{
					Tool: "codex", ToolLabel: "Codex",
					Target:     Target{Preset: true, ProviderID: "codex"},
					SourcePath: codexPath, LocalRef: "file", LocalHome: home,
					Secret: token, Kind: KindOAuth, Active: true, Supported: true,
				})
			}
		}
	}
	return out, nil
}

func readClaudeToken(path string) string {
	data, err := os.ReadFile(path)
	if err != nil {
		return ""
	}
	var doc struct {
		ClaudeAiOauth struct {
			AccessToken string `json:"accessToken"`
		} `json:"claudeAiOauth"`
	}
	if json.Unmarshal(data, &doc) != nil {
		return ""
	}
	return doc.ClaudeAiOauth.AccessToken
}

func readCodexToken(path string) string {
	data, err := os.ReadFile(path)
	if err != nil {
		return ""
	}
	var doc struct {
		Tokens struct {
			AccessToken string `json:"access_token"`
		} `json:"tokens"`
	}
	if json.Unmarshal(data, &doc) != nil {
		return ""
	}
	return doc.Tokens.AccessToken
}

func resolveNative(acc config.Account) (string, Kind, error) {
	home := acc.LocalHome
	if home == "" {
		home, _ = os.UserHomeDir()
	}
	switch acc.LocalTool {
	case "claude":
		if token := readClaudeToken(filepath.Join(home, ".claude", ".credentials.json")); token != "" {
			return token, KindOAuth, nil
		}
	case "codex":
		if token := readCodexToken(filepath.Join(home, ".codex", "auth.json")); token != "" {
			return token, KindOAuth, nil
		}
	}
	return "", "", fmt.Errorf("%s login no longer exists", acc.LocalTool)
}
