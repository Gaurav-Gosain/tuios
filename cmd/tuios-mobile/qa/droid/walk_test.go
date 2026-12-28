package droid

import (
	"bytes"
	"cmp"
	"fmt"
	"image"
	"image/draw"
	"image/png"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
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
	m     *machine
	saw   map[string]bool
	code  string
	first int
	felt  []string
}

var steps = []step{
	{"start", false, (*walk).start},
	{"camera", false, (*walk).camera},
	{"pair", false, (*walk).addMachine},
	{"tabs", false, (*walk).tabs},
	{"pane", false, (*walk).pane},
	{"close-pane", false, (*walk).closePane},
	{"address", true, (*walk).address},
	{"feel", true, (*walk).feel},
	{"gestures", true, (*walk).gestures},
	{"search", true, (*walk).search},
	{"home-views", true, (*walk).homeViews},
	{"answer", true, (*walk).answerQuestion},
	{"agent-states", true, (*walk).agentStates},
	{"conversation", true, (*walk).conversation},
	{"terminal-scroll", true, (*walk).terminalScroll},
	{"terminal-select", true, (*walk).terminalSelect},
	{"pinch", true, (*walk).pinch},
	{"turn", true, (*walk).turn},
	{"long-press", true, (*walk).longPress},
	{"new-agent", true, (*walk).newAgent},
	{"files", true, (*walk).files},
	{"file-scroll", true, (*walk).fileScroll},
	{"more", true, (*walk).more},
	{"back", true, (*walk).backs},
	{"motion", true, (*walk).motion},
	{"notify", true, (*walk).notify},
	{"cards", true, (*walk).cards},
	{"background", true, (*walk).background},
	{"link-lost", true, (*walk).linkLost},
	{"crowd", true, (*walk).crowd},
}

// lentSteps are the steps for the device of a person. The quick part ends with
// "close-pane". What only a real device can show comes next.
var lentSteps = []string{
	"start", "pair", "pane", "close-pane",
	"feel", "gestures", "long-press", "pinch", "motion", "tabs", "search", "home-views", "answer", "agent-states", "conversation", "terminal-scroll", "terminal-select",
	"turn", "new-agent", "files", "file-scroll", "address", "back", "link-lost", "more", "crowd",
}

// smokeSteps show in a few minutes that the app works on a slow emulator.
var smokeSteps = []string{"start", "pair", "answer", "pane", "back"}

func named(names []string) []step {
	var out []step
	for _, name := range names {
		out = append(out, steps[slices.IndexFunc(steps, func(s step) bool { return s.name == name })])
	}
	return out
}

// plan returns the steps to go.
func plan(lent, full bool) []step {
	var out []step
	if !lent {
		for _, s := range steps {
			if full || !s.full {
				out = append(out, s)
			}
		}
		return out
	}
	names := lentSteps
	if !full {
		names = names[:slices.Index(names, "close-pane")+1]
	}
	return named(names)
}

// part returns one half of the full walk, for a runner with little time. Both
// halves start with the steps that the others need.
func part(all []step, which string) []step {
	cut := slices.IndexFunc(all, func(s step) bool { return s.name == "long-press" })
	switch {
	case cut < 0 || which == "":
		return all
	case which == "1":
		return all[:cut]
	}
	first := slices.DeleteFunc(slices.Clone(all[:cut]), func(s step) bool { return s.name != "start" && s.name != "pair" && s.name != "pane" })
	return append(first, all[cut:]...)
}

// TestWalk goes through the app as a person does. Each step is a clip and
// pictures. A step that fails does not end the walk: the app starts again and
// the next step runs.
func TestWalk(t *testing.T) {
	d := Connect(t)
	device := cmp.Or(os.Getenv("TUIOS_DEVICE"), "device")
	full := os.Getenv("TUIOS_WALK") == "full"
	smoke := os.Getenv("TUIOS_WALK") == "smoke"
	todo := part(plan(lent, full), os.Getenv("TUIOS_PART"))
	if smoke {
		todo = named(smokeSteps)
	}
	if only := os.Getenv("TUIOS_STEPS"); only != "" {
		todo = named(strings.Split(only, ","))
	}
	w := &walk{Device: d, saw: map[string]bool{}}
	report := []string{"## " + device + " " + cmp.Or(os.Getenv("TUIOS_WALK"), "quick"), "", "| Step | Result | Time |", "|---|---|---|"}
	for i, s := range todo {
		name, began := fmt.Sprintf("%02d-%s", i+1, s.name), time.Now()
		ok := t.Run(s.name, func(t *testing.T) {
			d.t = t
			if w.m != nil {
				w.m.t = t
			}
			if s.name != "motion" && s.name != "feel" && !lent && !smoke {
				defer w.film(name, true)()
			}
			defer func() {
				if err := d.shot(name); err != nil {
					t.Logf("picture: %v", err)
				}
				for _, line := range append(crashes(d.Log()), d.Ends()...) {
					if !w.saw[line] {
						w.saw[line] = true
						if strings.Contains(line, "ANR in ") && os.Getenv("TUIOS_SLOW") != "" {
							w.note("Android waited 5 s for the app in the step %s. The emulator draws without a graphics card", s.name)
							continue
						}
						t.Errorf("crash: %s", line)
					}
				}
			}()
			s.run(w)
		})
		d.t = t
		if w.m != nil {
			w.m.t = t
		}
		result := "passed"
		if !ok {
			result = "**failed**"
			d.again()
			if !lent && d.left == "" {
				w.settle()
			}
		}
		report = append(report, fmt.Sprintf("| %s | %s | %d s |", name, result, int(time.Since(began).Seconds())))
		if d.left != "" {
			report = append(report, "", "The walk ends here: "+d.left+".")
			t.Errorf("the walk ends: %s", d.left)
			break
		}
	}
	report = append(report, "", fmt.Sprintf("First frame after %d ms.", w.first), "")
	report = append(report, w.felt...)
	if err := os.WriteFile(filepath.Join(d.shots, "report.md"), []byte(strings.Join(report, "\n")+"\n"), 0o644); err != nil {
		t.Error(err)
	}
}

func (w *walk) start() {
	w.first = w.Open()
	w.See("Connect a machine", time.Minute)
	w.t.Logf("first frame after %d ms", w.first)
	if w.KeyboardShows() {
		w.t.Error("the keyboard shows on the first page")
	}
	if !lent {
		w.dumps()
	}
}

// dumps saves what Android says about the windows and layers while the app
// rests. It names other apps, so a lent device never does this.
func (w *walk) dumps() {
	w.t.Helper()
	time.Sleep(10 * time.Second)
	for name, args := range map[string][]string{"activities": {"activity", "activities"}, "windows": {"window", "windows"}, "layers": {"SurfaceFlinger"}} {
		out, err := w.try(append([]string{"shell", "dumpsys"}, args...)...)
		if err == nil {
			err = os.WriteFile(filepath.Join(w.shots, "android-"+name+".txt"), []byte(out), 0o644)
		}
		if err != nil {
			w.t.Logf("%s: %v", name, err)
		}
	}
}

// emulatorHost is the address of the computer that runs the emulator, seen
// from the emulator.
const emulatorHost = "10.0.2.2"

// camera says no when Android asks for the camera, and then allows it in the
// settings of the device. The page must help after both. While the camera
// shows, the screen never rests and Android gives no elements, so a picture is
// all that there is of it. The camera is off again for the steps after this.
func (w *walk) camera() {
	if strings.TrimSpace(w.shell("pm has-feature android.hardware.camera.any || true")) != "true" {
		w.t.Skip("this device has no camera")
	}
	w.refuse = true
	w.Tap("Scan the code")
	w.TapNode(w.Find("the question about the camera", 15*time.Second, func(n Node) bool {
		return strings.Contains(n.Package, "permissioncontroller") && n.Press && strings.HasPrefix(n.Text, "Don")
	}))
	w.refuse = false
	w.See("Open the device settings", 10*time.Second)
	w.See("Paste", 5*time.Second)
	w.page("camera-refused", false)

	if strings.Contains(w.shell("dumpsys media.camera | head -40"), "Number of camera devices: 0") {
		return
	}
	w.Stop()
	w.shell("pm", "grant", pkg, "android.permission.CAMERA")
	w.Open()
	w.Tap("Scan the code")
	time.Sleep(6 * time.Second)
	w.Shot("camera-allowed")
	w.Stop()
	w.shell("pm", "revoke", pkg, "android.permission.CAMERA")
	time.Sleep(2 * time.Second)
	w.Open()
	w.See("Connect a machine", 30*time.Second)
}

func (w *walk) addMachine() {
	w.m = startMachine(w.whole)
	w.m.listen()
	p := w.m.pair(w.reach)
	w.root("More")
	if !w.Has("Add a machine", 5*time.Second) {
		w.t.Log("the first tap on More is lost")
		w.root("More")
	}
	w.Tap("Add a machine")
	w.page("pair", false)
	w.Fill("Link from tuios pair", p.link)
	w.Shot("pair-link")
	if got := w.Holds("Link from tuios pair"); got == p.link || lent {
		w.Tap("Connect")
	} else {
		w.t.Logf("typed %d signs, and the field holds %d: the keyboard changed the link. The link opens the app now", len(p.link), len(got))
		w.Stop()
		w.shell("am", "start", "-W", "-a", "android.intent.action.VIEW", "-d", "'"+p.link+"'", pkg)
	}
	code := p.accept(w.t, func() {
		w.See("Code on this device", 15*time.Second)
		w.Shot("pair-code")
		w.code = ""
		if n, _, err := w.look(5*time.Second, func(n Node) bool { return sixDigits.MatchString(n.Text) }); err == nil {
			w.code = strings.ReplaceAll(n.Text, " ", "")
		}
	})
	if w.code != code {
		w.t.Errorf("the device shows the code %q and the machine %q", w.code, code)
	}
	w.m.allow()
	w.See("is connected", 40*time.Second)
	w.page("connected", false)
	w.Tap("Open Home")
	w.page("home-first", false)
}

var sixDigits = regexp.MustCompile(`^\d{3} \d{3}$`)

// address types an address where nothing answers. The page must say so.
func (w *walk) address() {
	w.root("More")
	w.Tap("Add a machine")
	w.TapNode(w.prefix("Type an address"))
	w.Fill("Address", map[bool]string{true: "127.0.0.1", false: emulatorHost}[lent]+":9")
	w.Fill("User", "qa")
	w.Shot("address-typed")
	w.Key("BACK")
	before := w.page("address", false)
	w.Tap("Connect")
	time.Sleep(2 * time.Second)
	if _, _, err := w.look(35*time.Second, func(n Node) bool { return n.is("Connect") && n.Press }); err != nil {
		w.t.Error("the page still tries after 35 seconds")
	}
	if same(before, w.page("address-refused", false)) {
		w.t.Error("the page does not say that nothing answers")
	}
}

// badWords are words of a fault that a person must never see.
var badWords = regexp.MustCompile(`(?i)not in this build|absolute path|unknown verb|nil pointer|invalid argument|unexpected end|(^|\s)error:`)

// page waits until the screen is still, takes its picture and reads it for
// faults. typing says that a keyboard on the screen is what the person asked
// for.
func (w *walk) page(name string, typing bool) []Node {
	w.t.Helper()
	time.Sleep(900 * time.Millisecond)
	if !lent {
		w.settle()
	}
	w.Shot(name)
	nodes, err := w.Screen()
	if err != nil {
		w.t.Errorf("%s: read the screen: %v", name, err)
	}
	for _, n := range nodes {
		if n.Package == pkg && !strings.HasPrefix(n.Desc, "Terminal ") && badWords.MatchString(n.Text+"\n"+n.Desc) {
			w.t.Errorf("%s: the screen says %q", name, strings.TrimSpace(n.Text+" "+n.Desc))
		}
	}
	if !typing && w.KeyboardShows() {
		w.t.Errorf("%s: the keyboard shows without a tap on a text", name)
		w.Key("BACK")
	}
	return nodes
}

// root goes back until the main screens are in reach, and opens one.
func (w *walk) root(tab string) {
	w.t.Helper()
	w.tab(tab)
	w.top()
}

// tab opens a tab and leaves the page as the tab shows it.
func (w *walk) tab(tab string) {
	w.t.Helper()
	w.Open()
	for range 7 {
		n, _, err := w.look(1500*time.Millisecond, func(n Node) bool { return n.is(tab) && n.Press })
		if err == nil {
			w.press(n)
			return
		}
		w.Key("BACK")
		time.Sleep(500 * time.Millisecond)
		w.Open()
	}
	w.t.Fatalf("Back does not lead to the tab %s", tab)
}

// press touches a tab, and touches it again when the screen stays the same. An
// app that just started on a slow emulator does not take the first touch.
func (w *walk) press(n Node) {
	w.t.Helper()
	before, _ := w.Screen()
	for range 3 {
		w.TapNode(n)
		time.Sleep(500 * time.Millisecond)
		if now, err := w.Screen(); lent || err == nil && !same(before, now) {
			return
		}
	}
}

// top leaves the pages that a tab still had open. A tablet shows the tabs beside
// them.
func (w *walk) top() {
	w.t.Helper()
	for range 6 {
		back, _, err := w.look(0, func(n Node) bool { return n.is("Back") && n.Press })
		if err != nil {
			return
		}
		w.TapNode(back)
		time.Sleep(500 * time.Millisecond)
	}
}

func (w *walk) prefix(label string) Node {
	w.t.Helper()
	return w.Find(fmt.Sprintf("a button that starts with %q", label), 15*time.Second, func(n Node) bool {
		return n.Press && (strings.HasPrefix(n.Text, label) || strings.HasPrefix(n.Desc, label))
	})
}

// shop opens the terminals of the project, with one pane in front.
func (w *walk) shop(name string) {
	w.t.Helper()
	w.root("Projects")
	w.Tap("Open the terminal of shop")
	w.See("Terminal ", 20*time.Second)
	if n, _, err := w.look(3*time.Second, func(n Node) bool { return n.is(name) && n.Press }); err == nil {
		w.TapNode(n)
	}
	w.terminal(name)
}

// shopFar is shop for a pane that is not in the part of the row that shows.
func (w *walk) shopFar(name string) {
	w.t.Helper()
	w.root("Projects")
	w.Tap("Open the terminal of shop")
	w.See("Terminal ", 20*time.Second)
	for range 25 {
		n, nodes, err := w.look(0, func(n Node) bool { return n.is(name) && n.Press })
		if err == nil {
			w.TapNode(n)
			break
		}
		i := slices.IndexFunc(nodes, func(n Node) bool { return n.Press && strings.HasPrefix(n.Text, "agent") })
		if i < 0 {
			break
		}
		_, y := nodes[i].At.center()
		w.Drag(w.width*4/5, y, w.width/5, y, 250*time.Millisecond)
		time.Sleep(400 * time.Millisecond)
		if now, err := w.Screen(); err == nil && same(nodes, now) {
			w.t.Errorf("the row of terminals does not move to %s", name)
			break
		}
	}
	w.terminal(name)
}

func (w *walk) terminal(name string) Node {
	w.t.Helper()
	return w.Find("the terminal "+name, 15*time.Second, func(n Node) bool { return n.is("Terminal " + name) })
}

func (w *walk) tabs() {
	for _, name := range []string{"Projects", "Terminal", "More", "Home"} {
		w.tab(name)
		w.page("tab-"+strings.ToLower(name), false)
	}
}

func (w *walk) pane() {
	before := w.memory("before the first pane")
	w.m.open("alpha")
	w.m.open("beta")
	w.shop("alpha")
	w.page("pane", false)
	if after := w.memory("with the first panes"); before > 0 && after-before > paneMemory {
		w.t.Errorf("the first panes cost %d MB, more than %d", after-before, paneMemory)
	}
	x, y := w.terminal("alpha").At.center()
	w.TapAt(x, y)
	time.Sleep(1500 * time.Millisecond)
	if !w.KeyboardShows() {
		w.t.Log("the first tap makes the pane active, without the keyboard")
		w.TapAt(x, y)
		time.Sleep(1500 * time.Millisecond)
		if !w.KeyboardShows() {
			w.t.Error("a second tap on the terminal does not bring the keyboard")
		}
	}
	if kind, ok := w.EditorKind(); !ok {
		w.t.Error("Android does not say what the keyboard got from the terminal")
	} else if faults := editorFaults(kind); len(faults) > 0 {
		w.t.Errorf("in the terminal, the keyboard %s (inputType 0x%x)", strings.Join(faults, ", "), kind)
	}
	w.Type("echo walk $((40+2))")
	w.Key("ENTER")
	w.until("the pane runs the command", 10*time.Second, func() bool { return strings.Contains(w.m.screen("alpha"), "walk 42") })
	w.See("walk 42", 10*time.Second)
	w.page("pane-typed", true)
	w.Key("BACK")
	w.page("pane-keyboard-closed", false)
}

func (w *walk) until(what string, within time.Duration, ok func() bool) time.Duration {
	w.t.Helper()
	began := time.Now()
	for !ok() {
		if time.Since(began) > within {
			w.t.Fatalf("not after %s: %s", within, what)
		}
		time.Sleep(40 * time.Millisecond)
	}
	return time.Since(began)
}

// closePane closes a pane here and then one on the machine. The other side must
// follow within a second.
func (w *walk) closePane() {
	for _, name := range []string{"gamma", "delta"} {
		w.m.open(name)
	}
	w.shop("gamma")
	w.page("close-before", false)
	x := w.button("Close gamma")
	gone, over := make(chan time.Time, 1), time.Now().Add(30*time.Second)
	go func() {
		for time.Now().Before(over) {
			if out, err := w.m.command("list-windows", "-s", "shop", "--json").Output(); err == nil && !strings.Contains(string(out), `"gamma"`) {
				gone <- time.Now()
				return
			}
		}
		close(gone)
	}()
	w.TapNode(x)
	began := time.Now()
	time.Sleep(200 * time.Millisecond)
	w.Shot("close-tapped")
	if n, _, err := w.look(0, func(n Node) bool { return n.Press && (n.is("Close it") || n.is("Close")) }); err == nil {
		w.TapNode(n)
		began = time.Now()
	}
	at, ok := <-gone
	if !ok {
		w.t.Fatal("the pane still runs on the machine 30 s after the tap on x")
	}
	took := max(0, at.Sub(began))
	w.note("The machine closes a pane %d ms after the tap on x", took.Milliseconds())
	if took > time.Second {
		w.t.Errorf("the pane still runs on the machine %.1f s after the tap on x", took.Seconds())
	}
	w.page("close-after", false)

	w.See("delta", 15*time.Second)
	w.m.run("close-window", "-s", "shop", w.m.id("delta"))
	time.Sleep(time.Second)
	w.Shot("closed-on-the-machine")
	if w.Has("delta", 0) {
		w.t.Error("a pane that is closed on the machine still shows after one second")
		w.Gone("delta", 20*time.Second)
	}
}

func (w *walk) homeViews() {
	w.m.open("builder", "sh", "-c", "sleep 900")
	w.m.agent("builder", "working", "", "Builds the shop")
	for _, view := range []string{"Start work", "By project", "Needs you"} {
		w.root("Home")
		w.Tap("Change the look of Home")
		w.page("home-choice", false)
		w.TapNode(w.prefix(view))
		time.Sleep(500 * time.Millisecond)
		if n, _, err := w.look(0, func(n Node) bool { return n.is("Close") && n.Press }); err == nil {
			w.TapNode(n)
		} else {
			w.Key("BACK")
		}
		w.page("home-"+strings.ReplaceAll(strings.ToLower(view), " ", "-"), false)
	}
}

func (w *walk) answerQuestion() {
	w.root("Home")
	w.m.asks("tester", "go test ./... -count=1")
	w.See("Run this command?", 30*time.Second)
	w.page("question", false)
	w.Tap("Allow once")
	time.Sleep(300 * time.Millisecond)
	w.Shot("question-answered")
	if got := w.m.answer("tester", 10*time.Second); !strings.Contains(got, "allow") {
		w.t.Errorf("Allow once reaches the agent as %q", got)
	}
	w.Gone("Run this command?", 10*time.Second)

	w.m.asks("breaker", "rm -rf build")
	w.See("Run this command?", 30*time.Second)
	w.page("question-risky", false)
	w.Tap("Reject")
	if got := w.m.answer("breaker", 10*time.Second); !strings.Contains(got, "deny") {
		w.t.Errorf("Reject reaches the agent as %q", got)
	}
	w.page("question-gone", false)
}

func (w *walk) agentStates() {
	w.root("Home")
	w.m.open("worker", "sh", "-c", "sleep 900")
	w.m.agent("worker", "working", "", "Counts the lamps")
	w.See("worker", 15*time.Second)
	w.page("agent-works", false)
	w.m.agent("worker", "needs_input", "question", "Which lamp is first?")
	w.See("Which lamp is first?", 15*time.Second)
	w.page("agent-asks", false)
	w.m.agent("worker", "done", "", "All lamps counted")
	w.Gone("Which lamp is first?", 15*time.Second)
	w.page("agent-done", false)
}

// writer opens the conversation of an agent that has talked for a while.
func (w *walk) writer() {
	w.t.Helper()
	const turns = 40
	if !w.m.has("writer") {
		w.m.open("writer", "claude")
		w.m.agent("writer", "idle", "", "")
		w.m.talks("writer", turns)
	}
	w.root("Projects")
	if all, _, err := w.look(3*time.Second, func(n Node) bool { return n.Press && strings.HasPrefix(n.Text, "Show all") }); err == nil {
		w.TapNode(all)
	}
	n, ok := w.below("writer")
	if !ok {
		w.t.Fatal("Projects has no row for the agent writer")
	}
	w.TapNode(n)
	w.See(fmt.Sprintf("Answer %d", turns), 20*time.Second)
}

// note writes a measurement in the report.
func (w *walk) note(format string, args ...any) {
	line := fmt.Sprintf(format, args...)
	w.t.Log(line)
	w.felt = append(w.felt, "- "+line)
}

// fling scrolls a part of the screen up and down, and notes the frames.
func (w *walk) fling(what string, at Rect) {
	w.t.Helper()
	x := at.X1 + (at.X2-at.X1)*2/3
	from, to := at.Y1+(at.Y2-at.Y1)*4/5, at.Y1+(at.Y2-at.Y1)/5
	end := w.film("feel-"+strings.ReplaceAll(what, " ", "-"), false)
	for _, way := range [][2]int{{to, from}, {from, to}} {
		f := w.Drawn(func() {
			w.Drag(x, way[0], x, way[1], 120*time.Millisecond)
			time.Sleep(900 * time.Millisecond)
		})
		w.note("Scroll of the %s: %s", what, f)
	}
	end()
	w.Drag(x, to, x, from, 120*time.Millisecond)
	moving := w.rate()
	time.Sleep(4 * time.Second)
	w.note("Screen while the %s moves: %s. After 4 s of rest: %s", what, moving, w.rate())
}

// crowd measures the scroll of Home with thirty agents, and of a pane with much
// output. It is the last step, because its panes stay.
func (w *walk) crowd() {
	for i := range 30 {
		name := fmt.Sprintf("agent%02d", i+1)
		w.m.open(name, "sh", "-c", "sleep 3600")
		w.m.agent(name, "working", "", "Paints lamp "+strconv.Itoa(i+1))
	}
	w.root("Home")
	w.See("agent", 20*time.Second)
	w.allRows()
	w.page("crowd-home", false)
	w.fling("Home with 30 agents", Rect{w.width / 12, w.high / 3, w.width * 5 / 12, w.high * 5 / 6})
	w.m.open("flood", "sh", "-c", "seq 1 20000; exec cat")
	w.shopFar("flood")
	w.See("20000", 30*time.Second)
	w.fling("pane with 20000 lines", w.terminal("flood").At)
	w.memory("with 30 agents and 20000 lines")
}

// allRows opens the group of Home that shows only its first rows.
func (w *walk) allRows() {
	w.t.Helper()
	w.TapNode(w.Find("the button for the other rows", 5*time.Second, func(n Node) bool { return n.Press && strings.HasSuffix(n.Text, " more") }))
	time.Sleep(time.Second)
}

// feel measures what a hand feels: even frames while things move, what the
// keyboard is told, and the short buzz of a long press.
func (w *walk) feel() {
	w.memory("before scrolling")
	w.writer()
	w.fling("conversation", Rect{0, w.high / 6, w.width, w.high * 5 / 6})
	w.m.open("numbers", "sh", "-c", "seq 1 500; exec cat")
	w.shop("numbers")
	w.See("500", 15*time.Second)
	w.fling("terminal", w.terminal("numbers").At)

	x, y := w.terminal("numbers").At.center()
	end := w.film("feel-keyboard", false)
	if at := w.terminal("numbers"); !at.Focused {
		w.TapAt(x, y)
		time.Sleep(700 * time.Millisecond)
		if w.KeyboardShows() {
			w.Key("BACK")
			time.Sleep(700 * time.Millisecond)
		}
	}
	w.note("Keyboard opens: %s", w.Drawn(func() {
		w.TapAt(x, y)
		time.Sleep(1200 * time.Millisecond)
	}))
	if kind, ok := w.EditorKind(); ok {
		w.note("The keyboard gets inputType 0x%x from the terminal", kind)
		if faults := editorFaults(kind); len(faults) > 0 {
			w.t.Errorf("in the terminal, the keyboard %s", strings.Join(faults, ", "))
		}
	} else {
		w.t.Error("Android does not say what the keyboard got from the terminal")
	}
	w.Shot("feel-keyboard-open")
	w.note("Keyboard closes: %s", w.Drawn(func() {
		w.Key("BACK")
		time.Sleep(1200 * time.Millisecond)
	}))
	end()

	w.folder()
	if n, ok := w.row("server.log"); ok {
		w.TapNode(n)
		time.Sleep(2 * time.Second)
		w.fling("file", Rect{w.width / 3, w.high / 6, w.width, w.high * 5 / 6})
	}

	for _, c := range []struct{ tab, label string }{{"Home", "New"}, {"Projects", "Menu of shop"}, {"More", "Settings"}} {
		w.root(c.tab)
		n := w.prefix(c.label)
		w.note("%s opens: %s", c.label, w.Drawn(func() {
			w.TapNode(n)
			time.Sleep(900 * time.Millisecond)
		}))
		w.note("%s closes: %s", c.label, w.Drawn(func() {
			w.Key("BACK")
			time.Sleep(900 * time.Millisecond)
		}))
	}
	w.memory("after scrolling, New, a menu and Settings")
}

// rate says how often the screen draws now, and what Android allows the app.
func (w *walk) rate() string {
	out, _ := w.try("shell", "dumpsys SurfaceFlinger | grep -E 'renderRate=|displayManagerPolicy='")
	rate, most := renderRate.FindStringSubmatch(out), allowedRate.FindStringSubmatch(out)
	if rate == nil || most == nil {
		return "not known"
	}
	return rate[1] + " Hz, " + most[1] + " Hz allowed"
}

var (
	renderRate  = regexp.MustCompile(`renderRate=([\d.]+)`)
	allowedRate = regexp.MustCompile(`render=\[[\d.]+ Hz, ([\d.]+) Hz\]`)
)

// gestures moves things with a finger: a row to the side, and a sheet down.
var digits = regexp.MustCompile(`\d+`)

// settle waits until the words of two screens after each other are the same. An
// emulator without a graphics card draws a few frames in a second, so a new
// page takes a while there. Clocks do not count.
func (w *walk) settle() {
	last := "?"
	for end := time.Now().Add(8 * time.Second); time.Now().Before(end); time.Sleep(200 * time.Millisecond) {
		nodes, err := w.Screen()
		if err != nil {
			continue
		}
		now := digits.ReplaceAllString(words(nodes), "0")
		if now == last {
			return
		}
		last = now
	}
}

// paneMemory is the most that the first panes may cost, in MB. They cost 77 when
// each kept a picture of its round corners, and 5 without.
const paneMemory = 35

// memory notes and returns what the app holds, in MB.
func (w *walk) memory(when string) int {
	out := w.shell("dumpsys", "meminfo", pkg)
	name := "memory-" + strings.Join(strings.FieldsFunc(when, func(r rune) bool { return r == ' ' || r == ',' }), "-") + ".txt"
	if err := os.WriteFile(filepath.Join(w.shots, name), []byte(out), 0o644); err != nil {
		w.t.Log(err)
	}
	found := regexp.MustCompile(`TOTAL PSS:\s+(\d+)`).FindStringSubmatch(out)
	if found == nil {
		return 0
	}
	total := megabytes(found[1])
	w.note("Memory %s: %d MB (%s)", when, total, strings.Join(memoryParts(out), ", "))
	return total
}

func megabytes(kb string) int {
	n, _ := strconv.Atoi(kb)
	return (n + 512) / 1024
}

var memoryPart = regexp.MustCompile(`(?m)^\s+(Java Heap|Native Heap|Code|Graphics|Private Other|System):\s+(\d+)`)

// memoryParts returns the classes of the App Summary.
func memoryParts(out string) []string {
	var parts []string
	for _, m := range memoryPart.FindAllStringSubmatch(out, -1) {
		parts = append(parts, fmt.Sprintf("%s %d", strings.ToLower(m[1]), megabytes(m[2])))
	}
	return parts
}

// builder is an agent at work. Its state ends after a while, so each step that
// needs it says it again.
func (w *walk) builder() {
	w.t.Helper()
	w.m.open("builder", "sh", "-c", "sleep 3600")
	w.m.agent("builder", "working", "", "Builds the shop")
}

func (w *walk) gestures() {
	w.builder()
	w.root("Home")
	row := w.prefix("builder").At
	y := (row.Y1 + row.Y2) / 2
	before, _ := w.Buzzes()
	end := w.film("gesture-row", false)
	w.note("A row follows the finger: %s", w.Drawn(func() {
		w.Drag(row.X2-(row.X2-row.X1)/8, y, row.X1+(row.X2-row.X1)/2, y, 400*time.Millisecond)
		time.Sleep(700 * time.Millisecond)
	}))
	end()
	nodes := w.page("row-swiped", false)
	after, _ := w.Buzzes()
	w.note("Swipe of a row: %d new vibrations", len(after)-len(before))
	w.t.Logf("the row offers:%s", words(slices.DeleteFunc(slices.Clone(nodes), func(n Node) bool { return n.At.Y2 < row.Y1 || n.At.Y1 > row.Y2 })))

	w.root("Projects")
	w.TapNode(w.prefix("Menu of shop"))
	time.Sleep(900 * time.Millisecond)
	top := w.Find("the title of the sheet", 5*time.Second, func(n Node) bool { return n.is("Close") && n.Press }).At
	end = w.film("gesture-sheet", false)
	w.note("A sheet follows the finger: %s", w.Drawn(func() {
		w.Drag(w.width/2, (top.Y1+top.Y2)/2, w.width/2, w.high*9/10, 500*time.Millisecond)
		time.Sleep(700 * time.Millisecond)
	}))
	end()
	if w.Has("Rename the project", 0) {
		w.t.Error("a sheet that a finger pulls down stays open")
		w.Key("BACK")
	}

	for _, name := range []string{"Terminal", "More", "Home", "Projects"} {
		if !w.Has("More", 0) {
			w.root("Home")
		}
		at := w.Find("the tab "+name, 5*time.Second, func(n Node) bool { return n.is(name) && n.Press })
		end := w.film("gesture-tab-"+strings.ToLower(name), false)
		w.note("Change to the tab %s: %s", name, w.Drawn(func() {
			w.TapNode(at)
			time.Sleep(900 * time.Millisecond)
		}))
		end()
	}
}

// search looks for an agent, a project and a setting.
func (w *walk) search() {
	w.builder()
	w.root("Home")
	w.prefix("builder")
	w.Tap("Search")
	w.page("search", true)
	for word, want := range map[string]string{"build": "builder", "shop": "shop", "haptic": "Haptics", "zzzz": "Nothing has these words"} {
		field := w.Find("the search field", 5*time.Second, func(n Node) bool { return strings.HasSuffix(n.Class, "EditText") })
		w.TapNode(field)
		time.Sleep(500 * time.Millisecond)
		for range len(field.Text) {
			w.Key("DEL")
		}
		w.Type(word)
		nodes := w.page("search-"+word, true)
		if !slices.ContainsFunc(nodes, func(n Node) bool { return !strings.HasSuffix(n.Class, "EditText") && n.says(want) }) {
			w.t.Errorf("a search for %q does not show %q. The screen:%s", word, want, words(nodes))
		}
	}
}

func (w *walk) conversation() {
	w.writer()
	w.root("Home")
	if !w.Has("writer", 5*time.Second) {
		w.t.Error("Home does not show an agent that waits for its next task")
		w.Shot("home-without-agent")
	}
	w.writer()
	w.page("talk", false)
	w.scroll(1)
	w.page("talk-older", false)
	w.scroll(-1)
	box := w.Find("the message box", 10*time.Second, func(n Node) bool {
		return strings.HasSuffix(n.Class, "EditText") && !strings.HasPrefix(n.Desc, "Terminal")
	})
	w.TapNode(box)
	time.Sleep(time.Second)
	w.Type("please go on")
	w.page("talk-typed", true)
	w.Tap("Send")
	w.page("talk-sent", true)
	w.Key("BACK")
	w.page("talk-end", false)
}

// scroll drags over the middle of the screen: 1 shows what is above, -1 what is
// below.
func (w *walk) scroll(way int) {
	x, y, by := w.width*2/3, w.high/2, w.high/5*way
	w.Drag(x, y-by, x, y+by, 250*time.Millisecond)
	time.Sleep(700 * time.Millisecond)
}

// scrollIn drags in the middle of an element: 1 shows what is above, -1 what is
// below.
func (w *walk) scrollIn(at Rect, way int) {
	x, y := at.center()
	by := (at.Y2 - at.Y1) / 3 * way
	w.Drag(x, y-by, x, y+by, 250*time.Millisecond)
	time.Sleep(700 * time.Millisecond)
}

func (w *walk) terminalScroll() {
	w.m.open("numbers", "sh", "-c", "seq 1 500; exec cat")
	w.shop("numbers")
	w.See("500", 15*time.Second)
	at := w.terminal("numbers").At
	w.scrollIn(at, 1)
	w.scrollIn(at, 1)
	nodes := w.page("terminal-scrolled", false)
	if slices.ContainsFunc(nodes, func(n Node) bool { return n.is("Terminal numbers") && strings.Contains(n.Text, "500") }) {
		w.t.Error("a drag does not scroll the terminal")
	}
	if slices.ContainsFunc(nodes, func(n Node) bool { return n.is("Copy") }) {
		w.t.Error("a drag in the terminal selects text")
	}
	w.Tap("Go to the end")
	w.See("500", 5*time.Second)
}

func (w *walk) terminalSelect() {
	w.m.open("words", "sh", "-c", "for i in 1 2 3 4 5 6 7 8 9 10 11 12 13 14 15 16 17 18 19 20; do echo lamp chair table window door; done; exec cat")
	w.shop("words")
	at := w.terminal("words").At
	x, y := at.X1+(at.X2-at.X1)/6, at.Y1+(at.Y2-at.Y1)/4
	w.Drag(x, y, x, y, 900*time.Millisecond)
	nodes := w.page("terminal-selected", false)
	if !slices.ContainsFunc(nodes, func(n Node) bool { return n.is("Copy") }) {
		w.t.Error("a long press in the terminal offers no Copy")
	}
	w.Key("BACK")
}

func (w *walk) pinch() {
	if !w.m.has("words") {
		w.m.open("words", "sh", "-c", "for i in 1 2 3 4 5 6 7 8 9; do echo lamp chair table; done; exec cat")
	}
	w.shop("words")
	before := w.page("pinch-before", false)
	x, y := w.terminal("words").At.center()
	w.Pinch(x, y, w.width/5, w.width/2)
	after := w.page("pinch-after", false)
	if same(before, after) {
		w.t.Error("a pinch does not change the size of the text")
	}
	w.Pinch(x, y, w.width/2, w.width/5)
	w.page("pinch-back", false)
}

func same(a, b []Node) bool { return words(a) == words(b) }

func (w *walk) turn() {
	defer w.Turn(0)
	for i, tab := range []string{"Home", "Projects", "Terminal", "More"} {
		w.root(tab)
		w.Turn((i + 1) % 2)
		w.page("turned-"+strings.ToLower(tab), false)
	}
}

// longPress holds each kind of thing for a second. Something must happen.
func (w *walk) longPress() {
	for _, c := range []struct {
		name, tab string
		open      []string
		on        string
	}{
		{"agent", "Home", nil, "builder"},
		{"project", "Projects", nil, "Menu of shop"},
		{"pane-tab", "Projects", []string{"Open the terminal of shop"}, "alpha"},
		{"file", "More", []string{"Files", "shop", "main.go"}, ""},
		{"machine", "More", nil, "over SSH"},
	} {
		w.builder()
		w.root(c.tab)
		for i, label := range c.open {
			if c.on == "" && i == len(c.open)-1 {
				c.on = label
				break
			}
			w.TapNode(w.prefix(label))
			time.Sleep(time.Second)
		}
		n, nodes, err := w.look(5*time.Second, func(n Node) bool { return n.Press && n.says(c.on) })
		if err != nil {
			w.t.Errorf("long press: no %s to hold. The screen:%s", c.name, words(nodes))
			continue
		}
		x, y := n.At.center()
		before, _ := w.Buzzes()
		w.Drag(x, y, x, y, 1000*time.Millisecond)
		if after, ok := w.Buzzes(); ok {
			fresh := slices.DeleteFunc(slices.Clone(after), func(line string) bool { return slices.Contains(before, line) })
			w.note("Long press on a %s: Android notes %d new vibrations of the app", c.name, len(fresh))
			for _, line := range fresh {
				w.t.Log(strings.TrimSpace(line))
			}
		}
		if same(nodes, w.page("hold-"+c.name, false)) {
			w.t.Errorf("a long press on a %s does nothing", c.name)
		}
	}
}

func (w *walk) newAgent() {
	w.root("Home")
	w.Tap("New")
	w.page("new", true)
	if !w.KeyboardShows() {
		w.t.Log("New opens without the keyboard")
	}
	w.Type("Add a lamp to the shop")
	w.page("new-typed", true)
	w.TapNode(w.prefix("Agent: "))
	w.page("new-agents", true)
	w.TapNode(w.prefix("Claude"))
	time.Sleep(700 * time.Millisecond)
	had := len(w.m.run("list-agents", "--all-sessions", "--json"))
	w.Tap("Start")
	w.page("new-started", true)
	w.until("the machine starts the agent", 30*time.Second, func() bool { return len(w.m.run("list-agents", "--all-sessions", "--json")) > had })
	time.Sleep(3 * time.Second)
	w.page("new-running", false)

	w.root("Home")
	w.Hold("New")
	w.page("hold-new", false)
	if !w.Has(" in ", 0) {
		w.t.Error("a long press on New does not offer the last start")
	}
	w.Key("BACK")
}

// folder opens the folder kinds of the project.
func (w *walk) folder() {
	w.t.Helper()
	w.root("Projects")
	w.TapNode(w.prefix("Menu of shop"))
	w.page("project-menu", false)
	w.Tap("Files")
	w.page("files", false)
	w.TapNode(w.prefix("kinds"))
	w.Find("a file of the folder", 15*time.Second, func(n Node) bool { return n.Press && strings.HasPrefix(cmp.Or(n.Text, n.Desc), "book.ipynb, ") })
}

// listed reports whether the list of the folder is on the screen, and the
// middle of it. On a tablet a file opens beside it.
func (w *walk) listed() (int, bool) {
	n, _, err := w.look(0, func(n Node) bool { return n.Press && strings.HasSuffix(cmp.Or(n.Text, n.Desc), " ago") })
	x, _ := n.At.center()
	return x, err == nil
}

// leave goes back from a file to the list.
func (w *walk) leave() {
	if _, ok := w.listed(); !ok {
		w.Key("BACK")
		time.Sleep(700 * time.Millisecond)
	}
}

// row finds the row of a file and drags the list until it shows.
func (w *walk) row(name string) (Node, bool) {
	is := func(n Node) bool {
		return n.Press && strings.HasPrefix(cmp.Or(n.Text, n.Desc), name+", ") && n.At.Y2 < w.high-w.high/12
	}
	for _, way := range []int{-1, 1} {
		for range 6 {
			n, nodes, err := w.look(0, is)
			if err == nil {
				return n, true
			}
			x, ok := w.listed()
			if !ok {
				return Node{}, false
			}
			w.Drag(x, w.high/2-w.high/5*way, x, w.high/2+w.high/5*way, 250*time.Millisecond)
			time.Sleep(700 * time.Millisecond)
			if now, _ := w.Screen(); same(nodes, now) {
				break
			}
		}
	}
	return Node{}, false
}

func (w *walk) files() {
	w.folder()
	w.page("files-kinds", false)
	w.Tap("More for kinds")
	w.page("files-menu", false)
	w.TapNode(w.prefix("Show hidden files"))
	time.Sleep(time.Second)
	for _, name := range fileKinds {
		n, ok := w.row(name)
		if !ok {
			w.t.Errorf("the list has no row for %s", name)
			continue
		}
		w.TapNode(n)
		time.Sleep(1500 * time.Millisecond)
		w.page("file-"+strings.ReplaceAll(strings.TrimPrefix(name, "."), ".", "-"), false)
		w.leave()
	}
}

func (w *walk) fileScroll() {
	w.folder()
	for _, name := range []string{"README.md", "server.log", "main.go"} {
		n, ok := w.row(name)
		if !ok {
			w.t.Errorf("the list has no row for %s", name)
			continue
		}
		w.TapNode(n)
		time.Sleep(1500 * time.Millisecond)
		slug := strings.ReplaceAll(name, ".", "-")
		w.page("scroll-"+slug+"-0", false)
		for i := range 3 {
			w.scroll(-1)
			now := w.page(fmt.Sprintf("scroll-%s-%d", slug, i+1), false)
			if i == 0 && w.alike("scroll-"+slug+"-0", "scroll-"+slug+"-1") {
				w.t.Errorf("a drag does not scroll %s", name)
			}
			if slices.ContainsFunc(now, func(n Node) bool { return n.is("Copy") || n.is("Select all") }) {
				w.t.Errorf("a drag in %s selects text", name)
				break
			}
		}
		w.leave()
	}
}

// alike reports whether two pictures show the same in their middle part.
func (w *walk) alike(one, two string) bool {
	w.t.Helper()
	var parts [2][]byte
	for i, name := range []string{one, two} {
		f, err := os.Open(filepath.Join(w.shots, name+".png"))
		if err != nil {
			w.t.Fatal(err)
		}
		img, err := png.Decode(f)
		_ = f.Close()
		if err != nil {
			w.t.Fatalf("%s: %v", name, err)
		}
		b := img.Bounds()
		part := image.NewRGBA(image.Rect(0, 0, b.Dx()/4, b.Dy()/2))
		draw.Draw(part, part.Rect, img, image.Pt(b.Min.X+b.Dx()/2, b.Min.Y+b.Dy()/4), draw.Src)
		parts[i] = part.Pix
	}
	return bytes.Equal(parts[0], parts[1])
}

// below finds a row of a long page and drags the page until it shows.
func (w *walk) below(label string) (Node, bool) {
	w.t.Helper()
	is := func(n Node) bool {
		return n.Press && strings.HasPrefix(cmp.Or(n.Text, n.Desc), label) && n.At.Y2 < w.high-w.high/12
	}
	for range 6 {
		n, nodes, err := w.look(time.Second, is)
		if err == nil {
			return n, true
		}
		w.Drag(w.width/3, w.high*7/10, w.width/3, w.high*3/10, 250*time.Millisecond)
		time.Sleep(700 * time.Millisecond)
		if now, _ := w.Screen(); same(nodes, now) {
			n, _, err := w.look(0, func(n Node) bool {
				return n.Press && strings.HasPrefix(cmp.Or(n.Text, n.Desc), label) && n.At.Y2 < w.high-w.high/40
			})
			return n, err == nil
		}
	}
	return Node{}, false
}

func (w *walk) more() {
	for _, name := range []string{"Settings", "Notifications", "Board", "Files", "Transfers", "Search all actions", "Add a machine", "over SSH"} {
		w.root("More")
		n, _, err := w.look(5*time.Second, func(n Node) bool { return n.Press && n.says(name) })
		if err != nil {
			w.t.Logf("More has no %s", name)
			continue
		}
		w.TapNode(n)
		w.page("more-"+strings.ReplaceAll(strings.ToLower(name), " ", "-"), false)
	}
	w.root("More")
	w.TapNode(w.prefix("Settings"))
	if n, ok := w.below("Keyboard shortcuts"); ok {
		w.TapNode(n)
		w.page("shortcuts", false)
		w.Key("BACK")
		time.Sleep(700 * time.Millisecond)
	} else {
		w.t.Log("Settings has no Keyboard shortcuts")
	}
	w.root("More")
	w.TapNode(w.prefix("Settings"))
	w.TapNode(w.prefix("Light"))
	w.page("settings-light", false)
	w.root("Home")
	w.page("home-light", false)
	w.root("More")
	w.TapNode(w.prefix("Settings"))
	w.TapNode(w.prefix("Dark"))
	w.page("settings-dark", false)
}

// backs opens pages over each other. Each Back must show the page before.
func (w *walk) backs() {
	w.root("Projects")
	seen := [][]Node{w.page("back-0", false)}
	for i, label := range []string{"Menu of shop", "Files", "kinds"} {
		w.TapNode(w.prefix(label))
		if now := w.page(fmt.Sprintf("back-%d", i+1), false); label != "Menu of shop" {
			seen = append(seen, now)
		}
	}
	for i := len(seen) - 2; i >= 0; i-- {
		w.Key("BACK")
		now := w.page(fmt.Sprintf("back-to-%d", i), false)
		if len(now) == 0 || !slices.ContainsFunc(now, func(n Node) bool { return n.Package == pkg }) {
			w.t.Fatalf("Back leaves the app from page %d", i+1)
		}
	}
	x := w.width - 5
	w.TapNode(w.prefix("Menu of shop"))
	time.Sleep(700 * time.Millisecond)
	w.Drag(x, w.high/2, w.width/2, w.high/2, 250*time.Millisecond)
	w.page("back-by-swipe", false)
}

// motion opens and closes each kind of thing on a clip of its own.
func (w *walk) motion() {
	for _, c := range []struct{ name, tab, label string }{
		{"sheet-new", "Home", "New"},
		{"sheet-home", "Home", "Change the look of Home"},
		{"sheet-project", "Projects", "Menu of shop"},
		{"page-terminal", "Projects", "Open the terminal of shop"},
		{"page-search", "Home", "Search"},
		{"page-settings", "More", "Settings"},
		{"page-board", "More", "Board"},
		{"dialog-project", "Projects", "New project"},
		{"tabs", "Home", "Projects"},
	} {
		w.root(c.tab)
		time.Sleep(time.Second)
		n, _, err := w.look(3*time.Second, func(n Node) bool { return n.Press && strings.HasPrefix(cmp.Or(n.Text, n.Desc), c.label) })
		if err != nil {
			w.t.Errorf("%s has no %s", c.tab, c.label)
			continue
		}
		end := w.film("motion-"+c.name, false)
		time.Sleep(900 * time.Millisecond)
		w.TapNode(n)
		time.Sleep(1500 * time.Millisecond)
		w.Key("BACK")
		time.Sleep(1300 * time.Millisecond)
		end()
	}
}

var noteFacts = regexp.MustCompile(`key=(\S+?):? .*?channel=(\S+).*?flags=(\S+)`)

// notes reads the notifications of the app that Android shows now. The live
// card has a channel of its own, and the header of a group is not one of them.
func notes(dump string) (questions, live []string) {
	seen := map[string]bool{}
	for line := range strings.Lines(dump) {
		if !strings.Contains(line, "NotificationRecord(") || !strings.Contains(line, "pkg="+pkg+" ") {
			continue
		}
		found := noteFacts.FindStringSubmatch(line)
		if found == nil || seen[found[1]] || strings.Contains(found[3], "GROUP_SUMMARY") {
			continue
		}
		seen[found[1]] = true
		if strings.HasPrefix(found[2], "tuios.live") {
			live = append(live, strings.TrimSpace(line))
		} else {
			questions = append(questions, strings.TrimSpace(line))
		}
	}
	return questions, live
}

func (w *walk) notes() (questions, live []string) {
	w.t.Helper()
	return notes(w.shell("dumpsys", "notification", "--noredact"))
}

// notify turns the notifications on, leaves the app and lets an agent ask. It
// looks at the shade and at the lock screen, so it is not for a lent device.
func (w *walk) notify() {
	w.builder()
	w.root("Home")
	w.TapNode(w.prefix("builder"))
	time.Sleep(time.Second)
	w.root("Home")
	before := w.asked
	if n, _, err := w.look(5*time.Second, func(n Node) bool { return n.is("Turn on") && n.Press }); err == nil {
		w.TapNode(n)
		time.Sleep(time.Second)
		w.prefix("builder")
		if got := w.asked - before; got != 1 {
			w.t.Errorf("Turn on opens %d questions of Android, not 1", got)
		}
	} else {
		w.t.Error("Home does not offer a message when an agent needs you")
	}
	w.page("notify-on", false)
	w.Key("HOME")
	w.eventually("the live card shows while an agent works", 15*time.Second, func() bool { _, live := w.notes(); return len(live) == 1 })
	if _, live := w.notes(); len(live) > 0 && !strings.Contains(live[0], "PROMOTED") {
		w.t.Logf("Android does not promote the live card: %s", live[0])
	}
	card := w.shell("dumpsys", "notification", "--noredact") + "\n" + w.shell("cmd appops get "+pkg+" 2>&1 || true")
	if err := os.WriteFile(filepath.Join(w.shots, "android-card.txt"), []byte(card), 0o644); err != nil {
		w.t.Log(err)
	}

	old, _ := w.notes()
	w.m.asks("asker", "go vet ./...")
	w.eventually("one notification for a question", 20*time.Second, func() bool { asks, _ := w.notes(); return len(asks) == len(old)+1 })
	w.shell("cmd", "statusbar", "expand-notifications")
	if !w.Has("asker", 10*time.Second) {
		w.t.Error("the shade does not show which agent asks")
	}
	w.settle()
	w.Shot("notify-shade")
	w.shell("cmd", "statusbar", "collapse")

	for _, lock := range []string{"swipe", "pin"} {
		w.lockScreen(lock)
	}
	w.Open()

	w.m.run("close-window", "-s", "shop", w.m.id("asker"))
	w.eventually("the notification goes when the question ends on the computer", 15*time.Second, func() bool { asks, _ := w.notes(); return len(asks) == len(old) })

	w.shop("beta")
	w.m.agent("beta", "needs_input", "question", "Which lamp is next?")
	for range 8 {
		time.Sleep(500 * time.Millisecond)
		if asks, _ := w.notes(); len(asks) > len(old) {
			w.t.Errorf("a pane on the screen asks, and a notification comes: %s", asks[0])
			break
		}
	}
	w.page("notify-in-the-pane", false)
	w.m.agent("beta", "done", "", "")

	w.m.agent("builder", "done", "", "The shop is ready")
	w.Key("HOME")
	w.eventually("the live card goes when the work ends", 30*time.Second, func() bool { _, live := w.notes(); return len(live) == 0 })
}

// cards shows each form of the live card in the shade, closed and open. A closed
// card has one row, so its facts need a sign between them.
func (w *walk) cards() {
	w.builder()
	w.root("Home")
	w.TapNode(w.prefix("builder"))
	time.Sleep(time.Second)
	w.root("Home")
	if n, _, err := w.look(3*time.Second, func(n Node) bool { return n.is("Turn on") && n.Press }); err == nil {
		w.TapNode(n)
		time.Sleep(time.Second)
	}
	for _, look := range []string{"One task", "All agents", "Tilly"} {
		w.root("More")
		row, _, err := w.look(2*time.Second, func(n Node) bool { return n.Press && strings.HasPrefix(n.Text+n.Desc, "Live card") })
		for range 4 {
			if err == nil {
				break
			}
			w.scroll(-1)
			row, _, err = w.look(time.Second, func(n Node) bool { return n.Press && strings.HasPrefix(n.Text+n.Desc, "Live card") })
		}
		if err != nil {
			w.t.Fatal("More has no row for the live card")
		}
		w.TapNode(row)
		choice := func(n Node) bool { return n.Press && strings.HasPrefix(n.Text+n.Desc, look+",") }
		for range 4 {
			if row, _, err = w.look(time.Second, choice); err == nil {
				break
			}
			w.scroll(-1)
		}
		w.TapNode(w.Find("the look "+look, 5*time.Second, choice))
		time.Sleep(500 * time.Millisecond)

		name := "card-" + strings.ToLower(strings.ReplaceAll(look, " ", "-"))
		w.m.agent("builder", "working", "", "Builds the shop")
		w.shade(name+"-works", "")
		w.m.agent("builder", "unknown", "", "Builds the shop")
		w.shade(name+"-quiet", "Builds the shop · No news since")
		w.m.agent("builder", "working", "", "Builds the shop")
		w.m.asks("asker", "go vet ./...")
		w.Open()
		w.shade(name+"-asks", "")
		w.m.run("close-window", "-s", "shop", w.m.id("asker"))
	}
	w.m.agent("builder", "done", "", "The shop is ready")
}

// shade takes a picture of the closed card and of the open one. With row, the
// closed card must say it.
func (w *walk) shade(name, row string) {
	w.t.Helper()
	w.Key("HOME")
	w.eventually("the live card shows for "+name, 15*time.Second, func() bool { _, live := w.notes(); return len(live) == 1 })
	time.Sleep(2 * time.Second)
	w.shell("cmd", "statusbar", "expand-notifications")
	defer w.shell("cmd", "statusbar", "collapse")
	w.settle()
	if n, _, err := w.look(2*time.Second, func(n Node) bool { return n.is("Collapse") }); err == nil {
		w.TapNode(n)
		w.settle()
	}
	w.Shot(name + "-closed")
	if row != "" && !w.Has(row, 2*time.Second) {
		nodes, _ := w.Screen()
		w.t.Errorf("the closed card %s does not say %q:%s", name, row, words(nodes))
	}
	if n, _, err := w.look(2*time.Second, func(n Node) bool { return n.is("Expand") }); err == nil {
		w.TapNode(n)
		w.settle()
	}
	w.Shot(name + "-open")
}

// lockScreen lets an agent ask while the screen is off and locked. The locked
// screen names the agent. Behind a PIN it does not show the command.
func (w *walk) lockScreen(lock string) {
	const pin = "2580"
	name, command := "nightly-"+lock, "go build ./..."
	w.shell("locksettings", "set-disabled", "false")
	if lock == "pin" {
		w.shell("locksettings", "set-pin", pin)
	}
	defer func() {
		w.m.run("close-window", "-s", "shop", w.m.id(name))
		if lock == "pin" {
			w.shell("locksettings", "clear", "--old", pin)
		}
		w.shell("input", "keyevent", "KEYCODE_WAKEUP")
		w.shell("wm", "dismiss-keyguard")
		w.shell("locksettings", "set-disabled", "true")
	}()
	old, _ := w.notes()
	w.shell("input", "keyevent", "KEYCODE_SLEEP")
	time.Sleep(3 * time.Second)
	w.m.asks(name, command)
	w.eventually("a notification for a question behind the "+lock+" lock", 20*time.Second, func() bool { asks, _ := w.notes(); return len(asks) > len(old) })
	w.shell("input", "keyevent", "KEYCODE_WAKEUP")
	if !w.Has(name, 15*time.Second) {
		w.t.Errorf("the lock screen (%s) does not show which agent asks", lock)
	}
	w.settle()
	w.Shot("notify-lock-screen-" + lock)
	nodes, err := w.Screen()
	if err != nil {
		w.t.Errorf("the lock screen (%s): %v", lock, err)
		return
	}
	w.t.Logf("the lock screen (%s):%s", lock, words(nodes))
	if lock == "pin" && strings.Contains(words(nodes), command) {
		w.t.Error("the locked screen shows the command")
	}
	if err := os.WriteFile(filepath.Join(w.shots, "android-lock-"+lock+".txt"), []byte(w.shell("dumpsys", "notification", "--noredact")), 0o644); err != nil {
		w.t.Log(err)
	}
}

// eventually is until, and the step goes on when it fails.
func (w *walk) eventually(what string, within time.Duration, ok func() bool) {
	w.t.Helper()
	for end := time.Now().Add(within); !ok(); time.Sleep(200 * time.Millisecond) {
		if time.Now().After(end) {
			questions, live := w.notes()
			w.t.Errorf("not after %s: %s. Notifications: %q, live card: %q", within, what, questions, live)
			return
		}
	}
}

func (w *walk) background() {
	w.shop("alpha")
	for _, away := range []time.Duration{3 * time.Second, 40 * time.Second} {
		w.Key("HOME")
		time.Sleep(away)
		w.Open()
		w.page(fmt.Sprintf("back-after-%ds", int(away.Seconds())), false)
		mark := fmt.Sprintf("away%d", int(away.Seconds()))
		w.m.run("send-text", "-s", "shop", "-w", "alpha", "echo "+mark+"\n")
		w.See(mark, 15*time.Second)
	}
}

func (w *walk) linkLost() {
	w.root("Home")
	w.m.unplug()
	w.See("not", 60*time.Second)
	w.page("link-lost", false)
	w.root("Projects")
	w.page("link-lost-projects", false)
	if n, _, err := w.look(3*time.Second, func(n Node) bool { return n.is("Open the terminal of shop") && n.Press }); err == nil {
		w.TapNode(n)
		w.See("not", 20*time.Second)
		w.page("link-lost-pane", false)
	}
	w.m.listen()
	w.root("Home")
	w.until("the app connects again", time.Minute, func() bool {
		return w.Has("Change the look of Home", 0) && !w.Has("does not answer", 0) && !w.Has("not connected", 0)
	})
	w.page("link-back", false)
}

// film records a clip. A long one takes less room.
func (w *walk) film(name string, long bool) func() { return w.Record(name, long) }
