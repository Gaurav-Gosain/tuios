package tuie2e

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Gaurav-Gosain/tuitest"
	"tuios.dev/shot"
)

const blurWindow = 5 * time.Second

type blurCost struct {
	Motion float64 `json:"motion_frames_per_s"`
	Ctxsw  float64 `json:"ctx_switches_per_s"`
	Wire   float64 `json:"wire_bytes_per_s"`
}

// TestBlurredHostPausesTheShimmer holds the chrome motion clock to the host
// focus. A working agent row in the rail shimmers at eight frames a second
// while the terminal has focus. Once the terminal reports a blur (mode 1004),
// the shimmer stops, so the client neither wakes nor writes for it. On focus
// the shimmer comes back at once.
//
// The positive half is the focused window: it must count the shimmer's
// frames, or the blurred window passes for no reason. The per-second costs of
// both windows go to blur-cost.json in the artifact directory, with a frame of
// each state. Negative control in NEGATIVE_CONTROLS.md.
func TestBlurredHostPausesTheShimmer(t *testing.T) {
	requireReal(t, "signals the client for its counters and reads /proc")
	base := t.TempDir()
	writeConfig(t, base, idleAgentTitleConfig)
	wire := &wireRecorder{}
	statsPath := filepath.Join(base, "tickstats")
	term := startIn(t, base, startOpts{
		daemonDefault: true, animations: true, out: wire, noSettleProbe: true,
		env: []string{"TUIOS_STATS_FILE=" + statsPath},
	})
	waitBoot(t, term)
	newWindow(t, term)
	waitWindowCount(t, term, 1, "opening a shell")
	out, err := tuiosCLI(t, base, "list-windows", "--json")
	if err != nil {
		t.Fatalf("list-windows: %v: %s", err, out)
	}
	var reply struct {
		Windows []struct {
			ID string `json:"window_id"`
		} `json:"windows"`
	}
	if err := json.Unmarshal([]byte(out), &reply); err != nil || len(reply.Windows) < 1 {
		t.Fatalf("list-windows json: %v: %s", err, out)
	}
	if out, err := tuiosCLI(t, base, "set-agent-state", "working", "-w", reply.Windows[0].ID, "--harness", "claude-code"); err != nil {
		t.Fatalf("report the agent working: %v\n%s", err, out)
	}
	if err := term.Type("\x1b[I"); err != nil {
		t.Fatal(err)
	}
	if err := term.WaitFor(func(s tuitest.Screen) bool {
		return !strings.Contains(s.Text(), "Window created") && !strings.Contains(s.Text(), "Session size")
	}, 3*uiTimeout); err != nil {
		t.Fatalf("the window messages never went: %v\n%s", err, term.Snapshot())
	}
	dir := artifactDir(t)
	pid := term.Pid()
	shimmerFrom := sampleIdle(t, pid, statsPath).stats["motion"]
	waitUntil(t, "the working row shimmers with the terminal focused", 3*uiTimeout, func() (bool, string) {
		now := sampleIdle(t, pid, statsPath).stats["motion"]
		return now >= shimmerFrom+2, fmt.Sprintf("motion frames %d, started at %d\n%s", now, shimmerFrom, term.Snapshot())
	})

	measure := func(name string) blurCost {
		t.Helper()
		start := sampleIdle(t, pid, statsPath)
		before := wire.n.Load()
		began := time.Now()
		pause(t, "count the "+name+" costs over a fixed window", blurWindow)
		end := sampleIdle(t, pid, statsPath)
		secs := time.Since(began).Seconds()
		c := blurCost{
			Motion: float64(end.stats["motion"]-start.stats["motion"]) / secs,
			Ctxsw:  float64(end.ctxsw-start.ctxsw) / secs,
			Wire:   float64(wire.n.Load()-before) / secs,
		}
		t.Logf("%s: motion=%.1f/s ctxsw=%.1f/s wire=%.0fB/s", name, c.Motion, c.Ctxsw, c.Wire)
		saveArtifact(t, term, dir, name)
		savePNG(t, term.Screen(), shot.XTermPalette(), dir, name)
		return c
	}

	focused := measure("focused")
	if focused.Motion < 4 {
		t.Fatalf("with the terminal focused the shimmer ran %.1f frames a second, want about 8: "+
			"the working row does not shimmer, so the blurred half proves nothing\n%s", focused.Motion, term.Snapshot())
	}

	if err := term.Type("\x1b[O"); err != nil {
		t.Fatal(err)
	}
	still, stillAt := sampleIdle(t, pid, statsPath).stats["motion"], time.Now()
	waitUntil(t, "the shimmer stops after the blur", 3*uiTimeout, func() (bool, string) {
		if time.Since(stillAt) < 400*time.Millisecond {
			return false, "waiting for a 400ms gap"
		}
		now := sampleIdle(t, pid, statsPath).stats["motion"]
		if now == still {
			return true, ""
		}
		state := fmt.Sprintf("motion frames went from %d to %d in %v", still, now, time.Since(stillAt).Round(time.Millisecond))
		still, stillAt = now, time.Now()
		return false, state
	})
	blurred := measure("blurred")

	if err := term.Type("\x1b[I"); err != nil {
		t.Fatal(err)
	}
	refocused := time.Now()
	first := sampleIdle(t, pid, statsPath)
	resumed := false
	resumeBy := refocused.Add(2 * time.Second)
	pace := newPollPace(pollMax)
	for time.Now().Before(resumeBy) {
		pace.waitUntil(resumeBy)
		if now := sampleIdle(t, pid, statsPath); now.stats["motion"] >= first.stats["motion"]+2 {
			resumed = true
			break
		}
	}
	resumedAfter := time.Since(refocused)

	report, _ := json.MarshalIndent(map[string]any{
		"window_s": blurWindow.Seconds(), "focused": focused, "blurred": blurred,
		"resumed_after_ms": resumedAfter.Milliseconds(),
	}, "", "  ")
	if err := os.WriteFile(filepath.Join(dir, "blur-cost.json"), report, 0o644); err != nil {
		t.Errorf("save blur-cost.json: %v", err)
	}
	t.Logf("costs in %s", filepath.Join(dir, "blur-cost.json"))

	var over []string
	if blurred.Motion > 0.4 {
		over = append(over, fmt.Sprintf("the shimmer ran %.1f frames a second with the terminal out of focus, want 0", blurred.Motion))
	}
	if blurred.Ctxsw > focused.Ctxsw/4 {
		over = append(over, fmt.Sprintf("the client made %.0f context switches a second out of focus and %.0f in focus", blurred.Ctxsw, focused.Ctxsw))
	}
	if blurred.Wire > float64(idleWireBudget)/idleWindow.Seconds() {
		over = append(over, fmt.Sprintf("the client wrote %.0f bytes a second with the terminal out of focus", blurred.Wire))
	}
	if !resumed {
		over = append(over, fmt.Sprintf("the shimmer did not come back within %v of the focus", resumedAfter.Round(time.Millisecond)))
	}
	if len(over) > 0 {
		t.Fatalf("blurred motion:\n  %s\n%s", strings.Join(over, "\n  "), term.Snapshot())
	}
}
