package localtools

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/emmmdty/token-usage/internal/config"
	"github.com/emmmdty/token-usage/internal/provider"
)

type mcodeAuthRecord struct {
	AccessToken  string `json:"accessToken"`
	RefreshToken string `json:"refreshToken"`
	ExpiresAtMs  int64  `json:"expiresAtMs"`
}

type mcodeAuthFile struct {
	Records map[string]mcodeAuthRecord `json:"records"`
}

type mcodeAuthState struct {
	Status    string `json:"status"`
	ExpiresAt int64  `json:"expiresAtMs"`
	Region    string `json:"region"`
	UserName  string `json:"userName"`
	Email     string `json:"email"`
	Nickname  string `json:"nickname"`
	AccountID string `json:"accountId"`
	UserID    string `json:"userId"`
}

func scanMiniMax(homes []string) ([]Candidate, []string) {
	var (
		out  []Candidate
		diag []string
	)
	for _, home := range homes {
		for _, dataDir := range mcodeDataDirs(home) {
			authDirs, _ := filepath.Glob(filepath.Join(dataDir, "auth", "prod", "*", "mcode-public"))
			for _, authDir := range authDirs {
				region := strings.ToLower(filepath.Base(filepath.Dir(authDir)))
				path := filepath.Join(authDir, "auth.json")
				auth, err := readMcodeAuth(path)
				if err != nil {
					continue
				}
				state := readMcodeState(filepath.Join(authDir, "auth-state.json"))
				label := firstNonEmpty(state.UserName, state.Nickname, state.Email, state.AccountID, state.UserID)
				for key, record := range auth.Records {
					if record.AccessToken == "" {
						continue
					}
					if record.ExpiresAtMs > 0 && record.ExpiresAtMs < time.Now().UnixMilli() {
						diag = append(diag, fmt.Sprintf("MiniMax Code (%s): token expired; run `mcode login`", region))
						continue
					}
					target := customTarget("minimax-global", "minimax", provider.EndpointMiniMaxGlobal, "token-plan", "global")
					if region == "cn" || region == "china" {
						target = customTarget("minimax-cn", "minimax", provider.EndpointMiniMaxChina, "token-plan", "china")
					}
					out = append(out, Candidate{
						Tool:        "mcode",
						ToolLabel:   "MiniMax Code",
						Target:      target,
						SourcePath:  path,
						LocalRef:    "mcode:" + region + ":" + key,
						LocalHome:   home,
						AccountHint: label,
						Secret:      record.AccessToken,
						Kind:        KindOAuth,
						Active:      state.Status == "" || strings.EqualFold(state.Status, "authenticated"),
						Supported:   true,
					})
				}
			}
		}
	}
	return out, diag
}

func mcodeDataDirs(home string) []string {
	var dirs []string
	if env := os.Getenv("MINIMAX_DATA_DIR"); env != "" && sameHome(home) {
		dirs = append(dirs, env)
	}
	dirs = append(dirs, filepath.Join(home, ".minimax"))
	matches, _ := filepath.Glob(filepath.Join(home, ".minimax-*"))
	for _, match := range matches {
		if info, err := os.Stat(match); err == nil && info.IsDir() {
			dirs = append(dirs, match)
		}
	}
	return dedupeStrings(dirs)
}

func readMcodeAuth(path string) (*mcodeAuthFile, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var auth mcodeAuthFile
	if err := json.Unmarshal(data, &auth); err != nil {
		return nil, err
	}
	return &auth, nil
}

func readMcodeState(path string) mcodeAuthState {
	data, err := os.ReadFile(path)
	if err != nil {
		return mcodeAuthState{}
	}
	var state mcodeAuthState
	_ = json.Unmarshal(data, &state)
	return state
}

func mcodeRefParts(ref string) (region, key string, ok bool) {
	if !strings.HasPrefix(ref, "mcode:") {
		return "", "", false
	}
	rest := strings.TrimPrefix(ref, "mcode:")
	idx := strings.IndexByte(rest, ':')
	if idx <= 0 || idx == len(rest)-1 {
		return "", "", false
	}
	return strings.ToLower(strings.TrimSpace(rest[:idx])), rest[idx+1:], true
}

func resolveMiniMax(acc config.Account) (string, Kind, error) {
	home := acc.LocalHome
	if home == "" {
		home, _ = os.UserHomeDir()
	}
	wantRegion, refID, ok := mcodeRefParts(acc.LocalRef)
	if !ok || refID == "" {
		return "", "", fmt.Errorf("MiniMax Code login reference is invalid; re-import the login")
	}
	expired := false
	for _, dataDir := range mcodeDataDirs(home) {
		matches, _ := filepath.Glob(filepath.Join(dataDir, "auth", "prod", "*", "mcode-public", "auth.json"))
		for _, path := range matches {
			region := strings.ToLower(filepath.Base(filepath.Dir(filepath.Dir(path))))
			if wantRegion != "" && region != wantRegion {
				continue
			}
			auth, err := readMcodeAuth(path)
			if err != nil {
				continue
			}
			record, exists := auth.Records[refID]
			if !exists || record.AccessToken == "" {
				continue
			}
			if record.ExpiresAtMs > 0 && record.ExpiresAtMs < time.Now().UnixMilli() {
				expired = true
				continue
			}
			return record.AccessToken, KindOAuth, nil
		}
	}
	if expired {
		return "", "", fmt.Errorf("MiniMax Code login expired; run `mcode login`")
	}
	return "", "", fmt.Errorf("MiniMax Code login no longer exists; run `mcode login`")
}
