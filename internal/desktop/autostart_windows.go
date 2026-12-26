//go:build windows

package desktop

import (
	"errors"
	"fmt"
	"strings"

	"golang.org/x/sys/windows/registry"
)

const (
	winRunKeyPath = `Software\Microsoft\Windows\CurrentVersion\Run`
	winRunValName = "TokenUsage"
)

func platformGetAutostart() AutostartStatus {
	k, err := registry.OpenKey(registry.CURRENT_USER, winRunKeyPath, registry.QUERY_VALUE)
	if err != nil {
		return AutostartStatus{Supported: true, Enabled: false, Path: `HKCU\` + winRunKeyPath}
	}
	defer func() { _ = k.Close() }()
	val, _, err := k.GetStringValue(winRunValName)
	enabled := err == nil && strings.TrimSpace(val) != ""
	return AutostartStatus{
		Supported: true,
		Enabled:   enabled,
		Path:      `HKCU\` + winRunKeyPath + `\` + winRunValName,
	}
}

func platformSetAutostart(enabled bool, exePath string, extraArgs []string) (AutostartStatus, error) {
	k, _, err := registry.CreateKey(registry.CURRENT_USER, winRunKeyPath, registry.SET_VALUE|registry.QUERY_VALUE)
	if err != nil {
		return AutostartStatus{Supported: true}, err
	}
	defer func() { _ = k.Close() }()

	if !enabled {
		if err := k.DeleteValue(winRunValName); err != nil && !errors.Is(err, registry.ErrNotExist) {
			return AutostartStatus{Supported: true}, err
		}
		return platformGetAutostart(), nil
	}

	parts := []string{fmt.Sprintf(`"%s"`, exePath)}
	for _, a := range extraArgs {
		if strings.TrimSpace(a) != "" {
			parts = append(parts, a)
		}
	}
	cmdLine := strings.Join(parts, " ")
	if err := k.SetStringValue(winRunValName, cmdLine); err != nil {
		return AutostartStatus{Supported: true}, err
	}
	return platformGetAutostart(), nil
}
