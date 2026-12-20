//go:build darwin

package session

import (
	"bufio"
	"context"
	"io"
	"os"
	"strings"
	"time"

	"github.com/Gaurav-Gosain/tuios/internal/childproc"
)

func awakePowerSource() string {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	out, err := childproc.CommandContext(ctx, "/usr/bin/pmset", "-g", "batt").Output()
	if err != nil {
		return ""
	}
	return parsePowerSource(string(out))
}

func parsePowerSource(out string) string {
	for line := range strings.SplitSeq(out, "\n") {
		_, rest, ok := strings.Cut(line, "drawing from '")
		if !ok {
			continue
		}
		src, _, _ := strings.Cut(rest, "'")
		switch src {
		case "AC Power":
			return "ac"
		case "Battery Power", "UPS Power":
			return "battery"
		}
	}
	return ""
}

const powerWatchScript = `/usr/bin/pmset -g pslog </dev/null & p=$!; cat >/dev/null; kill $p 2>/dev/null`

func watchPowerSource(power chan string) func() {
	r, w, err := os.Pipe()
	if err != nil {
		return func() {}
	}
	cmd := childproc.Command("/bin/sh", "-c", powerWatchScript)
	cmd.Stdin = r
	out, err := cmd.StdoutPipe()
	if err != nil {
		_ = r.Close()
		_ = w.Close()
		return func() {}
	}
	if err := cmd.Start(); err != nil {
		_ = r.Close()
		_ = w.Close()
		return func() {}
	}
	_ = r.Close()
	done := make(chan struct{})
	go func() {
		defer close(done)
		readPowerSources(out, power)
		_ = cmd.Wait()
	}()
	return func() {
		_ = w.Close()
		select {
		case <-done:
		case <-time.After(2 * time.Second):
			_ = cmd.Process.Kill()
		}
	}
}

func readPowerSources(r io.Reader, power chan string) {
	sc := bufio.NewScanner(r)
	last := ""
	for sc.Scan() {
		src := parsePowerSource(sc.Text())
		if src == "" || src == last {
			continue
		}
		last = src
		select {
		case <-power:
		default:
		}
		select {
		case power <- src:
		default:
		}
	}
}
