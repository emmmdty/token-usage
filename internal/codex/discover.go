package codex

import (
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

const (
	maxDiscoverFileSize = 256 * 1024
	maxDiscoverDepth    = 10
	maxDiscoverFiles    = 5000
	maxDiscoverEntries  = 20000
)

var skipDiscoverDirs = map[string]bool{
	".git":                true,
	"app-server-control":  true,
	"app-server-daemon":   true,
	"archived_sessions":   true,
	"cache":               true,
	"generated_images":    true,
	"log":                 true,
	"logs":                true,
	"memories":            true,
	"node_modules":        true,
	"packages":            true,
	"plugins":             true,
	"sessions":            true,
	"skills":              true,
	"tmp":                 true,
	".tmp":                true,
	"thread-writer-locks": true,
	"venvs":               true,
}

// DiscoveredAccount is one auth file found on disk. ConflictPaths lists
// alternative files for the same account identity that carry a different
// refresh token chain; ConflictDocs matches ConflictPaths index-by-index.
type DiscoveredAccount struct {
	Path          string
	Doc           *AuthDoc
	Active        bool
	Conflict      bool
	ConflictPaths []string
	ConflictDocs  []*AuthDoc
}

// DiscoveryResult is a bounded, read-only scan result.
type DiscoveryResult struct {
	Accounts []DiscoveredAccount
	Notes    []string
	Scanned  int
}

// ExpandPath expands a leading ~/ to the user's home directory.
func ExpandPath(path string) string {
	path = strings.TrimSpace(path)
	if path == "" {
		return ""
	}
	if path == "~" {
		if home, err := os.UserHomeDir(); err == nil {
			return home
		}
		return path
	}
	if strings.HasPrefix(path, "~/") || strings.HasPrefix(path, `~\`) {
		if home, err := os.UserHomeDir(); err == nil {
			return filepath.Join(home, path[2:])
		}
	}
	return path
}

// DefaultCodexHome returns $CODEX_HOME or ~/.codex.
func DefaultCodexHome() (string, error) {
	if env := strings.TrimSpace(os.Getenv("CODEX_HOME")); env != "" {
		path := ExpandPath(env)
		if abs, err := filepath.Abs(path); err == nil {
			return filepath.Clean(abs), nil
		}
		return filepath.Clean(path), nil
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	if abs, err := filepath.Abs(home); err == nil {
		home = abs
	}
	return filepath.Join(home, ".codex"), nil
}

// DefaultActiveAuthPath returns $CODEX_HOME/auth.json or ~/.codex/auth.json.
func DefaultActiveAuthPath() (string, error) {
	dir, err := DefaultCodexHome()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "auth.json"), nil
}

type discoverRoot struct {
	path       string
	applySkips bool
}

// Discover scans the Codex home and extra directories for auth JSON files.
// File names/extensions are irrelevant; a file is accepted only when its
// contents parse as a Codex auth document. The scan is bounded and never
// follows symlinks.
func Discover(activePath string, extraDirs []string) DiscoveryResult {
	activePath = cleanAbs(ExpandPath(activePath))
	roots := []discoverRoot{}
	seenRoots := map[string]bool{}
	addRoot := func(root string, applySkips bool) {
		root = cleanAbs(ExpandPath(root))
		if root == "" || seenRoots[root] {
			return
		}
		seenRoots[root] = true
		roots = append(roots, discoverRoot{path: root, applySkips: applySkips})
	}

	if codexHome, err := DefaultCodexHome(); err == nil {
		addRoot(codexHome, true)
	}
	// User-provided directories are scanned without the internal
	// Codex-home exclusion list: the user explicitly asked to search them.
	for _, dir := range extraDirs {
		addRoot(dir, false)
	}

	found := map[string]*DiscoveredAccount{} // key: abs path
	notes := []string{}
	scanned := 0
	entriesSeen := 0

	parsePath := func(path string, explicit bool) {
		path = cleanAbs(path)
		if path == "" {
			return
		}
		if _, ok := found[path]; ok {
			return
		}
		info, err := os.Lstat(path)
		if err != nil {
			if explicit && !os.IsNotExist(err) {
				notes = append(notes, err.Error())
			}
			return
		}
		if info.Mode()&os.ModeSymlink != 0 {
			return
		}
		if !info.Mode().IsRegular() || info.Size() <= 0 || info.Size() > maxDiscoverFileSize {
			return
		}
		_, doc, err := ReadAuthFile(path)
		if err != nil {
			return
		}
		found[path] = &DiscoveredAccount{Path: path, Doc: doc, Active: path == activePath}
	}

	for _, rootSpec := range roots {
		root := rootSpec.path
		info, err := os.Lstat(root)
		if err != nil {
			if !os.IsNotExist(err) {
				notes = append(notes, err.Error())
			}
			continue
		}
		if info.Mode()&os.ModeSymlink != 0 {
			continue
		}
		if !info.IsDir() {
			parsePath(root, true)
			continue
		}
		rootDepth := strings.Count(filepath.Clean(root), string(os.PathSeparator))
		_ = filepath.WalkDir(root, func(path string, d fs.DirEntry, walkErr error) error {
			if walkErr != nil {
				notes = append(notes, walkErr.Error())
				if d != nil && d.IsDir() {
					return filepath.SkipDir
				}
				return nil
			}
			entriesSeen++
			if entriesSeen > maxDiscoverEntries {
				return filepath.SkipAll
			}
			if path == root {
				return nil
			}
			depth := strings.Count(filepath.Clean(path), string(os.PathSeparator)) - rootDepth
			if depth > maxDiscoverDepth {
				if d.IsDir() {
					return filepath.SkipDir
				}
				return nil
			}
			if d.Type()&os.ModeSymlink != 0 {
				if d.IsDir() {
					return filepath.SkipDir
				}
				return nil
			}
			if d.IsDir() {
				if rootSpec.applySkips && skipDiscoverDirs[strings.ToLower(d.Name())] {
					return filepath.SkipDir
				}
				return nil
			}
			if !d.Type().IsRegular() {
				return nil
			}
			if scanned >= maxDiscoverFiles {
				return filepath.SkipAll
			}
			info, err := d.Info()
			if err != nil || info.Size() <= 0 || info.Size() > maxDiscoverFileSize {
				return nil
			}
			scanned++
			parsePath(path, false)
			return nil
		})
	}
	// Always include the active auth file even if its directory is outside
	// the scanned roots or named like a skipped directory.
	if activePath != "" {
		parsePath(activePath, true)
	}

	// Group by stable identity and pick one primary path per identity.
	groups := map[string][]*DiscoveredAccount{}
	for _, da := range found {
		key := da.Doc.IdentityKey()
		groups[key] = append(groups[key], da)
	}
	out := make([]DiscoveredAccount, 0, len(groups))
	for _, list := range groups {
		sort.SliceStable(list, func(i, j int) bool {
			a, b := list[i], list[j]
			if a.Active != b.Active {
				return a.Active
			}
			aRefresh, bRefresh := a.Doc.LastRefresh, b.Doc.LastRefresh
			if !aRefresh.Equal(bRefresh) {
				return aRefresh.After(bRefresh)
			}
			return a.Path < b.Path
		})
		primary := list[0]
		entry := DiscoveredAccount{Path: primary.Path, Doc: primary.Doc, Active: primary.Active}
		for _, other := range list[1:] {
			// Same account identity but a different refresh token chain is
			// a real conflict the user must resolve manually.
			if other.Doc.RefreshToken != primary.Doc.RefreshToken {
				entry.Conflict = true
				entry.ConflictPaths = append(entry.ConflictPaths, other.Path)
				entry.ConflictDocs = append(entry.ConflictDocs, other.Doc)
			}
		}
		out = append(out, entry)
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].Active != out[j].Active {
			return out[i].Active
		}
		ai := strings.ToLower(out[i].Doc.DisplayIdentity() + out[i].Path)
		aj := strings.ToLower(out[j].Doc.DisplayIdentity() + out[j].Path)
		return ai < aj
	})
	return DiscoveryResult{Accounts: out, Notes: notes, Scanned: scanned}
}

func cleanAbs(path string) string {
	path = strings.TrimSpace(path)
	if path == "" {
		return ""
	}
	if abs, err := filepath.Abs(path); err == nil {
		path = abs
	}
	return filepath.Clean(path)
}
