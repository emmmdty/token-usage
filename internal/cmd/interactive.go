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
// selectItem is one selectable line in a sectioned menu. Value is returned
// to the caller and may index any slice it owns.
type selectItem struct {
	Label string
	Value int
}

// selectSection groups related choices under a heading. Sections are purely
// visual; search still spans every section.
type selectSection struct {
	Mode  providerMode
	Title string
	Items []selectItem
}

type selectEntry struct {
	label  string
	value  int
	header bool
}

func promptSelect(reader *bufio.Reader, title string, options []string) (int, error) {
	items := make([]selectItem, len(options))
	for i, opt := range options {
		items[i] = selectItem{Label: opt, Value: i}
	}
	return promptSelectSections(reader, title, []selectSection{{Items: items}})
}

func promptSelectSections(reader *bufio.Reader, title string, sections []selectSection) (int, error) {
	all := make([]selectEntry, 0)
	for _, section := range sections {
		if len(section.Items) == 0 {
			continue
		}
		if section.Title != "" {
			all = append(all, selectEntry{label: section.Title, header: true})
		}
		for _, item := range section.Items {
			all = append(all, selectEntry{label: item.Label, value: item.Value})
		}
	}
	if len(all) == 0 {
		return 0, errors.New(i18n.T("error.prompt.no_options"))
	}

	shown := all
	for {
		fmt.Println()
		fmt.Println("  " + title)
		fmt.Println()
		visible := make([]selectEntry, 0, len(shown))
		n := 0
		printed := 0
		for _, entry := range shown {
			if entry.header {
				if printed > 0 {
					fmt.Println()
				}
				fmt.Println("  " + entry.label)
				printed++
				continue
			}
			n++
			visible = append(visible, entry)
			fmt.Printf("  %d) %s\n", n, entry.label)
			printed++
		}
		fmt.Println()

		input, err := promptLine(reader, i18n.T("prompt.select_search"))
		if err != nil {
			return 0, err
		}
		if input == "" {
			shown = all
			continue
		}
		if n, err := strconv.Atoi(input); err == nil {
			if n >= 1 && n <= len(visible) {
				return visible[n-1].value, nil
			}
			fmt.Println("  " + i18n.T("prompt.invalid_selection", strconv.Itoa(n)))
			continue
		}

		needle := strings.ToLower(input)
		filtered := make([]selectEntry, 0, len(all))
		for _, entry := range all {
			if entry.header {
				continue
			}
			if strings.Contains(strings.ToLower(entry.label), needle) {
				filtered = append(filtered, entry)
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

// promptMultiSelect shows a checkbox list. Empty input confirms the current
// selection; "a"/"n" select all/none; comma or space separated numbers
// toggle individual items.
func promptMultiSelect(reader *bufio.Reader, title string, options []string, selected []bool) ([]bool, error) {
	if len(selected) != len(options) {
		selected = make([]bool, len(options))
		for i := range selected {
			selected[i] = true
		}
	}
	filter := ""
	for {
		visible := make([]int, 0, len(options))
		for i, option := range options {
			if filter != "" && !strings.Contains(strings.ToLower(option), filter) {
				continue
			}
			visible = append(visible, i)
		}

		fmt.Println()
		fmt.Println("  " + title)
		fmt.Println()
		for pos, i := range visible {
			mark := "[ ]"
			if selected[i] {
				mark = "[x]"
			}
			fmt.Printf("  %s %d) %s\n", mark, pos+1, options[i])
		}
		fmt.Println()
		if filter != "" {
			fmt.Println("  " + i18n.T("prompt.filter_active", filter))
		}
		input, err := promptLine(reader, i18n.T("prompt.multi_select_hint"))
		if err != nil {
			return nil, err
		}
		trimmed := strings.TrimSpace(input)
		lower := strings.ToLower(trimmed)
		switch lower {
		case "":
			return selected, nil
		case "*":
			filter = ""
			continue
		case "a", "all":
			for i := range selected {
				selected[i] = true
			}
			continue
		case "n", "none":
			for i := range selected {
				selected[i] = false
			}
			continue
		}
		fields := strings.FieldsFunc(trimmed, func(r rune) bool {
			return r == ',' || r == '，' || r == ' ' || r == '\t'
		})
		allNumbers := len(fields) > 0
		for _, field := range fields {
			if _, err := strconv.Atoi(strings.TrimSpace(field)); err != nil {
				allNumbers = false
				break
			}
		}
		if !allNumbers {
			next := lower
			matched := 0
			for _, option := range options {
				if strings.Contains(strings.ToLower(option), next) {
					matched++
				}
			}
			if matched == 0 {
				fmt.Println("  " + i18n.T("prompt.no_matches", trimmed))
				filter = ""
				continue
			}
			filter = next
			continue
		}
		// Validate the whole line before toggling anything, so "1,99"
		// never leaves item 1 flipped after being rejected.
		indices := make([]int, 0, len(fields))
		invalid := ""
		for _, field := range fields {
			field = strings.TrimSpace(field)
			n, err := strconv.Atoi(field)
			if err != nil || n < 1 || n > len(visible) {
				invalid = field
				break
			}
			indices = append(indices, visible[n-1])
		}
		if invalid != "" {
			fmt.Println("  " + i18n.T("prompt.invalid_selection", invalid))
			continue
		}
		for _, idx := range indices {
			selected[idx] = !selected[idx]
		}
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
