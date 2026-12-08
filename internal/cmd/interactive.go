package cmd

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"

	"github.com/emmmdty/token-usage/internal/i18n"
	"golang.org/x/term"
)

// promptLine reads a trimmed line from stdin.
func promptLine(reader *bufio.Reader, prompt string) (string, error) {
	fmt.Print(prompt)
	line, err := reader.ReadString('\n')
	if err != nil {
		return "", fmt.Errorf("%s", i18n.T("error.prompt.read", err))
	}
	return strings.TrimSpace(line), nil
}

// promptInput reads a non-empty trimmed line.
func promptInput(reader *bufio.Reader, prompt string) (string, error) {
	for {
		line, err := promptLine(reader, prompt)
		if err != nil {
			return "", err
		}
		if line != "" {
			return line, nil
		}
	}
}

// promptInputDefault reads a trimmed line, returning def when the line is
// empty.
func promptInputDefault(reader *bufio.Reader, prompt, def string) (string, error) {
	for {
		line, err := promptLine(reader, prompt)
		if err != nil {
			return "", err
		}
		if line != "" {
			return line, nil
		}
		if def != "" {
			return def, nil
		}
	}
}

// promptSecret reads a secret line with masked echo: every character becomes
// a '*' so typing or pasting is visibly acknowledged without exposing the
// secret. Empty input re-prompts; the received character count is printed as
// a final confirmation. When stdin is not a terminal it falls back to a plain
// line read.
func promptSecret(prompt string) (string, error) {
	fd := int(os.Stdin.Fd())
	if !term.IsTerminal(fd) {
		fmt.Print(prompt)
		line, err := readPlainLine(os.Stdin)
		if err != nil {
			return "", fmt.Errorf("%s", i18n.T("error.prompt.read", err))
		}
		secret := strings.TrimSpace(line)
		if secret != "" {
			fmt.Printf("  "+i18n.T("prompt.api_key_received")+"\n", len([]rune(secret)))
		}
		return secret, nil
	}

	fmt.Print(prompt)
	for {
		state, err := term.MakeRaw(fd)
		if err != nil {
			// Raw mode unavailable: fall back to fully hidden input.
			b, rerr := term.ReadPassword(fd)
			fmt.Println()
			if rerr != nil {
				return "", fmt.Errorf("%s", i18n.T("error.prompt.read", rerr))
			}
			secret := strings.TrimSpace(string(b))
			if secret == "" {
				fmt.Println("  " + i18n.T("prompt.api_key_empty_retry"))
				fmt.Print(prompt)
				continue
			}
			fmt.Printf("  "+i18n.T("prompt.api_key_received")+"\n", len([]rune(secret)))
			return secret, nil
		}

		secret, readErr := readMasked(os.Stdin, os.Stdout)
		if restoreErr := term.Restore(fd, state); restoreErr != nil && readErr == nil {
			readErr = restoreErr
		}
		fmt.Println()
		if readErr != nil {
			return "", readErr
		}
		secret = strings.TrimSpace(secret)
		if secret == "" {
			fmt.Println("  " + i18n.T("prompt.api_key_empty_retry"))
			fmt.Print(prompt)
			continue
		}
		fmt.Printf("  "+i18n.T("prompt.api_key_received")+"\n", len([]rune(secret)))
		return secret, nil
	}
}

// readMasked consumes bytes until Enter, echoing one '*' per accepted byte and
// handling backspace, Ctrl+U and Ctrl+C. ANSI escape sequences (arrow keys,
// bracketed-paste markers) are swallowed so they never become part of the
// secret.
func readMasked(r io.Reader, w io.Writer) (string, error) {
	var secret []byte
	buf := make([]byte, 1)
	for {
		if _, err := io.ReadFull(r, buf); err != nil {
			if errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) {
				return string(secret), nil
			}
			return "", fmt.Errorf("%s", i18n.T("error.prompt.read", err))
		}
		switch c := buf[0]; c {
		case '\r', '\n':
			return string(secret), nil
		case 0x03: // Ctrl+C
			return "", errors.New(i18n.T("error.prompt.interrupted"))
		case 0x04: // Ctrl+D submits when text was typed, EOF when empty
			if len(secret) == 0 {
				return "", fmt.Errorf("%s", i18n.T("error.prompt.read", io.EOF))
			}
			return string(secret), nil
		case 0x08, 0x7f: // Backspace
			if len(secret) > 0 {
				secret = secret[:len(secret)-1]
				fmt.Fprint(w, "\b \b")
			}
		case 0x15: // Ctrl+U clears the line
			for range secret {
				fmt.Fprint(w, "\b \b")
			}
			secret = secret[:0]
		case 0x1b: // Escape sequence
			skipEscapeSequence(r)
		default:
			if c < 0x20 {
				continue // ignore other control characters
			}
			secret = append(secret, c)
			fmt.Fprint(w, "*")
		}
	}
}

// readPlainLine reads until '\n' without buffering ahead, for non-terminal
// stdin.
func readPlainLine(r io.Reader) (string, error) {
	var line []byte
	buf := make([]byte, 1)
	for {
		if _, err := io.ReadFull(r, buf); err != nil {
			if errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) {
				if len(line) == 0 {
					return "", io.EOF
				}
				return string(line), nil
			}
			return "", err
		}
		if buf[0] == '\n' {
			return strings.TrimSuffix(string(line), "\r"), nil
		}
		line = append(line, buf[0])
	}
}

// skipEscapeSequence consumes the rest of an ANSI escape sequence so terminal
// control bytes never reach the secret.
func skipEscapeSequence(r io.Reader) {
	buf := make([]byte, 1)
	if _, err := io.ReadFull(r, buf); err != nil {
		return
	}
	if buf[0] != '[' && buf[0] != 'O' {
		return // Alt+key: drop the key too
	}
	for {
		if _, err := io.ReadFull(r, buf); err != nil {
			return
		}
		if buf[0] >= 0x40 && buf[0] <= 0x7e {
			return
		}
	}
}

// promptSelect shows a numbered menu and returns the chosen index (0-based).
// Typing a non-numeric keyword filters the menu case-insensitively; an empty
// line restores the full list.
func promptSelect(reader *bufio.Reader, title string, options []string) (int, error) {
	type entry struct {
		label string
		index int
	}
	all := make([]entry, len(options))
	for i, opt := range options {
		all[i] = entry{label: opt, index: i}
	}
	shown := all

	for {
		fmt.Println()
		fmt.Println("  " + title)
		fmt.Println()
		for i, opt := range shown {
			fmt.Printf("  %d) %s\n", i+1, opt.label)
		}
		fmt.Println()

		input, err := promptInput(reader, i18n.T("prompt.select_search"))
		if err != nil {
			return 0, err
		}
		if n, err := strconv.Atoi(input); err == nil && n >= 1 && n <= len(shown) {
			return shown[n-1].index, nil
		}
		if input == "" {
			shown = all
			continue
		}

		needle := strings.ToLower(input)
		filtered := make([]entry, 0, len(all))
		for _, opt := range all {
			if strings.Contains(strings.ToLower(opt.label), needle) {
				filtered = append(filtered, opt)
			}
		}
		if len(filtered) == 0 {
			fmt.Println("  " + i18n.T("prompt.no_matches", input))
			shown = all
			continue
		}
		shown = filtered
	}
}

// promptYesNo asks a yes/no question, defaulting to def.
func promptYesNo(reader *bufio.Reader, prompt string, def bool) (bool, error) {
	suffix := " [y/N]: "
	if def {
		suffix = " [Y/n]: "
	}
	for {
		input, err := promptLine(reader, prompt+suffix)
		if err != nil {
			return def, err
		}
		switch strings.ToLower(input) {
		case "":
			return def, nil
		case "y", "yes":
			return true, nil
		case "n", "no":
			return false, nil
		}
		fmt.Printf("%s", i18n.T("prompt.yes_no")+"\n")
	}
}
