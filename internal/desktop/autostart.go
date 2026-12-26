package desktop

import "os"

// AutostartStatus describes whether login autostart is supported and enabled
// for the current platform.
type AutostartStatus struct {
	Supported bool   `json:"supported"`
	Enabled   bool   `json:"enabled"`
	Path      string `json:"path,omitempty"`
}

// GetAutostartStatus reports the current login-autostart state strictly
// read-only (never creates files or registry entries).
func GetAutostartStatus() AutostartStatus {
	return platformGetAutostart()
}

// SetAutostart enables or disables launch-at-login for the current executable.
// Pass extraArgs (e.g. ["--minimized"]) when starting as a resident desktop app.
func SetAutostart(enabled bool, extraArgs ...string) (AutostartStatus, error) {
	exe, err := os.Executable()
	if err != nil {
		return AutostartStatus{}, err
	}
	return platformSetAutostart(enabled, exe, extraArgs)
}
