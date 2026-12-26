package localtools

import (
	"encoding/json"
	"fmt"
	"os"

	"github.com/emmmdty/token-usage/internal/codex"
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
			claudePath := config.ClaudeCredentialPath(home)
			if token := readClaudeTokenForHome(home, claudePath); token != "" {
				out = append(out, Candidate{
					Tool: "claude", ToolLabel: "Claude Code",
					Target:     Target{Preset: true, ProviderID: "claude"},
					SourcePath: claudePath, LocalRef: "file", LocalHome: home,
					Secret: token, Kind: KindOAuth, Active: true, Supported: true,
				})
			}
		case "codex":
			codexPath := config.CodexAuthPath(home)
			if token, accountHint := readCodexAuth(codexPath); token != "" {
				out = append(out, Candidate{
					Tool: "codex", ToolLabel: "Codex",
					Target:     Target{Preset: true, ProviderID: "codex"},
					SourcePath: codexPath, LocalRef: "file", LocalHome: home,
					AccountHint: accountHint,
					Secret:      token, Kind: KindOAuth, Active: true, Supported: true,
				})
			}
		}
	}
	return out, nil
}

// ReadClaudeToken reads the Claude Code OAuth access token from the given
// credentials file. On macOS, where Claude Code stores the same JSON in the
// login Keychain by default, it falls back to the Keychain when the file is
// missing or does not contain a token.
func ReadClaudeToken(path string) string {
	return readClaudeTokenWithKeychain(path, true)
}

func readClaudeTokenForHome(home, path string) string {
	return readClaudeTokenWithKeychain(path, sameHome(home))
}

func readClaudeTokenWithKeychain(path string, allowKeychain bool) string {
	if data, err := readLocalToolFile(path); err == nil {
		if token := parseClaudeToken(data); token != "" {
			return token
		}
	}
	if allowKeychain && os.Getenv("CLAUDE_CONFIG_DIR") == "" {
		if data, err := readClaudeKeychain(); err == nil {
			return parseClaudeToken(data)
		}
	}
	return ""
}

func parseClaudeToken(data []byte) string {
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

func readCodexAuth(path string) (token, accountHint string) {
	data, err := readLocalToolFile(path)
	if err != nil {
		return "", ""
	}
	if doc, err := codex.ParseAuth(data); err == nil && doc.AccessToken != "" {
		return doc.AccessToken, doc.DefaultAccountName()
	}
	var doc struct {
		Tokens struct {
			AccessToken string `json:"access_token"`
		} `json:"tokens"`
	}
	if json.Unmarshal(data, &doc) != nil {
		return "", ""
	}
	return doc.Tokens.AccessToken, ""
}

func readCodexToken(path string) string {
	token, _ := readCodexAuth(path)
	return token
}

func resolveNative(acc config.Account) (string, Kind, error) {
	home := acc.LocalHome
	if home == "" {
		home, _ = os.UserHomeDir()
	}
	switch acc.LocalTool {
	case "claude":
		if token := readClaudeTokenForHome(home, config.ClaudeCredentialPath(home)); token != "" {
			return token, KindOAuth, nil
		}
	case "codex":
		if token := readCodexToken(config.CodexAuthPath(home)); token != "" {
			return token, KindOAuth, nil
		}
	}
	return "", "", fmt.Errorf("%s login no longer exists", acc.LocalTool)
}
