package localtools

import (
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/emmmdty/token-usage/internal/agy"
)

// scanAntigravity discovers the official Antigravity CLI login. The CLI owns
// the OAuth token; token-usage only stores a pointer and queries through
// `agy usage --json`.
func scanAntigravity(homes []string) ([]Candidate, []string) {
	bin, err := exec.LookPath("agy")
	if err != nil {
		return nil, nil
	}
	home := ""
	if len(homes) > 0 {
		home = homes[0]
	}
	tokenPath := ""
	accountHint := ""
	if home != "" {
		dir := filepath.Join(home, ".gemini", "antigravity-cli")
		unified := filepath.Join(dir, "antigravity-oauth-token-unified")
		legacy := filepath.Join(dir, "antigravity-oauth-token")
		tokenPath = legacy
		for _, candidatePath := range []string{unified, legacy} {
			if data, readErr := readLocalToolFile(candidatePath); readErr == nil {
				tokenPath = candidatePath
				if doc, parseErr := agy.ParseAuth(data); parseErr == nil {
					accountHint = doc.DefaultAccountName()
					break
				}
			}
		}
	}
	if accountHint == "" && sameHome(home) {
		if email := strings.TrimSpace(agy.CurrentActiveEmail()); email != "" {
			if at := strings.IndexByte(email, '@'); at > 0 {
				accountHint = email[:at]
			} else {
				accountHint = email
			}
		}
	}
	return []Candidate{{
		Tool:        "antigravity",
		ToolLabel:   "Antigravity",
		Target:      Target{Preset: true, ProviderID: "antigravity"},
		SourcePath:  tokenPath,
		LocalRef:    "cli:" + bin,
		LocalHome:   home,
		AccountHint: accountHint,
		Secret:      "cli",
		Kind:        KindPlatform,
		Active:      true,
		Supported:   true,
	}}, nil
}
