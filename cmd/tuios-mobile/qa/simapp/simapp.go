// Package simapp drives a built MyGo app from a test: it reads the elements on
// the screen, presses and fills them, and takes pictures. It speaks the
// protocol of MyGo's automation plugin, which the app must import.
//
// TUIOS_APP names the app. A bundle (.app) runs in the iOS simulator that
// TUIOS_SIM names, "iPhone" or "iPad" or the start of a longer name, or in the one
// with the identifier TUIOS_SIM_ID. Any other file runs as a program: a build on
// MyGo's fake desktop (apptest.Install), which shows no window and needs no
// Xcode. Pictures go to the folder in TUIOS_SHOTS. Without TUIOS_APP the tests
// skip.
package simapp

import (
	"bufio"
	"bytes"
	"cmp"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
)

// App is a running app.
type App struct {
	t      testing.TB
	path   string
	dir    string
	sock   string
	device string
	id     string
	env    []string
	stop   func()
	robot  string
	asked  int
	told   bool
}

// Node is an element on the screen, as assistive technology reads it.
type Node struct {
	ID      string   `json:"id"`
	Role    string   `json:"role"`
	Label   string   `json:"label"`
	Value   string   `json:"value"`
	Actions []string `json:"actions"`
	States  []string `json:"states"`
}

// Start runs the app with env added to its environment, and ends it with the
// test. In the simulator the app is new: an older one goes with its files.
func Start(t testing.TB, env ...string) *App {
	t.Helper()
	path := os.Getenv("TUIOS_APP")
	if path == "" {
		t.Skip("set TUIOS_APP to a built app")
	}
	dir, err := os.MkdirTemp("/tmp", "simapp")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	a := &App{t: t, path: path, dir: dir, sock: filepath.Join(dir, "s")}
	a.env = append([]string{"MYGO_AUTOMATION=" + a.sock}, env...)
	if strings.HasSuffix(strings.TrimSuffix(path, "/"), ".app") {
		a.simulator()
	} else {
		a.program()
		t.Cleanup(func() { a.stop() })
	}
	t.Cleanup(a.failed)
	return a
}

func (a *App) program() {
	a.t.Helper()
	if a.stop != nil {
		a.stop()
		_ = os.Remove(a.sock)
	}
	log, err := os.Create(filepath.Join(a.dir, "log"))
	if err != nil {
		a.t.Fatal(err)
	}
	cmd := exec.Command(a.path)
	cmd.Env = append(os.Environ(), "HOME="+a.dir,
		"XDG_CONFIG_HOME="+filepath.Join(a.dir, ".config"),
		"XDG_CACHE_HOME="+filepath.Join(a.dir, ".cache"))
	cmd.Env = append(cmd.Env, a.env...)
	cmd.Stdout, cmd.Stderr = log, log
	if err := cmd.Start(); err != nil {
		a.t.Fatal(err)
	}
	a.stop = sync.OnceFunc(func() {
		_ = cmd.Process.Kill()
		_ = cmd.Wait()
		_ = log.Close()
	})
}

func (a *App) simulator() {
	a.t.Helper()
	var all struct {
		Devices map[string][]struct{ UDID, Name string }
	}
	if err := json.Unmarshal(a.simctl("list", "devices", "available", "-j"), &all); err != nil {
		a.t.Fatal(err)
	}
	want, newest, name := cmp.Or(os.Getenv("TUIOS_SIM"), "iPhone"), []int{}, ""
	for runtime, devices := range all.Devices {
		_, version, ok := strings.Cut(runtime, "SimRuntime.iOS-")
		if !ok || slices.Compare(numbers(version), newest) <= 0 {
			continue
		}
		for _, d := range devices {
			if id := os.Getenv("TUIOS_SIM_ID"); id == d.UDID || id == "" && strings.HasPrefix(d.Name, want) {
				a.device, newest = d.UDID, numbers(version)
				name = d.Name + ", iOS " + strings.ReplaceAll(version, "-", ".")
				break
			}
		}
	}
	if a.device == "" {
		a.t.Fatalf("no simulator has a name that starts with %q", want)
	}
	a.t.Log(name)
	id, err := exec.Command("plutil", "-extract", "CFBundleIdentifier", "raw", filepath.Join(a.path, "Info.plist")).Output()
	if err != nil {
		a.t.Fatalf("read the identifier of %s: %v", a.path, err)
	}
	a.id = strings.TrimSpace(string(id))
	a.simctl("bootstatus", a.device, "-b")
	if os.Getenv("CI") != "" {
		calmed.Do(a.calm)
	}
	_ = exec.Command("xcrun", "simctl", "status_bar", a.device, "override", "--time", "9:41", "--batteryState", "charged", "--batteryLevel", "100",
		"--cellularMode", "active", "--cellularBars", "4").Run()
	_ = exec.Command("xcrun", "simctl", "spawn", a.device, "defaults", "write", "com.apple.keyboard.preferences", "DidShowContinuousPathIntroduction", "-bool", "true").Run()
	_ = exec.Command("xcrun", "simctl", "uninstall", a.device, a.id).Run()
	a.simctl("install", a.device, a.path)
	a.noCamera()
	a.Launch()
	a.t.Cleanup(func() { _ = exec.Command("xcrun", "simctl", "terminate", a.device, a.id).Run() })
}

func (a *App) noCamera() {
	var all struct {
		Devices map[string][]struct{ UDID, DataPath string }
	}
	if err := json.Unmarshal(a.simctl("list", "devices", "-j"), &all); err != nil {
		a.t.Fatal(err)
	}
	for _, devices := range all.Devices {
		for _, d := range devices {
			if d.UDID != a.device {
				continue
			}
			row := "replace into access (service, client, client_type, auth_value, auth_reason, auth_version, flags) values ('kTCCServiceCamera', '" + a.id + "', 0, 0, 2, 1, 0)"
			if out, err := exec.Command("sqlite3", "-cmd", ".timeout 5000", filepath.Join(d.DataPath, "Library", "TCC", "TCC.db"), row).CombinedOutput(); err != nil {
				a.t.Logf("iOS will ask for the camera: %v: %s", err, out)
			}
		}
	}
}

func numbers(version string) []int {
	var out []int
	for part := range strings.SplitSeq(version, "-") {
		n, _ := strconv.Atoi(part)
		out = append(out, n)
	}
	return out
}

// Launch starts the app again, with the files that it has.
func (a *App) Launch() {
	a.t.Helper()
	if a.device == "" {
		a.program()
		return
	}
	_ = exec.Command("xcrun", "simctl", "terminate", a.device, a.id).Run()
	_ = os.Remove(a.sock)
	log := filepath.Join(a.dir, "log")
	out, err := os.Create(log)
	if err != nil {
		a.t.Fatal(err)
	}
	cmd := exec.Command("xcrun", "simctl", "launch", "--console-pty", "--terminate-running-process", a.device, a.id)
	cmd.Stdout, cmd.Stderr = out, out
	cmd.Env = os.Environ()
	for _, kv := range a.env {
		cmd.Env = append(cmd.Env, "SIMCTL_CHILD_"+kv)
	}
	if err := cmd.Start(); err != nil {
		a.t.Fatalf("start %s: %v", a.id, err)
	}
	go func() {
		_ = cmd.Wait()
		_ = out.Close()
	}()
}

// Close ends the app, as a person who throws it away does.
func (a *App) Close() {
	a.t.Helper()
	a.simctl("terminate", a.device, a.id)
}

// Snap saves a picture as Shot does, and does not wait until nothing moves. The
// robot takes it when it runs: simctl leaves out the Dynamic Island of iOS 27.
func (a *App) Snap(name string) {
	a.t.Helper()
	if dir := os.Getenv("TUIOS_SHOTS"); a.robot != "" && dir != "" {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			a.t.Fatal(err)
		}
		a.System("shot", filepath.Join(dir, name+".png"))
		return
	}
	if err := a.shot(name); err != nil {
		a.t.Fatalf("picture %s: %v", name, err)
	}
}

// Files returns the folder where the app keeps its files. The app makes it when
// it starts.
func (a *App) Files() string {
	a.t.Helper()
	home := a.dir
	if a.device != "" {
		home = strings.TrimSpace(string(a.simctl("get_app_container", a.device, a.id, "data")))
	}
	root := filepath.Join(home, "Library", "Application Support")
	if a.device == "" && runtime.GOOS == "linux" {
		root = filepath.Join(home, ".config")
	}
	found, _ := filepath.Glob(filepath.Join(root, "*"))
	name := strings.TrimSuffix(filepath.Base(a.path), ".app")
	if i := slices.IndexFunc(found, func(f string) bool { return filepath.Base(f) == name }); i >= 0 {
		return found[i]
	}
	if len(found) != 1 {
		a.t.Fatalf("the app keeps its files in %q", found)
	}
	return found[0]
}

// Hears listens to the log of iOS from now on, in this category, and to what says
// words about the app. The answer waits until iOS said it, and reports the time
// that took, and false when the limit passes.
func (a *App) Hears(category, words string) func(limit time.Duration) (time.Duration, bool) {
	a.t.Helper()
	cmd := exec.Command("xcrun", "simctl", "spawn", a.device, "log", "stream", "--style", "compact", "--predicate",
		"category == \""+category+"\" AND eventMessage CONTAINS \""+a.id+"\" AND eventMessage CONTAINS \""+words+"\"")
	out, err := cmd.StdoutPipe()
	if err != nil {
		a.t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		a.t.Fatal(err)
	}
	listens, heard := make(chan struct{}), make(chan struct{})
	go func() {
		defer func() { _ = cmd.Wait() }()
		var starts, says sync.Once
		for lines := bufio.NewScanner(out); lines.Scan(); {
			starts.Do(func() { close(listens) })
			if strings.Contains(lines.Text(), a.id) {
				says.Do(func() { close(heard) })
			}
		}
	}()
	a.t.Cleanup(func() { _ = cmd.Process.Kill() })
	select {
	case <-listens:
	case <-time.After(30 * time.Second):
		a.t.Fatal("the log of the simulator does not start")
	}
	return func(limit time.Duration) (time.Duration, bool) {
		start := time.Now()
		select {
		case <-heard:
			return time.Since(start), true
		case <-time.After(limit):
			return limit, false
		}
	}
}

// Log returns what the app wrote since its last start. When the simulator gives
// nothing, it is what the log of the simulator has of the app.
func (a *App) Log() string {
	log, _ := os.ReadFile(filepath.Join(a.dir, "log"))
	if a.device == "" || len(bytes.TrimSpace(log)) > 0 {
		return string(log)
	}
	name := strings.TrimSuffix(filepath.Base(a.path), ".app")
	system, err := exec.Command("xcrun", "simctl", "spawn", a.device, "log", "show", "--style", "compact", "--last", "10m", "--predicate", "process == \""+name+"\"").CombinedOutput()
	return fmt.Sprintf("no output, the log of the simulator (%v):\n%s", err, system)
}

// Look sets the appearance of the simulator, "dark" or "light", and its text
// size, as "large" (the default) or "accessibility-large".
func (a *App) Look(appearance, text string) {
	a.t.Helper()
	if a.device != "" {
		a.simctl("ui", a.device, "appearance", appearance)
		a.simctl("ui", a.device, "content_size", text)
		time.Sleep(time.Second)
		if got := strings.TrimSpace(string(a.simctl("ui", a.device, "content_size"))); got != text {
			a.t.Fatalf("the text size of the simulator is %q, want %q", got, text)
		}
	}
}

func (a *App) simctl(args ...string) []byte {
	a.t.Helper()
	var errs bytes.Buffer
	cmd := exec.Command("xcrun", append([]string{"simctl"}, args...)...)
	cmd.Stderr = &errs
	out, err := cmd.Output()
	if err != nil {
		a.t.Fatalf("simctl %s: %v\n%s", args[0], err, errs.Bytes())
	}
	return out
}

func (a *App) call(method string, params map[string]any, result any) error {
	nc, err := net.DialTimeout("unix", a.sock, time.Second)
	if err != nil {
		return err
	}
	defer func() { _ = nc.Close() }()
	_ = nc.SetDeadline(time.Now().Add(20 * time.Second))
	if err := json.NewEncoder(nc).Encode(map[string]any{"id": 1, "method": method, "params": params}); err != nil {
		return err
	}
	line, err := bufio.NewReader(nc).ReadBytes('\n')
	if err != nil {
		return err
	}
	var answer struct {
		Result json.RawMessage
		Error  *struct{ Code, Message string }
	}
	if err := json.Unmarshal(line, &answer); err != nil {
		return err
	}
	if answer.Error != nil {
		return errors.New(method + ": " + answer.Error.Code + ": " + answer.Error.Message)
	}
	if result == nil {
		return nil
	}
	return json.Unmarshal(answer.Result, result)
}

// Screen returns the elements on the screen.
func (a *App) Screen() ([]Node, error) {
	var tree struct{ Nodes []Node }
	err := a.call("tree", nil, &tree)
	return tree.Nodes, err
}

// Find waits until an element passes ok, and returns it. what names the
// element for the failure.
func (a *App) Find(what string, within time.Duration, ok func(Node) bool) Node {
	a.t.Helper()
	var nodes []Node
	var err error
	for end := time.Now().Add(within); ; time.Sleep(100 * time.Millisecond) {
		if nodes, err = a.Screen(); err == nil {
			if i := slices.IndexFunc(nodes, ok); i >= 0 {
				return nodes[i]
			}
		}
		if time.Now().After(end) {
			break
		}
	}
	var screen strings.Builder
	for _, n := range nodes {
		fmt.Fprintf(&screen, "\n%s %q %q", n.Role, n.Label, n.Value)
	}
	a.t.Fatalf("no %s after %s (%v). The screen:%s", what, within, err, screen.String())
	return Node{}
}

// See waits until text is on the screen.
func (a *App) See(text string, within time.Duration) Node {
	a.t.Helper()
	return a.Find(strconv.Quote(text), within, func(n Node) bool {
		return strings.Contains(n.Label, text) || strings.Contains(n.Value, text)
	})
}

// Gone waits until text is not on the screen.
func (a *App) Gone(text string, within time.Duration) {
	a.t.Helper()
	for end := time.Now().Add(within); time.Now().Before(end); time.Sleep(100 * time.Millisecond) {
		nodes, err := a.Screen()
		if err == nil && !slices.ContainsFunc(nodes, func(n Node) bool {
			return strings.Contains(n.Label, text) || strings.Contains(n.Value, text)
		}) {
			return
		}
	}
	a.t.Fatalf("%q is on the screen after %s", text, within)
}

// Press presses the element with the label.
func (a *App) Press(label string) {
	a.t.Helper()
	a.act("press", label, nil)
}

// PressLike presses the element with a label that starts with prefix, for a
// label that changes with the time or the work.
func (a *App) PressLike(prefix string) {
	a.t.Helper()
	a.actLike("press", prefix)
}

// Focus gives the keyboard to the element with a label that starts with prefix.
func (a *App) Focus(prefix string) {
	a.t.Helper()
	a.actLike("focus", prefix)
}

func (a *App) actLike(action, prefix string) {
	a.t.Helper()
	var err error
	for end := time.Now().Add(30 * time.Second); time.Now().Before(end); time.Sleep(200 * time.Millisecond) {
		n := a.Find(strconv.Quote(prefix)+" to "+action, 30*time.Second, func(n Node) bool { return strings.HasPrefix(n.Label, prefix) && slices.Contains(n.Actions, action) })
		if err = a.call("act", map[string]any{"id": n.ID, "action": action}, nil); err == nil {
			return
		}
	}
	a.t.Fatalf("%s %q: %v", action, prefix, err)
}

// Fill replaces the text of the field with the label.
func (a *App) Fill(label, text string) {
	a.t.Helper()
	a.act("setValue", label, map[string]any{"text": text})
}

// Type types text into the element that has the focus, and then presses key when
// it has a name, as "Enter".
func (a *App) Type(text, key string) {
	a.t.Helper()
	events := []map[string]any{{"type": "text", "text": text}}
	if key != "" {
		events = append(events, map[string]any{"type": "key", "key": key})
	}
	if err := a.call("input", map[string]any{"events": events}, nil); err != nil {
		a.t.Fatal(err)
	}
}

func (a *App) act(action, label string, params map[string]any) {
	a.t.Helper()
	n := a.Find(fmt.Sprintf("%q to %s", label, action), 20*time.Second, func(n Node) bool {
		return n.Label == label && slices.Contains(n.Actions, action) && !slices.Contains(n.States, "disabled")
	})
	all := map[string]any{"id": n.ID, "action": action}
	maps.Copy(all, params)
	if err := a.call("act", all, nil); err != nil {
		a.t.Fatal(err)
	}
}

// Shot saves a picture of the screen as name.png in TUIOS_SHOTS, when nothing
// moves on it. In the simulator two pictures some seconds apart must be the same,
// so that no banner of the system is over the app.
func (a *App) Shot(name string) {
	a.t.Helper()
	if os.Getenv("TUIOS_SHOTS") == "" {
		return
	}
	if a.device == "" {
		if err := a.call("idle", map[string]any{"timeout": 5000}, nil); err != nil {
			a.t.Logf("picture %s: %v", name, err)
		}
	}
	var last []byte
	for range 4 {
		if err := a.shot(name); err != nil {
			a.t.Fatalf("picture %s: %v", name, err)
		}
		now, err := os.ReadFile(filepath.Join(os.Getenv("TUIOS_SHOTS"), name+".png"))
		if a.device == "" || err == nil && bytes.Equal(now, last) {
			return
		}
		last = now
		time.Sleep(6 * time.Second)
	}
	a.t.Logf("picture %s: the screen still changes", name)
}

func (a *App) shot(name string) error {
	dir := os.Getenv("TUIOS_SHOTS")
	if dir == "" {
		return nil
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	file := filepath.Join(dir, name+".png")
	if a.device != "" {
		out, err := exec.Command("xcrun", "simctl", "io", a.device, "screenshot", file).CombinedOutput()
		if err != nil {
			return fmt.Errorf("%w: %s", err, out)
		}
		return nil
	}
	var got struct{ PNG string }
	if err := a.call("capture", nil, &got); err != nil {
		return err
	}
	data, err := base64.StdEncoding.DecodeString(got.PNG)
	if err != nil {
		return err
	}
	return os.WriteFile(file, data, 0o644)
}

func (a *App) failed() {
	if a.told {
		return
	}
	if dir := os.Getenv("TUIOS_SHOTS"); dir != "" {
		if err := cmp.Or(os.MkdirAll(dir, 0o755), os.WriteFile(filepath.Join(dir, "log-"+strings.ReplaceAll(a.t.Name(), "/", "-")+".txt"), []byte(a.Log()), 0o644)); err != nil {
			a.t.Logf("keep the log: %v", err)
		}
	}
	if !a.t.Failed() {
		return
	}
	a.told = true
	if err := a.shot("failed-" + strings.ReplaceAll(a.t.Name(), "/", "-")); err != nil {
		a.t.Logf("no picture of the failure: %v", err)
	}
	a.t.Logf("the picture of the failure is from %s, later than the failure", time.Now().UTC().Format("15:04:05.000"))
	if a.device != "" {
		a.stuck()
	}
	log := a.Log()
	a.t.Logf("the output of the app:\n%s", log[max(0, len(log)-8000):])
	if a.device != "" {
		name := strings.TrimSuffix(filepath.Base(a.path), ".app")
		says := "process == \"" + name + "\" AND (eventMessage CONTAINS[c] \"scene\" OR eventMessage CONTAINS[c] \"activit\" OR subsystem == \"" + a.id + "\")"
		card := "(category IN {\"activity.store\", \"CoverSheetActivities\"} OR process == \"chronod\" AND messageType >= 16) AND eventMessage CONTAINS \"" + a.id + "\""
		for _, find := range []struct{ what, says string }{{"the log of the app in the simulator", says}, {"the log of the card in the simulator", card}} {
			system, err := exec.Command("xcrun", "simctl", "spawn", a.device, "log", "show", "--style", "compact", "--last", "3m", "--predicate", find.says).CombinedOutput()
			a.t.Logf("%s (%v):\n%s", find.what, err, system[max(0, len(system)-16000):])
		}
	}
}
