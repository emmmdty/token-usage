package localtools

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/emmmdty/token-usage/internal/config"
	"github.com/emmmdty/token-usage/internal/provider"
)

type kimiToken struct {
	AccessToken  string `json:"access_token"`
	RefreshToken string `json:"refresh_token"`
	ExpiresAt    int64  `json:"expires_at"`
	Scope        string `json:"scope"`
}

func scanKimiCode(homes []string) ([]Candidate, []string) {
	var (
		out  []Candidate
		diag []string
	)
	for _, home := range homes {
		for _, kimiHome := range kimiHomes(home) {
			paths, _ := filepath.Glob(filepath.Join(kimiHome, "credentials", "*.json"))
			for _, path := range paths {
				token, err := readKimiToken(path)
				if err != nil || token.AccessToken == "" {
					continue
				}
				if token.ExpiresAt > 0 && token.ExpiresAt < time.Now().Unix() {
					diag = append(diag, fmt.Sprintf("Kimi Code (%s): token expired; run `kimi` to refresh", filepath.Base(path)))
					continue
				}
				name := strings.TrimSuffix(filepath.Base(path), ".json")
				out = append(out, Candidate{
					Tool:        "kimi-code",
					ToolLabel:   "Kimi Code",
					Target:      customTarget("kimi", "kimi", provider.EndpointKimi, "token-plan", ""),
					SourcePath:  path,
					LocalRef:    "kimi:" + name,
					LocalHome:   home,
					AccountHint: jwtHint(token.AccessToken),
					Secret:      token.AccessToken,
					Kind:        KindOAuth,
					Active:      true,
					Supported:   true,
				})
			}
		}
	}
	return out, diag
}

func kimiHomes(home string) []string {
	var homes []string
	if env := os.Getenv("KIMI_CODE_HOME"); env != "" && sameHome(home) {
		homes = append(homes, env)
	}
	if env := os.Getenv("KIMI_SHARE_DIR"); env != "" && sameHome(home) {
		homes = append(homes, env)
	}
	homes = append(homes, filepath.Join(home, ".kimi-code"), filepath.Join(home, ".kimi"))
	return dedupeStrings(homes)
}

func readKimiToken(path string) (kimiToken, error) {
	var token kimiToken
	data, err := os.ReadFile(path)
	if err != nil {
		return token, err
	}
	if err := json.Unmarshal(data, &token); err != nil {
		return token, err
	}
	return token, nil
}

func resolveKimiCode(acc config.Account) (string, Kind, error) {
	home := acc.LocalHome
	if home == "" {
		home, _ = os.UserHomeDir()
	}
	name := strings.TrimPrefix(acc.LocalRef, "kimi:")
	expired := false
	for _, kimiHome := range kimiHomes(home) {
		token, err := readKimiToken(filepath.Join(kimiHome, "credentials", name+".json"))
		if err != nil || token.AccessToken == "" {
			continue
		}
		if token.ExpiresAt > 0 && token.ExpiresAt < time.Now().Unix() {
			expired = true
			continue
		}
		return token.AccessToken, KindOAuth, nil
	}
	if expired {
		return "", "", fmt.Errorf("kimi-code login expired; run `kimi` to refresh")
	}
	return "", "", fmt.Errorf("credential %q for Kimi Code no longer exists; run `kimi` to refresh", name)
}

// jwtHint extracts a human-readable identity from an OAuth JWT without
// verifying it (display only, never a security decision).
func jwtHint(token string) string {
	parts := strings.Split(token, ".")
	if len(parts) < 2 {
		return ""
	}
	payload, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil {
		return ""
	}
	var claims map[string]any
	if json.Unmarshal(payload, &claims) != nil {
		return ""
	}
	for _, key := range []string{"email", "preferred_username", "name", "nickname", "user_name", "sub", "user_id"} {
		if value, ok := claims[key].(string); ok && value != "" {
			return value
		}
	}
	return ""
}
