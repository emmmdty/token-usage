package cmd

import (
	"sort"
	"strings"

	"github.com/emmmdty/token-usage/internal/config"
	"github.com/emmmdty/token-usage/internal/display"
	"github.com/emmmdty/token-usage/internal/i18n"
	"github.com/spf13/cobra"
)

func completePrefix(candidates []string, toComplete string) []string {
	prefix := strings.ToLower(strings.TrimSpace(toComplete))
	var out []string
	seen := map[string]bool{}
	for _, c := range candidates {
		name := c
		if tab := strings.IndexByte(c, '\t'); tab >= 0 {
			name = c[:tab]
		}
		if !strings.HasPrefix(strings.ToLower(name), prefix) {
			continue
		}
		if seen[c] {
			continue
		}
		seen[c] = true
		out = append(out, c)
	}
	sort.Strings(out)
	return out
}

func completeProviderIDs(cmd *cobra.Command, args []string, toComplete string) ([]string, cobra.ShellCompDirective) {
	if len(args) > 0 {
		return nil, cobra.ShellCompDirectiveNoFileComp
	}
	cfgPath, err := getConfigPath()
	if err != nil {
		return nil, cobra.ShellCompDirectiveNoFileComp
	}
	cfg, err := config.LoadConfig(cfgPath)
	if err != nil {
		return nil, cobra.ShellCompDirectiveNoFileComp
	}
	var candidates []string
	for _, group := range groupProviderIDs(cfg, configuredProviderIDs(cfg)) {
		for _, id := range group.IDs {
			candidates = append(candidates, id+"\t"+providerDisplayName(cfg, id))
		}
	}
	return completePrefix(candidates, toComplete), cobra.ShellCompDirectiveNoFileComp
}

func completeUnifiedAccountArgs(onlyConfig bool) func(*cobra.Command, []string, string) ([]string, cobra.ShellCompDirective) {
	return func(cmd *cobra.Command, args []string, toComplete string) ([]string, cobra.ShellCompDirective) {
		if len(args) > 0 {
			return nil, cobra.ShellCompDirectiveNoFileComp
		}
		cfgPath, err := getConfigPath()
		if err != nil {
			return nil, cobra.ShellCompDirectiveNoFileComp
		}
		cfg, err := config.LoadConfig(cfgPath)
		if err != nil {
			return nil, cobra.ShellCompDirectiveNoFileComp
		}
		var candidates []string
		seenProviders := map[string]bool{}
		for _, group := range groupProviderIDs(cfg, configuredProviderIDs(cfg)) {
			for _, id := range group.IDs {
				if !seenProviders[id] {
					seenProviders[id] = true
					candidates = append(candidates, id+"\t"+providerDisplayName(cfg, id))
				}
			}
		}
		for _, ref := range unifiedAccountRefs(cfg, "") {
			if onlyConfig && ref.Managed {
				continue
			}
			desc := ref.Source
			if ref.Identity != "" {
				desc = ref.Identity
			}
			if ref.Status != "" {
				desc += " · " + ref.Status
			}
			candidates = append(candidates, ref.ProviderID+"/"+ref.Account+"\t"+desc)
		}
		return completePrefix(candidates, toComplete), cobra.ShellCompDirectiveNoFileComp
	}
}

func completeManagedAccountNames(providerID string) func(*cobra.Command, []string, string) ([]string, cobra.ShellCompDirective) {
	return func(cmd *cobra.Command, args []string, toComplete string) ([]string, cobra.ShellCompDirective) {
		if len(args) > 0 {
			return nil, cobra.ShellCompDirectiveNoFileComp
		}
		cfgPath, err := getConfigPath()
		if err != nil {
			return nil, cobra.ShellCompDirectiveNoFileComp
		}
		cfg, err := config.LoadConfig(cfgPath)
		if err != nil {
			return nil, cobra.ShellCompDirectiveNoFileComp
		}
		var candidates []string
		for _, ref := range managedAccountRefs(cfg, providerID) {
			desc := display.MaskAccount(ref.Account)
			if ref.Identity != "" {
				desc = ref.Identity
			}
			if ref.Active {
				desc += " · " + i18n.T("output.account.list.active")
			}
			candidates = append(candidates, ref.Account+"\t"+desc)
		}
		return completePrefix(candidates, toComplete), cobra.ShellCompDirectiveNoFileComp
	}
}
