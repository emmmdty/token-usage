//go:build linux

package desktop

import (
	"context"
	"os/exec"
	"time"

	"github.com/emmmdty/token-usage/internal/envutil"
)

var lookPathNotify = exec.LookPath

func sendPlatformNotification(title, body string) error {
	bin, err := lookPathNotify("notify-send")
	if err != nil || bin == "" {
		// Headless Linux / WSL without desktop notification daemon: no-op.
		return nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	// "--" ensures neither title nor body can be interpreted as a flag.
	cmd := exec.CommandContext(ctx, bin, "--app-name=Token Usage", "--", title, body)
	cmd.Env = envutil.SanitizedEnv(nil)
	return cmd.Run()
}
