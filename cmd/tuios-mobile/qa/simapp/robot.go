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
	"sync"
	"time"
)

// Robot starts the UI test in robot, for the parts of the screen that belong to
// iOS. It comes to the front, so the app must start again after it. TUIOS_XCTESTRUN names the built test. It reports false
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
// "island" with "tap" or "hold" touches the Dynamic Island, "tap" touches what
// says arg on the Home Screen, the Lock Screen or in a question of iOS, and
// "open" does the same and waits for the app, with a swipe to the right when a
// touch does nothing. "shot" saves a picture in the file arg. "find" waits until iOS says arg
// there, "hides" fails when it does, and "clean" clears a notification that says
// it. "answer" touches Allow in the question of iOS that says arg, when it is there.
// "turn" turns the device "left", "right" or "up", "point" touches the app at "x,y",
// and "order" writes its elements to the file arg as assistive technology gets them.
// "see" and "touch" find what says
// arg in the app, also when iOS started it and not the test.
func (a *App) System(verb, arg string) {
	a.t.Helper()
	if err := a.tell(verb, arg); err != nil {
		a.t.Fatal(err)
	}
	answer, err := a.did(a.asked, time.Minute, nil)
	if err != nil || !strings.HasPrefix(answer, "ok") {
		a.t.Fatalf("%s UTC, %s %s: %v %s", time.Now().UTC().Format("15:04:05.000"), verb, arg, err, answer)
	}
	if answer != "ok" {
		a.t.Logf("%s %s: %s", verb, arg, answer)
	}
}

// Lock locks the device and wakes its screen again. iOS takes a second press only
// when the first is done: with one second between them the screen stays off.
func (a *App) Lock() {
	a.t.Helper()
	a.System("lock", "")
	time.Sleep(4 * time.Second)
	a.System("lock", "")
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

var (
	idle   = regexp.MustCompile(`([\d.]+)% idle`)
	calmed sync.Once
)

func (a *App) calm() {
	a.t.Helper()
	start := time.Now()
	for time.Since(start) < 4*time.Minute {
		out, err := exec.Command("top", "-l", "2", "-n", "10", "-s", "2", "-o", "cpu", "-stats", "command,cpu").Output()
		found := idle.FindAllSubmatchIndex(out, -1)
		if err != nil || found == nil {
			a.t.Logf("top does not say how busy this Mac is: %v", err)
			return
		}
		last := found[len(found)-1]
		free, _ := strconv.ParseFloat(string(out[last[2]:last[3]]), 64)
		a.t.Logf("%.0f s after the start of the simulator, this Mac is %.0f%% idle", time.Since(start).Seconds(), free)
		if free >= 50 {
			return
		}
		_, busy, _ := strings.Cut(string(out[last[1]:]), "COMMAND")
		a.t.Logf("the busy programs:%s", busy)
		time.Sleep(10 * time.Second)
	}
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
