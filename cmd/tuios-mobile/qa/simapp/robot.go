package simapp

import (
	"bytes"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// Robot starts the UI test in robot beside the app, for the parts of the screen
// that belong to iOS. TUIOS_XCTESTRUN names the built test. It reports false
// where there is none.
func (a *App) Robot() bool {
	a.t.Helper()
	run := os.Getenv("TUIOS_XCTESTRUN")
	if run == "" || a.device == "" {
		return false
	}
	dir := filepath.Join(a.dir, "robot")
	if err := os.Mkdir(dir, 0o755); err != nil {
		a.t.Fatal(err)
	}
	var out bytes.Buffer
	cmd := exec.Command("xcodebuild", "test-without-building", "-xctestrun", run, "-destination", "id="+a.device,
		"-parallel-testing-enabled", "NO", "-resultBundlePath", filepath.Join(dir, "result.xcresult"))
	cmd.Env = append(os.Environ(), "TEST_RUNNER_TUIOS_ROBOT="+dir)
	cmd.Stdout, cmd.Stderr = &out, &out
	if err := cmd.Start(); err != nil {
		a.t.Fatal(err)
	}
	ended := make(chan struct{})
	go func() {
		_ = cmd.Wait()
		close(ended)
	}()
	a.robot = dir
	a.t.Cleanup(func() {
		_ = a.tell("stop", "")
		select {
		case <-ended:
		case <-time.After(20 * time.Second):
			_ = cmd.Process.Kill()
			<-ended
		}
		if a.t.Failed() {
			a.t.Logf("the output of the robot:\n%s", out.Bytes()[max(0, out.Len()-6000):])
		}
	})
	if _, err := a.did(0, 3*time.Minute, ended); err != nil {
		a.t.Fatalf("the robot does not start: %v", err)
	}
	return true
}

// System touches iOS and not the app: "home" and "lock" press these buttons,
// "island" with "tap" or "hold" touches the Dynamic Island, and "tap" touches
// what says arg on the Home Screen, the Lock Screen or in a question of iOS.
func (a *App) System(verb, arg string) {
	a.t.Helper()
	if err := a.tell(verb, arg); err != nil {
		a.t.Fatal(err)
	}
	answer, err := a.did(a.asked, time.Minute, nil)
	if err != nil || answer != "ok" {
		a.t.Fatalf("%s %s: %v %s", verb, arg, err, answer)
	}
}

func (a *App) tell(verb, arg string) error {
	a.asked++
	next := filepath.Join(a.robot, "next")
	if err := os.WriteFile(next, []byte(strings.TrimSpace(fmt.Sprintf("%d %s %s", a.asked, verb, arg))), 0o644); err != nil {
		return err
	}
	return os.Rename(next, filepath.Join(a.robot, "ask"))
}

func (a *App) did(n int, within time.Duration, ended <-chan struct{}) (string, error) {
	for end := time.Now().Add(within); time.Now().Before(end); {
		data, err := os.ReadFile(filepath.Join(a.robot, "did"))
		if err != nil && !errors.Is(err, fs.ErrNotExist) {
			return "", err
		}
		number, answer, _ := strings.Cut(string(data), " ")
		if got, err := strconv.Atoi(number); err == nil && got == n {
			return answer, nil
		}
		select {
		case <-ended:
			return "", errors.New("its test ended")
		case <-time.After(100 * time.Millisecond):
		}
	}
	return "", fmt.Errorf("no answer in %s", within)
}

var idle = regexp.MustCompile(`([\d.]+)% idle`)

func (a *App) calm() {
	a.t.Helper()
	start, first := time.Now(), ""
	for time.Since(start) < 4*time.Minute {
		out, err := exec.Command("top", "-l", "2", "-n", "0", "-s", "2").Output()
		found := idle.FindAllSubmatch(out, -1)
		if err != nil || found == nil {
			a.t.Logf("top does not say how busy this Mac is: %v", err)
			return
		}
		now := string(found[len(found)-1][1])
		if first == "" {
			first = now
		}
		if free, _ := strconv.ParseFloat(now, 64); free >= 50 {
			a.t.Logf("this Mac is %s%% idle, and was %s%% idle %.0f s ago", now, first, time.Since(start).Seconds())
			return
		}
	}
	a.t.Logf("this Mac stays busy, and was %s%% idle after the start of the simulator", first)
}

func (a *App) stuck() {
	if _, err := a.Screen(); err == nil {
		return
	}
	name := strings.TrimSuffix(filepath.Base(a.path), ".app")
	busy, _ := exec.Command("top", "-l", "2", "-n", "12", "-s", "2", "-o", "cpu", "-stats", "pid,command,cpu").Output()
	a.t.Logf("the app does not answer. The busy programs:\n%s", busy[max(0, len(busy)-1200):])
	calls, err := exec.Command("sample", name, "2", "-mayDie").CombinedOutput()
	a.t.Logf("what the app does (%v):\n%s", err, calls[:min(len(calls), 12000)])
}
