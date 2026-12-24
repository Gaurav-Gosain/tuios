//go:build !darwin

package tuie2e

import (
	"os"
	"strconv"
)

func processExe(pid int) string {
	exe, err := os.Readlink("/proc/" + strconv.Itoa(pid) + "/exe")
	if err != nil {
		return ""
	}
	return exe
}
