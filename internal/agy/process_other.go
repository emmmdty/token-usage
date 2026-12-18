//go:build !linux

package agy

import (
	"os"
	"os/exec"
	"runtime"

	"github.com/emmmdty/token-usage/internal/envutil"
)

func listRunningAgyProcesses() ([]RunningProcess, error) {
	if runtime.GOOS == "windows" {
		// agy switching is unsupported on native Windows (see Switch).
		return nil, nil
	}
	cmd := exec.Command("ps", "-axo", "uid=,pid=,comm=,args=")
	cmd.Env = envutil.SanitizedEnv(nil)
	data, err := cmd.Output()
	if err != nil {
		return nil, err
	}
	return parseAgyProcessList(string(data), os.Getuid(), os.Getpid()), nil
}
