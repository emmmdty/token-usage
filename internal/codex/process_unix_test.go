//go:build !windows

package codex

import "testing"

func TestIsCodexProcessFiltersManagedDaemonAndFalsePositives(t *testing.T) {
	cases := []struct {
		name string
		exe  string
		args []string
		want bool
	}{
		{"binary", "/usr/local/bin/codex", []string{"/usr/local/bin/codex", "exec", "hi"}, true},
		{"managed daemon excluded", "/x/codex", []string{"codex", "app-server", "--managed-daemon"}, false},
		{"node codex.js", "/usr/bin/node", []string{"node", "/home/u/.nvm/lib/node_modules/@openai/codex/bin/codex.js", "resume"}, true},
		{"shell wrapper", "/bin/bash", []string{"bash", "/home/u/.local/bin/codex", "exec"}, true},
		{"unrelated editor", "/usr/bin/vim", []string{"vim", "/tmp/codex"}, false},
		{"grep path", "/usr/bin/grep", []string{"grep", "x", "/etc/codex"}, false},
		{"tu self", "/usr/local/bin/token-usage", []string{"token-usage", "codex", "status"}, false},
	}
	for _, tc := range cases {
		if got := isCodexProcess(tc.exe, tc.args); got != tc.want {
			t.Errorf("%s: isCodexProcess(%q, %v) = %v, want %v", tc.name, tc.exe, tc.args, got, tc.want)
		}
	}
}
