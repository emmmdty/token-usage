//go:build !windows

package desktop

import "context"

type headlessTray struct{}

func newPlatformTray(_ TrayLabels, _ TrayCallbacks) TrayController {
	return &headlessTray{}
}

func (t *headlessTray) NativeSupported() bool { return false }

func (t *headlessTray) Update(_ TrayState) {}

func (t *headlessTray) Run(ctx context.Context) error {
	<-ctx.Done()
	return nil
}
