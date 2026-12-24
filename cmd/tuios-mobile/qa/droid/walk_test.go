package droid

import (
	"cmp"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"
)

type step struct {
	name string
	full bool
	run  func(*walk)
}

type walk struct {
	*Device
	whole testing.TB
	m     *machine
	saw   map[string]bool
}

var steps = []step{
	{"start", false, (*walk).start},
	{"add-a-machine", false, (*walk).addMachine},
	{"tabs", false, (*walk).tabs},
}

// TestWalk goes through the app as a person does. Each step is a clip and
// pictures. A step that fails does not end the walk: the app starts again and
// the next step runs.
func TestWalk(t *testing.T) {
	d := Connect(t)
	device := cmp.Or(os.Getenv("TUIOS_DEVICE"), "device")
	full := os.Getenv("TUIOS_WALK") == "full"
	w := &walk{Device: d, whole: t, saw: map[string]bool{}}
	report := []string{"## " + device + " " + cmp.Or(os.Getenv("TUIOS_WALK"), "quick"), "", "| Step | Result | Time |", "|---|---|---|"}
	for i, s := range steps {
		if s.full && !full {
			continue
		}
		name, began := fmt.Sprintf("%02d-%s", i+1, s.name), time.Now()
		ok := t.Run(s.name, func(t *testing.T) {
			d.t = t
			defer func() { d.t = t }()
			end := d.Record(name)
			defer end()
			defer func() {
				if err := d.shot(name); err != nil {
					t.Logf("picture: %v", err)
				}
				for _, line := range crashes(d.Log()) {
					if !w.saw[line] {
						w.saw[line] = true
						t.Errorf("crash: %s", line)
					}
				}
			}()
			s.run(w)
		})
		d.t = t
		result := "passed"
		if !ok {
			result = "**failed**"
			d.Stop()
			d.Open()
		}
		report = append(report, fmt.Sprintf("| %s | %s | %d s |", name, result, int(time.Since(began).Seconds())))
	}
	if err := os.WriteFile(filepath.Join(d.shots, "report.md"), []byte(strings.Join(report, "\n")+"\n"), 0o644); err != nil {
		t.Error(err)
	}
}

func (w *walk) start() {
	ms := w.Open()
	w.See("Connect a machine", time.Minute)
	w.t.Logf("first frame after %d ms", ms)
	if w.KeyboardShows() {
		w.t.Error("the keyboard shows on the first page")
	}
}

var publicKey = regexp.MustCompile(`ssh-ed25519 [A-Za-z0-9+/=]+`)

// emulatorHost is the address of the computer that runs the emulator, seen
// from the emulator.
const emulatorHost = "10.0.2.2"

func (w *walk) addMachine() {
	w.m = startMachine(w.whole)
	port := w.m.listen()
	w.Tap("Scan the code")
	w.allow()
	w.See("Add a machine", 10*time.Second)
	w.Shot("pair")
	w.Key("BACK")
	w.Tap("Type an address")
	key := w.Find("the key of the device", 10*time.Second, func(n Node) bool { return publicKey.MatchString(n.Text + n.Desc) })
	w.m.trust(publicKey.FindString(key.Text + key.Desc))
	w.Fill("Address", emulatorHost+":"+port)
	w.Shot("address-keyboard")
	w.Fill("User", "qa")
	w.Key("BACK")
	w.Shot("address")
	w.Tap("Connect")
	w.allow()
	w.See("is connected", 40*time.Second)
	w.Shot("connected")
	w.Tap("Open Home")
	w.allow()
}

func (w *walk) tabs() {
	for _, name := range []string{"Projects", "Terminal", "More", "Home"} {
		w.Tap(name)
		time.Sleep(time.Second)
		w.Shot("tab-" + strings.ToLower(name))
		if w.Has("not in this build", 0) {
			w.t.Errorf("%s says that something is not in this build", name)
		}
		if name != "Terminal" && w.KeyboardShows() {
			w.t.Errorf("the keyboard shows on %s without a tap", name)
		}
	}
}

// allow answers the questions of Android about rights with yes.
func (w *walk) allow() {
	for range 3 {
		n, _, err := w.look(3*time.Second, func(n Node) bool {
			return strings.Contains(n.Package, "permissioncontroller") && n.Press && (n.is("While using the app") || n.is("Allow"))
		})
		if err != nil {
			return
		}
		w.TapNode(n)
		time.Sleep(500 * time.Millisecond)
	}
}
