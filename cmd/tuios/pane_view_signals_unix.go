//go:build !windows

package main

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"syscall"
	"time"

	"github.com/Gaurav-Gosain/tuios/internal/jsonx"
)

var paneViewSignals = []os.Signal{syscall.SIGTERM, syscall.SIGHUP, syscall.SIGINT, syscall.SIGQUIT, syscall.SIGUSR1}

func signalNumber(sig os.Signal) int {
	if s, ok := sig.(syscall.Signal); ok {
		return int(s)
	}
	return 1
}

func isDetachSignal(sig os.Signal) bool { return sig == syscall.SIGUSR1 }

func execOwned(sessionName, window, size string, history int) error {
	bin, err := os.Executable()
	if err != nil {
		return err
	}
	argv := append(resumeArgv(sessionName, window), "--size", size, "--history", strconv.Itoa(history))
	return syscall.Exec(bin, argv, os.Environ())
}

func (v *paneView) blockClosedOnPurpose(sig os.Signal) bool {
	if sig != syscall.SIGHUP || !v.own || v.detached.Load() || v.rex.block == "" {
		return false
	}
	if rexBlockStatus(v.rex) != "not_found" {
		return false
	}
	time.Sleep(300 * time.Millisecond)
	return rexAnswers(v.rex)
}

func rexProgram(e rexEnv) string {
	if e.bin != "" {
		if p := filepath.Join(e.bin, "rex"); fileIsExec(p) {
			return p
		}
	}
	if p, err := exec.LookPath("rex"); err == nil {
		return p
	}
	return ""
}

func fileIsExec(p string) bool {
	st, err := os.Stat(p)
	return err == nil && !st.IsDir() && st.Mode()&0o111 != 0
}

func rexCall(e rexEnv, method, args string) ([]byte, bool) {
	rex := rexProgram(e)
	if rex == "" {
		return nil, false
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, rex, "--autostart=false", "api", "call", method, args)
	out, err := cmd.Output()
	return out, err == nil
}

func rexBlockStatus(e rexEnv) string {
	args, _ := jsonx.Marshal(map[string]any{"kinds": []string{"session"}, "queries": []string{e.block}})
	out, ok := rexCall(e, "target.resolve", string(args))
	if !ok {
		return ""
	}
	var res struct {
		Results []struct {
			Status string `json:"status"`
		} `json:"results"`
	}
	if jsonx.Unmarshal(out, &res) != nil || len(res.Results) != 1 {
		return ""
	}
	return res.Results[0].Status
}

func rexAnswers(e rexEnv) bool {
	_, ok := rexCall(e, "server.status", "{}")
	return ok
}
