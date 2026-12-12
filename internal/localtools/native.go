package localtools

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"

	"github.com/emmmdty/token-usage/internal/config"
)

// scanNative discovers the official Claude Code and Codex CLI logins. They
// are already covered by the implicit default accounts, but listing them
// keeps `tu import` useful after a config reset or account removal.
func scanNative(homes []string) ([]Candidate, []string) {
	var out []Candidate
	for _, home := range homes {
		claudePath := filepath.Join(home, ".claude", ".credentials.json")
		if token := readClaudeToken(claudePath); token != "" {
			out = append(out, Candidate{
				Tool: "claude", ToolLabel: "Claude Code",
				Target:     Target{Preset: true, ProviderID: "claude"},
				SourcePath: claudePath, LocalRef: "file", LocalHome: home,
				Secret: token, Kind: KindOAuth, Active: true, Supported: true,
			})
		}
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
