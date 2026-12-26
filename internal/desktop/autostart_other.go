//go:build !linux && !windows

package desktop

import "errors"

func platformGetAutostart() AutostartStatus {
	return AutostartStatus{Supported: false}
}

func platformSetAutostart(_ bool, _ string, _ []string) (AutostartStatus, error) {
	return AutostartStatus{Supported: false}, errors.New("autostart is only supported on Windows and Linux")
}
