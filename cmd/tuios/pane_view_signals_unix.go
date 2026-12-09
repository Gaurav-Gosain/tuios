//go:build !windows

package main

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"strconv"
	"syscall"
	"time"

	"github.com/Gaurav-Gosain/tuios/internal/jsonx"
	"github.com/Gaurav-Gosain/tuios/internal/serverscope"
)

var paneViewSignals = []os.Signal{syscall.SIGTERM, syscall.SIGHUP, syscall.SIGINT, syscall.SIGQUIT, syscall.SIGUSR1}

func signalNumber(sig os.Signal) int {
	if s, ok := sig.(syscall.Signal); ok {
		return int(s)
	}
	return 1
}

var paneViewHangup os.Signal = syscall.SIGHUP

func isDetachSignal(sig os.Signal) bool { return sig == syscall.SIGUSR1 }

func isHangupSignal(sig os.Signal) bool { return sig == syscall.SIGHUP || sig == syscall.SIGTERM }

func execOwned(sessionName, window, size string, history int, rexBin string) error {
	bin, err := os.Executable()
	if err != nil {
		return err
	}
	argv := append(resumeArgv(rexBin, sessionName, window, serverscope.Name()), "--size", size, "--history", strconv.Itoa(history))
	return syscall.Exec(bin, argv, os.Environ())
}

func (v *paneView) blockClosedOnPurpose() bool {
	if !v.own || v.detached.Load() || v.rex.block == "" {
		return false
	}
	if rexBlockStatus(v.rex) != "not_found" {
		return false
	}
	time.Sleep(300 * time.Millisecond)
	return rexAnswers(v.rex)
}

func rexCall(e rexEnv, method, args string) ([]byte, bool) {
	rex := rexProgram(e)
	if rex == "" {
		return nil, false
	}
	for range 3 {
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		cmd := exec.CommandContext(ctx, rex, "--autostart=false", "api", "call", method, args)
		out, err := cmd.Output()
		timedOut := ctx.Err() != nil
		cancel()
		if err == nil {
			return out, true
		}
		var exit *exec.ExitError
		if timedOut || !errors.As(err, &exit) {
			return nil, false
		}
		if ws, ok := exit.Sys().(syscall.WaitStatus); !ok || !ws.Signaled() {
			return nil, false
		}
	}
	return nil, false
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

func (v *paneView) closeRexBlock() {
	if v.rex.block == "" || v.host != "" {
		return
	}
	args, _ := jsonx.Marshal(map[string]any{"kinds": []string{"session"}, "queries": []string{v.rex.block}})
	out, ok := rexCall(v.rex, "target.resolve", string(args))
	if !ok {
		return
	}
	var res struct {
		Results []struct {
			Status string `json:"status"`
			Target struct {
				Session string `json:"session_id"`
			} `json:"target"`
		} `json:"results"`
	}
	if jsonx.Unmarshal(out, &res) != nil || len(res.Results) != 1 || res.Results[0].Target.Session == "" {
		return
	}
	closeArgs, _ := jsonx.Marshal(map[string]any{"session_id": res.Results[0].Target.Session, "block_id": v.rex.block})
	_, _ = rexCall(v.rex, "block.close", string(closeArgs))
}

func rexAnswers(e rexEnv) bool {
	_, ok := rexCall(e, "server.status", "{}")
	return ok
}
