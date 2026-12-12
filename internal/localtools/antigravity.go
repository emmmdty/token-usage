package localtools

import (
	"os/exec"
	"path/filepath"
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
	if home != "" {
		tokenPath = filepath.Join(home, ".gemini", "antigravity-cli", "antigravity-oauth-token")
	}
	return []Candidate{{
		Tool:       "antigravity",
		ToolLabel:  "Antigravity",
		Target:     Target{Preset: true, ProviderID: "antigravity"},
		SourcePath: tokenPath,
		LocalRef:   "cli:" + bin,
		LocalHome:  home,
		Secret:     "cli",
		Kind:       KindPlatform,
		Active:     true,
		Supported:  true,
	}}, nil
}
