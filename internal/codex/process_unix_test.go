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
		{"deleted binary", "/usr/local/bin/codex (deleted)", []string{"codex", "exec"}, true},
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

func TestIsManagedDaemonProcessRequiresCodexIdentity(t *testing.T) {
	cases := []struct {
		name string
		exe  string
		args []string
		want bool
	}{
		{"codex daemon", "/usr/local/bin/codex", []string{"codex", "app-server", "--managed-daemon"}, true},
		{"node daemon", "/usr/bin/node", []string{"node", "/x/@openai/codex/bin/codex.js", "--managed-daemon"}, true},
		{"unrelated daemon arg", "/usr/bin/sleep", []string{"sleep", "--managed-daemon"}, false},
		{"codex non-daemon", "/usr/local/bin/codex", []string{"codex", "exec", "hi"}, false},
	}
	for _, tc := range cases {
		if got := isManagedDaemonProcess(tc.exe, tc.args); got != tc.want {
			t.Errorf("%s: isManagedDaemonProcess(%q, %v) = %v, want %v", tc.name, tc.exe, tc.args, got, tc.want)
		}
	}
}

func TestIsCodexExecutableDeletedPath(t *testing.T) {
	if !isCodexExecutable("/usr/local/bin/codex (deleted)", []string{"codex"}) {
		t.Fatal("deleted codex executable path was not recognized")
	}
}
