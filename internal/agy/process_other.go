//go:build !linux && !windows

package agy

import (
	"os"
	"os/exec"

	"github.com/emmmdty/token-usage/internal/envutil"
)

func listRunningAgyProcesses() ([]RunningProcess, error) {
	cmd := exec.Command("ps", "-axo", "uid=,pid=,comm=,args=")
	cmd.Env = envutil.SanitizedEnv(nil)
	data, err := cmd.Output()
	if err != nil {
		return nil, err
	}
	return parseAgyProcessList(string(data), os.Getuid(), os.Getpid()), nil
}
