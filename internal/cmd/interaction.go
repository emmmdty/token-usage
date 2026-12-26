package cmd

import (
	"bufio"
	"errors"
	"fmt"
	"os"
	"sort"
	"strings"
	"time"

	"github.com/emmmdty/token-usage/internal/agy"
	"github.com/emmmdty/token-usage/internal/codex"
	"github.com/emmmdty/token-usage/internal/config"
	"github.com/emmmdty/token-usage/internal/display"
	"github.com/emmmdty/token-usage/internal/i18n"
	"github.com/emmmdty/token-usage/internal/localtools"
	"golang.org/x/term"
)

// stdinIsTerminal is a seam for tests that exercise interactive pickers and
// destructive confirmations without a real TTY.
var stdinIsTerminal = func() bool {
	return term.IsTerminal(int(os.Stdin.Fd()))
}

func newStdinReader() *bufio.Reader {
	return bufio.NewReader(os.Stdin)
}

// confirmDestructive requires --yes in non-interactive mode so scripts never
// silently delete data, while interactive users get a clear y/N prompt.
func confirmDestructive(reader *bufio.Reader, prompt string, yes bool) (bool, error) {
	if yes {
		return true, nil
	}
	if !stdinIsTerminal() {
		return false, errors.New(i18n.T("error.confirm.yes_required"))
	}
	return promptYesNo(reader, "  "+prompt, false)
}

func printCanceled() {
	fmt.Println("  " + i18n.T("output.action.canceled"))
}

func nonInteractiveTargetError(options []string) error {
	if len(options) == 0 {
		return errors.New(i18n.T("error.prompt.no_options"))
	}
	return fmt.Errorf("%s", i18n.T("error.prompt.target_required", strings.Join(options, ", ")))
}

// accountRef is one manageable account: either a config-backed account or a
// TU-managed Codex/agy snapshot.
type accountRef struct {
	ProviderID      string
	Account         string
	DisplayName     string // optional live display name when config key is a placeholder like "local"
	Identity        string // masked email/identity, if known
	Source          string // localized source label
	Status          string // localized status label
	Plan            string // managed account plan, if known
	Active          bool
	Default         bool
	Managed         bool
	ManagedProvider string // "codex" | "agy" when Managed
	Path            string
}

func tokenStatusLabel(status string) string {
	switch status {
	case "ok":
		return i18n.T("output.account.list.ok")
	case "expired":
		return i18n.T("output.account.list.expired")
	case "no-refresh":
		return i18n.T("output.account.list.no_refresh")
	case "conflict":
		return i18n.T("output.account.list.conflict")
	default:
		return status
	}
}

// managedPickerLabel renders a managed Codex/agy picker option. quota is empty
// when quota lookup was not requested; otherwise it replaces the generic
// "ok" token status so the picker shows quota instead of listing every
// account as healthy. Non-ok token statuses stay visible alongside quota.
func managedPickerLabel(r accountRef, quota string) string {
	label := display.SanitizeControl(r.Account)
	if r.Identity != "" && !strings.EqualFold(r.Identity, display.MaskAccount(r.Account)) {
		label += " · " + display.SanitizeControl(r.Identity)
	}
	var meta []string
	okStatus := i18n.T("output.account.list.ok")
	if r.Status != "" && (quota == "" || r.Status != okStatus) {
		meta = append(meta, display.SanitizeControl(r.Status))
	}
	if quota != "" {
		meta = append(meta, display.SanitizeControl(quota))
	}
	if r.Active {
		meta = append(meta, i18n.T("output.account.list.active"))
	}
	if len(meta) > 0 {
		label += " [" + strings.Join(meta, ", ") + "]"
	}
	return label
}

func configAccountVerification(acc config.Account) (status, lastVerified string) {
	status = i18n.T("output.account.list.unverified")
	lastVerified = i18n.T("output.account.list.never")
	if acc.LastVerified.IsZero() {
		return status, lastVerified
	}
	lastVerified = formatRelativeTime(acc.LastVerified)
	if time.Since(acc.LastVerified) < 24*time.Hour {
		status = i18n.T("output.account.list.ok")
	} else {
		status = i18n.T("output.account.list.stale")
	}
	return status, lastVerified
}

// implicitInertAccount reports whether pa is one of the default-config
// placeholder "local" accounts whose credential file does not exist yet.
// Hiding these read-only placeholders keeps fresh installs and empty-state
// guidance honest without creating any files.
func implicitInertAccount(cfg *config.Config, pa config.ProviderAccount) bool {
	acc := pa.Data
	if acc.Source != config.SourceLocal || acc.LocalTool != "" || acc.LocalHome != "" ||
		acc.OpencodeAuth != "" || acc.KeyID != "" || pa.Account != "local" {
		return false
	}
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		return false
	}
	var preset config.PresetProvider
	if cfg != nil {
		preset = cfg.Providers[pa.ProviderID]
	}
	switch pa.ProviderID {
	case "opencode":
		if path := preset.CredentialPath("opencode", home); path != "" && fileExists(path) {
			return false
		}
		for _, path := range config.OpenCodeAuthPaths(home) {
			if fileExists(path) {
				return false
			}
		}
		return true
	case "claude":
		return localtools.ReadClaudeToken(preset.CredentialPath("claude", home)) == ""
	case "codex":
		return !fileExists(preset.CredentialPath("codex", home))
	}
	return false
}

func (r accountRef) displayAccount() string {
	if r.DisplayName != "" {
		return r.DisplayName
	}
	return r.Account
}

type liveLocalActiveInfo struct {
	codexLocalActive map[string]bool
	codexDoc         *codex.AuthDoc
	agyLocalActive   map[string]bool
	agyDoc           *agy.AuthDoc
}

func readLiveLocalActiveInfo(cfg *config.Config, providerFilter string) liveLocalActiveInfo {
	var info liveLocalActiveInfo
	if providerFilter == "" || providerFilter == "codex" {
		if mgr, err := codex.NewManager(cfg); err == nil {
			info.codexLocalActive = codexActiveLocalAccounts(cfg, mgr.ActivePath)
			if len(info.codexLocalActive) > 0 {
				if _, doc, err := codex.ReadAuthFile(mgr.ActivePath); err == nil {
					info.codexDoc = doc
				}
			}
		}
	}
	if providerFilter == "" || providerFilter == "antigravity" {
		info.agyLocalActive = agyActiveLocalAccounts(cfg)
		if len(info.agyLocalActive) > 0 {
			if mgr, err := agy.NewManager(cfg); err == nil {
				if _, doc, _, err := mgr.ReadActive(); err == nil {
					info.agyDoc = doc
				}
			}
		}
	}
	return info
}

func (info liveLocalActiveInfo) isActiveLocal(pa config.ProviderAccount) bool {
	switch pa.ProviderID {
	case "codex":
		return info.codexLocalActive[pa.Account]
	case "antigravity":
		return info.agyLocalActive[pa.Account]
	}
	return false
}

func (info liveLocalActiveInfo) liveMeta(pa config.ProviderAccount) (displayName, identity string, active bool) {
	switch pa.ProviderID {
	case "codex":
		if !info.codexLocalActive[pa.Account] {
			return "", "", false
		}
		if info.codexDoc != nil {
			if strings.EqualFold(pa.Account, "local") {
				displayName = info.codexDoc.DefaultAccountName()
			}
			identity = display.MaskAccount(info.codexDoc.DisplayIdentity())
		}
		return displayName, identity, true
	case "antigravity":
		if !info.agyLocalActive[pa.Account] {
			return "", "", false
		}
		if info.agyDoc != nil {
			if strings.EqualFold(pa.Account, "local") {
				displayName = info.agyDoc.DefaultAccountName()
			}
			identity = display.MaskAccount(info.agyDoc.DisplayIdentity())
		}
		return displayName, identity, true
	}
	return "", "", false
}

func configuredAccountRefs(cfg *config.Config, providerFilter string) []accountRef {
	info := readLiveLocalActiveInfo(cfg, providerFilter)
	return configuredAccountRefsWithInfo(cfg, providerFilter, info, nil)
}

func configuredAccountRefsWithInfo(cfg *config.Config, providerFilter string, info liveLocalActiveInfo, managedActive map[string]bool) []accountRef {
	var refs []accountRef
	for _, pa := range cfg.AllAccounts() {
		if providerFilter != "" && pa.ProviderID != providerFilter {
			continue
		}
		if implicitInertAccount(cfg, pa) {
			continue
		}
		if managedActive != nil && managedActive[pa.ProviderID] && info.isActiveLocal(pa) {
			continue
		}
		status, _ := configAccountVerification(pa.Data)
		displayName, identity, active := info.liveMeta(pa)
		refs = append(refs, accountRef{
			ProviderID:  pa.ProviderID,
			Account:     pa.Account,
			DisplayName: displayName,
			Identity:    identity,
			Source:      accountSourceLabel(pa.Data),
			Status:      status,
			Default:     pa.Account == defaultAccountFor(cfg, pa.ProviderID),
			Active:      active,
		})
	}
	return refs
}

func managedAccountRefs(cfg *config.Config, providerFilter string) []accountRef {
	var refs []accountRef
	if providerFilter == "" || providerFilter == "codex" {
		if mgr, err := codex.NewManager(cfg); err == nil {
			if report, err := mgr.List(); err == nil {
				for _, e := range report.Accounts {
					if e.Kind != "managed" {
						continue
					}
					refs = append(refs, accountRef{
						ProviderID:      "codex",
						Account:         e.Name,
						Identity:        display.MaskAccount(e.DisplayID),
						Source:          i18n.T("output.account.list.source_managed"),
						Status:          tokenStatusLabel(e.Status),
						Plan:            e.Plan,
						Active:          e.Active,
						Managed:         true,
						ManagedProvider: "codex",
						Path:            e.Path,
					})
				}
			}
		}
	}
	if providerFilter == "" || providerFilter == "antigravity" {
		if mgr, err := agy.NewManager(cfg); err == nil {
			if report, err := mgr.List(); err == nil {
				for _, e := range report.Accounts {
					if e.Kind != "managed" {
						continue
					}
					refs = append(refs, accountRef{
						ProviderID:      "antigravity",
						Account:         e.Name,
						Identity:        display.MaskAccount(e.DisplayID),
						Source:          i18n.T("output.account.list.source_managed"),
						Status:          tokenStatusLabel(e.Status),
						Active:          e.Active,
						Managed:         true,
						ManagedProvider: "agy",
						Path:            e.Path,
					})
				}
			}
		}
	}
	return refs
}

func sortAccountRefs(cfg *config.Config, refs []accountRef) {
	sort.SliceStable(refs, func(i, j int) bool {
		a, b := refs[i], refs[j]
		mi, mj := providerModeOf(cfg, a.ProviderID), providerModeOf(cfg, b.ProviderID)
		if mi.rank() != mj.rank() {
			return mi.rank() < mj.rank()
		}
		ai, aj := strings.ToLower(providerSortKey(cfg, a.ProviderID)), strings.ToLower(providerSortKey(cfg, b.ProviderID))
		if ai != aj {
			return ai < aj
		}
		if a.ProviderID != b.ProviderID {
			return a.ProviderID < b.ProviderID
		}
		if a.Managed != b.Managed {
			return !a.Managed
		}
		an, bn := strings.ToLower(a.Account), strings.ToLower(b.Account)
		if an != bn {
			return an < bn
		}
		return a.Identity < b.Identity
	})
}

func unifiedAccountRefs(cfg *config.Config, providerFilter string) []accountRef {
	managed := managedAccountRefs(cfg, providerFilter)
	managedActive := map[string]bool{}
	for _, m := range managed {
		if m.Active {
			managedActive[m.ProviderID] = true
		}
	}
	info := readLiveLocalActiveInfo(cfg, providerFilter)
	refs := configuredAccountRefsWithInfo(cfg, providerFilter, info, managedActive)
	refs = append(refs, managed...)
	sortAccountRefs(cfg, refs)
	return refs
}

func accountOptionLabel(cfg *config.Config, ref accountRef) string {
	masked := display.SanitizeControl(display.MaskAccount(ref.displayAccount()))
	label := display.SanitizeControl(providerDisplayName(cfg, ref.ProviderID)) + "/" + masked
	if ref.Identity != "" && !strings.EqualFold(masked, ref.Identity) {
		label += " · " + display.SanitizeControl(ref.Identity)
	}
	var meta []string
	if ref.Source != "" {
		meta = append(meta, display.SanitizeControl(ref.Source))
	}
	if ref.Status != "" {
		meta = append(meta, display.SanitizeControl(ref.Status))
	}
	if ref.Active {
		meta = append(meta, i18n.T("output.account.list.active"))
	}
	if ref.Default {
		meta = append(meta, strings.TrimSpace(i18n.T("output.account.default_marker")))
	}
	if len(meta) > 0 {
		label += " [" + strings.Join(meta, ", ") + "]"
	}
	return label
}

func accountOptionLabels(cfg *config.Config, refs []accountRef) []string {
	labels := make([]string, len(refs))
	for i, r := range refs {
		labels[i] = accountOptionLabel(cfg, r)
	}
	return labels
}

func pickAccountRef(reader *bufio.Reader, cfg *config.Config, title string, refs []accountRef) (accountRef, error) {
	if len(refs) == 0 {
		return accountRef{}, errors.New(i18n.T("error.account.none_configured"))
	}
	if !stdinIsTerminal() {
		return accountRef{}, nonInteractiveTargetError(accountOptionLabels(cfg, refs))
	}
	idx, err := promptSelect(reader, title, accountOptionLabels(cfg, refs))
	if err != nil {
		return accountRef{}, err
	}
	return refs[idx], nil
}

// resolveUnifiedAccount resolves config and managed accounts by
// provider/account, provider/account slash form, or a unique bare name. Raw
// names, masked names, and masked identities are accepted.
func resolveUnifiedAccount(cfg *config.Config, args []string) (accountRef, error) {
	if len(args) == 0 {
		return accountRef{}, errors.New(i18n.T("error.prompt.target_required", i18n.T("prompt.select_account")))
	}
	providerID := ""
	query := strings.TrimSpace(args[0])
	if len(args) == 2 {
		providerID = strings.TrimSpace(args[0])
		query = strings.TrimSpace(args[1])
	} else if parts := strings.SplitN(query, "/", 2); len(parts) == 2 {
		providerID = strings.TrimSpace(parts[0])
		query = strings.TrimSpace(parts[1])
	}
	if query == "" {
		return accountRef{}, errors.New(i18n.T("error.prompt.target_required", i18n.T("prompt.select_account")))
	}
	refs := unifiedAccountRefs(cfg, providerID)
	var matches []accountRef
	for _, ref := range refs {
		if matchAccount(ref.Account, query) ||
			(ref.DisplayName != "" && matchAccount(ref.DisplayName, query)) ||
			(ref.Identity != "" && strings.EqualFold(ref.Identity, query)) {
			matches = append(matches, ref)
		}
	}
	switch len(matches) {
	case 0:
		if providerID != "" {
			return accountRef{}, fmt.Errorf("%s", i18n.T("error.account.not_found", display.MaskAccount(query), providerID))
		}
		return accountRef{}, fmt.Errorf("%s", i18n.T("error.account.not_found_simple", display.MaskAccount(query)))
	case 1:
		return matches[0], nil
	default:
		shown := make([]string, len(matches))
		for i, m := range matches {
			shown[i] = m.ProviderID + "/" + display.MaskAccount(m.Account)
		}
		sort.Strings(shown)
		if providerID != "" {
			return accountRef{}, fmt.Errorf("%s", i18n.T("error.account.ambiguous_masked", display.MaskAccount(query), strings.Join(shown, ", ")))
		}
		return accountRef{}, fmt.Errorf("%s", i18n.T("error.account.ambiguous", display.MaskAccount(query), strings.Join(shown, ", ")))
	}
}

func managedRefLabel(ref accountRef) string {
	return ref.ProviderID + "/" + display.MaskAccount(ref.Account)
}

func renameManagedAccount(cfg *config.Config, ref accountRef, newName string) error {
	switch ref.ManagedProvider {
	case "codex":
		mgr, err := codex.NewManager(cfg)
		if err != nil {
			return err
		}
		_, err = mgr.Store.RenameAccount(ref.Account, newName)
		return err
	case "agy":
		mgr, err := agy.NewManager(cfg)
		if err != nil {
			return err
		}
		_, err = mgr.Store.RenameAccount(ref.Account, newName)
		return err
	default:
		return fmt.Errorf("unsupported managed provider %q", ref.ManagedProvider)
	}
}

func removeManagedAccount(cfg *config.Config, ref accountRef) error {
	switch ref.ManagedProvider {
	case "codex":
		mgr, err := codex.NewManager(cfg)
		if err != nil {
			return err
		}
		_, err = mgr.Remove(ref.Account)
		return err
	case "agy":
		mgr, err := agy.NewManager(cfg)
		if err != nil {
			return err
		}
		_, err = mgr.Remove(ref.Account)
		return err
	default:
		return fmt.Errorf("unsupported managed provider %q", ref.ManagedProvider)
	}
}
