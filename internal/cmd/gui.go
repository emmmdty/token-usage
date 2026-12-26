package cmd

import (
	"context"
	"fmt"
	"os"
	"os/signal"

	"github.com/emmmdty/token-usage/internal/auth"
	"github.com/emmmdty/token-usage/internal/display"
	"github.com/emmmdty/token-usage/internal/i18n"
	"github.com/emmmdty/token-usage/internal/webui"
	"github.com/spf13/cobra"
)

var (
	guiPort    int
	guiNoOpen  bool
	guiAppMode bool
)

var guiCmd = &cobra.Command{
	Use:     "gui",
	Aliases: []string{"web"},
	Short:   i18n.T("cmd.gui.short"),
	Long:    i18n.T("cmd.gui.long"),
	Args:    cobra.NoArgs,
	RunE: func(cmd *cobra.Command, args []string) error {
		return runGUI()
	},
}

func runGUI() error {
	if guiPort < 0 || guiPort > 65535 {
		return fmt.Errorf("%s: invalid port %d", i18n.T("gui.api.listen_failed"), guiPort)
	}

	// Never let a locked master-password vault block a browser request on
	// the server process's stdin. The user unlocks through /session/unlock.
	auth.SetMasterPasswordPrompt(func() (string, error) {
		return "", auth.ErrMasterPasswordLocked
	})
	defer auth.SetMasterPasswordPrompt(nil)

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()

	backend := &guiBackend{baseCtx: ctx}
	defer backend.shutdown()
	api := backend.routes()

	srv, err := webui.New(webui.Options{API: api, Port: guiPort, OnQuit: stop})
	if err != nil {
		msg := display.SanitizeControl(err.Error())
		if msg == "" {
			return fmt.Errorf("%s", i18n.T("gui.api.listen_failed"))
		}
		return fmt.Errorf("%s: %s", i18n.T("gui.api.listen_failed"), msg)
	}

	fmt.Printf("%s\n", i18n.T("output.gui.started", srv.URL()))
	if !guiNoOpen {
		openFn := webui.OpenBrowser
		if guiAppMode {
			openFn = webui.OpenAppWindow
		}
		if err := openFn(srv.URL()); err != nil {
			fmt.Fprintf(os.Stderr, "%s\n", i18n.T("output.gui.open_failed", srv.URL()))
		}
	}
	return srv.Serve(ctx)
}

func init() {
	guiCmd.Flags().IntVar(&guiPort, "port", 0, i18n.T("flag.port"))
	guiCmd.Flags().BoolVar(&guiNoOpen, "no-open", false, i18n.T("flag.no_open"))
	guiCmd.Flags().BoolVar(&guiAppMode, "app", false, i18n.T("flag.app"))
	rootCmd.AddCommand(guiCmd)
}
