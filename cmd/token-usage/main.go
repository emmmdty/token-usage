package main

import (
	"fmt"
	"os"

	"github.com/emmmdty/token-usage/internal/cmd"
	"github.com/emmmdty/token-usage/internal/i18n"
)

func main() {
	if err := cmd.Execute(); err != nil {
		fmt.Fprintf(os.Stderr, "%s %v\n", i18n.T("framework.error_prefix"), err)
		os.Exit(1)
	}
}
