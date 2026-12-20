//go:build unix

package loginenv

import (
	"context"
	"os/exec"
	"syscall"
	"time"
)

const supported = true

func run(shell string, args, env []string, limit time.Duration) ([]byte, error) {
	ctx, cancel := context.WithTimeout(context.Background(), limit)
	defer cancel()
	//tuios:allow-exec the person's own login shell, once, to read its environment
	cmd := exec.CommandContext(ctx, shell, args...)
	cmd.Env = env
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	var out capped
	cmd.Stdout = &out
	cmd.Cancel = func() error { return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL) }
	cmd.WaitDelay = 500 * time.Millisecond
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	err := cmd.Wait()
	_ = syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
	return out.buf.Bytes(), err
}
