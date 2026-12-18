package cmd

import (
	"bufio"
	"bytes"
	"strings"
	"testing"
)

func TestReadMasked(t *testing.T) {
	cases := []struct {
		name      string
		input     string
		want      string
		wantStars int
		wantErr   bool
	}{
		{name: "plain", input: "sk-abc123\r", want: "sk-abc123", wantStars: 9},
		{name: "newline terminates", input: "sk-abc\n", want: "sk-abc", wantStars: 6},
		{name: "backspace", input: "abc\x7fd\r", want: "abd", wantStars: 4},
		{name: "backspace on empty is ignored", input: "\x7fsk\r", want: "sk", wantStars: 2},
		{name: "ctrl+u clears", input: "abc\x15xyz\r", want: "xyz", wantStars: 6},
		{name: "arrow keys ignored", input: "\x1b[Aab\x1b[Dc\r", want: "abc", wantStars: 3},
		{name: "bracketed paste markers ignored", input: "\x1b[200~sk-xyz\x1b[201~\r", want: "sk-xyz", wantStars: 6},
		{name: "control characters ignored", input: "a\x01b\tc\r", want: "abc", wantStars: 3},
		{name: "ctrl+d submits", input: "abc\x04", want: "abc", wantStars: 3},
		{name: "ctrl+c aborts", input: "abc\x03", wantErr: true},
		{name: "utf8 preserved", input: "密钥\r", want: "密钥", wantStars: 6},
		{name: "eof returns partial input", input: "abc", want: "abc", wantStars: 3},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			var out bytes.Buffer
			got, err := readMasked(strings.NewReader(c.input), &out)
			if c.wantErr {
				if err == nil {
					t.Fatalf("expected error, got secret %q", got)
				}
				return
			}
			if err != nil {
				t.Fatalf("readMasked: %v", err)
			}
			if got != c.want {
				t.Errorf("secret = %q, want %q", got, c.want)
			}
			if n := strings.Count(out.String(), "*"); n != c.wantStars {
				t.Errorf("echoed %d stars, want %d (output %q)", n, c.wantStars, out.String())
			}
		})
	}
}

func TestReadMaskedCtrlDOnEmpty(t *testing.T) {
	var out bytes.Buffer
	if _, err := readMasked(strings.NewReader("\x04"), &out); err == nil {
		t.Fatal("expected EOF error on empty Ctrl+D")
	}
}

func TestPromptSelectSearch(t *testing.T) {
	reader := bufio.NewReader(strings.NewReader("DEEP\n1\n"))
	idx, err := promptSelect(reader, "Pick:", []string{"Claude", "DeepSeek", "MiniMax"})
	if err != nil {
		t.Fatalf("promptSelect: %v", err)
	}
	if idx != 1 {
		t.Errorf("index = %d, want 1 (DeepSeek)", idx)
	}
}

func TestPromptSelectEmptyLineResetsSearch(t *testing.T) {
	reader := bufio.NewReader(strings.NewReader("DEEP\n\n1\n"))
	idx, err := promptSelect(reader, "Pick:", []string{"Claude", "DeepSeek", "MiniMax"})
	if err != nil {
		t.Fatalf("promptSelect: %v", err)
	}
	if idx != 0 {
		t.Errorf("index = %d, want 0 (Claude after reset)", idx)
	}
}

func TestPromptSelectInvalidNumberDoesNotFilter(t *testing.T) {
	reader := bufio.NewReader(strings.NewReader("99\n2\n"))
	idx, err := promptSelect(reader, "Pick:", []string{"Claude", "DeepSeek", "MiniMax"})
	if err != nil {
		t.Fatalf("promptSelect: %v", err)
	}
	if idx != 1 {
		t.Errorf("index = %d, want 1 (second option)", idx)
	}
}

func TestPromptMultiSelectRejectsWholeInvalidLine(t *testing.T) {
	reader := bufio.NewReader(strings.NewReader("1,99\n\n"))
	selected := []bool{true, false}
	got, err := promptMultiSelect(reader, "pick", []string{"a", "b"}, selected)
	if err != nil {
		t.Fatalf("promptMultiSelect: %v", err)
	}
	// The invalid line must not toggle item 1 before being rejected.
	if !got[0] || got[1] {
		t.Fatalf("selection changed by invalid input: %v", got)
	}
}

func TestPromptMultiSelectKeywordFilter(t *testing.T) {
	reader := bufio.NewReader(strings.NewReader("beta\n1\n*\n\n"))
	got, err := promptMultiSelect(reader, "pick", []string{"alpha", "beta"}, []bool{true, true})
	if err != nil {
		t.Fatalf("promptMultiSelect: %v", err)
	}
	if !got[0] || got[1] {
		t.Fatalf("filtered toggle selected wrong item: %v", got)
	}
}

func TestPromptInputDefault(t *testing.T) {
	for _, c := range []struct {
		input string
		def   string
		want  string
	}{
		{"\n", "deepseek", "deepseek"},
		{"custom\n", "deepseek", "custom"},
	} {
		got, err := promptInputDefault(bufio.NewReader(strings.NewReader(c.input)), "id: ", c.def)
		if err != nil {
			t.Fatalf("promptInputDefault(%q): %v", c.input, err)
		}
		if got != c.want {
			t.Errorf("promptInputDefault(%q) = %q, want %q", c.input, got, c.want)
		}
	}
}

func TestReadPlainLine(t *testing.T) {
	cases := []struct {
		input string
		want  string
	}{
		{"abc\n", "abc"},
		{"abc\r\n", "abc"},
		{"abc", "abc"},
		{"  spaced  \n", "  spaced  "},
	}
	for _, c := range cases {
		got, err := readPlainLine(strings.NewReader(c.input))
		if err != nil {
			t.Fatalf("readPlainLine(%q): %v", c.input, err)
		}
		if got != c.want {
			t.Errorf("readPlainLine(%q) = %q, want %q", c.input, got, c.want)
		}
	}
}
