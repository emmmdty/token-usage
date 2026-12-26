//go:build !linux && !windows

package desktop

func sendPlatformNotification(title, body string) error {
	return nil
}
