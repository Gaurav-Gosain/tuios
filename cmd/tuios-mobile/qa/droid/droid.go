// Package droid drives the built app on an Android device from a test, with
// touches as a person makes them. It speaks to the device with adb: it reads
// the elements on the screen from the accessibility tree, taps and drags at
// their place, types with the keyboard of the device, and takes pictures and
// clips.
//
// TUIOS_APK names the app. Without it the tests skip. The device is the one
// that adb finds, or the one in ANDROID_SERIAL. Pictures, clips and the report
// go to the folder in TUIOS_SHOTS. TUIOS_ADB names adb when it is not in PATH.
//
// TUIOS_STEPS names the steps to go, with commas between them.
//
// TUIOS_LENT says that the device belongs to a person: see lent.go.
package droid

import (
	"bytes"
	"cmp"
	"encoding/xml"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"
)

var (
	lent     = os.Getenv("TUIOS_LENT") != ""
	pkg      = packageOf(lent)
	activity = pkg + "/dev.mygo.MyGoActivity"
	adbTool  = cmp.Or(os.Getenv("TUIOS_ADB"), "adb")
)

// packageOf returns the app to test. TUIOS_PACKAGE names another one.
func packageOf(lent bool) string {
	if lent {
		return lentPackage
	}
	return cmp.Or(os.Getenv("TUIOS_PACKAGE"), "dev.tuios.mobile")
}

// Device is an Android device with the app on it.
type Device struct {
	t     testing.TB
	whole testing.TB
	shots string
	log   string
	width int
	high  int
	asked int
	// question and askedAt are of the last one. A slow emulator can leave it on
	// the screen for some seconds after the touch.
	question string
	askedAt  time.Time
	// refuse leaves a question of Android about a right to the test.
	refuse bool
	// lies is how the device lies by itself, as user_rotation counts it.
	lies int
	kept []setting
	// home is the app of the home screen of a lent device.
	home string
	// left says why the walk on a lent device must end.
	left string
	// touch is how long the last touch took.
	touch time.Duration
	// may says that the test itself took the app from the front.
	may bool
}

// Rect is a place on the screen, in pixels.
type Rect struct{ X1, Y1, X2, Y2 int }

func (r Rect) center() (int, int) { return (r.X1 + r.X2) / 2, (r.Y1 + r.Y2) / 2 }

// Node is an element on the screen, as assistive technology reads it.
type Node struct {
	Text     string
	Desc     string
	Class    string
	Package  string
	Press    bool
	Hold     bool
	Enabled  bool
	Selected bool
	Focused  bool
	At       Rect
}

func (n Node) says(text string) bool {
	return strings.Contains(n.Text, text) || strings.Contains(n.Desc, text)
}

func (n Node) is(text string) bool { return n.Text == text || n.Desc == text }

// Connect finds the device and installs the app as new.
func Connect(t testing.TB) *Device {
	t.Helper()
	apk := os.Getenv("TUIOS_APK")
	if apk == "" {
		t.Skip("set TUIOS_APK to a built app")
	}
	d := &Device{t: t, whole: t, shots: os.Getenv("TUIOS_SHOTS")}
	if d.shots == "" {
		d.shots = t.TempDir()
	}
	if err := os.MkdirAll(d.shots, 0o755); err != nil {
		t.Fatal(err)
	}
	logcat := []string{"logcat", "-v", "threadtime"}
	if lent {
		logcat = append(logcat, d.borrow(apk)...)
	} else {
		if serial := strings.TrimSpace(d.adb("get-serialno")); !strings.HasPrefix(serial, "emulator-") {
			t.Fatalf("%s is no emulator. This walk removes the app and its data. For the device of a person, use device.sh", serial)
		}
		_, _ = d.try("uninstall", pkg)
		d.adb("install", "-r", apk)
		d.adb("logcat", "-G", "16M")
		d.adb("logcat", "-c")
	}
	d.log = filepath.Join(d.shots, "logcat.txt")
	out, err := os.Create(d.log)
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(adbTool, logcat...)
	cmd.Stdout, cmd.Stderr = out, out
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = cmd.Process.Kill()
		_ = cmd.Wait()
		_ = out.Close()
	})
	d.size()
	return d
}

var twoNumbers = regexp.MustCompile(`(\d+)x(\d+)`)

func (d *Device) size() {
	d.t.Helper()
	found := twoNumbers.FindAllStringSubmatch(d.shell("wm", "size"), -1)
	if found == nil {
		d.t.Fatal("the device does not say its size")
	}
	last := found[len(found)-1]
	d.width, _ = strconv.Atoi(last[1])
	d.high, _ = strconv.Atoi(last[2])
	if turn := strings.TrimSpace(d.shell("settings", "get", "system", "user_rotation")); turn == "1" || turn == "3" {
		d.width, d.high = d.high, d.width
	}
}

func (d *Device) try(args ...string) (string, error) {
	var errs bytes.Buffer
	cmd := exec.Command(adbTool, args...)
	cmd.Stderr = &errs
	out, err := cmd.Output()
	if err != nil {
		err = fmt.Errorf("adb %s: %w: %s%s", strings.Join(args, " "), err, out, errs.Bytes())
	}
	return string(out), err
}

func (d *Device) adb(args ...string) string {
	d.t.Helper()
	out, err := d.try(args...)
	if err != nil {
		d.t.Fatal(err)
	}
	return out
}

func (d *Device) shell(args ...string) string {
	d.t.Helper()
	return d.adb(append([]string{"shell"}, args...)...)
}

// Open starts the app, or brings it back, and returns the milliseconds until
// its first frame.
func (d *Device) Open() int {
	d.t.Helper()
	d.ask()
	out := d.shell("am", "start", "-W", "-n", activity)
	if found := regexp.MustCompile(`TotalTime: (\d+)`).FindStringSubmatch(out); found != nil {
		ms, _ := strconv.Atoi(found[1])
		return ms
	}
	return 0
}

// Stop ends the app, as the system does when it needs the memory.
func (d *Device) Stop() {
	d.t.Helper()
	d.mine()
	d.may = true
	d.shell("am", "force-stop", pkg)
}

type element struct {
	Text      string    `xml:"text,attr"`
	Desc      string    `xml:"content-desc,attr"`
	Hint      string    `xml:"hint,attr"`
	Class     string    `xml:"class,attr"`
	Package   string    `xml:"package,attr"`
	Clickable bool      `xml:"clickable,attr"`
	Long      bool      `xml:"long-clickable,attr"`
	Enabled   bool      `xml:"enabled,attr"`
	Selected  bool      `xml:"selected,attr"`
	Focused   bool      `xml:"focused,attr"`
	Bounds    string    `xml:"bounds,attr"`
	Nodes     []element `xml:"node"`
}

var fourNumbers = regexp.MustCompile(`\[(-?\d+),(-?\d+)\]\[(-?\d+),(-?\d+)\]`)

func (e element) flat(into []Node) []Node {
	n := Node{Text: e.Text, Desc: cmp.Or(e.Desc, e.Hint), Class: e.Class, Package: e.Package, Press: e.Clickable, Hold: e.Long, Enabled: e.Enabled, Selected: e.Selected, Focused: e.Focused}
	if b := fourNumbers.FindStringSubmatch(e.Bounds); b != nil {
		at := [4]int{}
		for i := range at {
			at[i], _ = strconv.Atoi(b[i+1])
		}
		n.At = Rect{at[0], at[1], at[2], at[3]}
		into = append(into, n)
	}
	for _, c := range e.Nodes {
		into = c.flat(into)
	}
	return into
}

// Screen returns the elements on the screen.
func (d *Device) Screen() ([]Node, error) {
	if err := d.alone(); err != nil {
		return nil, err
	}
	out, err := d.try("exec-out", "uiautomator", "dump", "/dev/tty")
	for range 3 {
		if !strings.Contains(out, "could not get idle state") && !strings.Contains(out, "null root node") {
			break
		}
		time.Sleep(500 * time.Millisecond)
		out, err = d.try("exec-out", "uiautomator", "dump", "/dev/tty")
	}
	if err != nil {
		return nil, err
	}
	return parseScreen(out)
}

func parseScreen(out string) ([]Node, error) {
	from, to := strings.Index(out, "<?xml"), strings.LastIndex(out, "</hierarchy>")
	if from < 0 || to < 0 {
		return nil, errors.New("no elements: " + strings.TrimSpace(out[:min(len(out), 200)]))
	}
	var all struct {
		Nodes []element `xml:"node"`
	}
	if err := xml.Unmarshal([]byte(out[from:to+len("</hierarchy>")]), &all); err != nil {
		return nil, err
	}
	var nodes []Node
	for _, e := range all.Nodes {
		nodes = e.flat(nodes)
	}
	return nodes, nil
}

// Find waits until an element passes ok, and returns it. what names the
// element for the failure.
func (d *Device) Find(what string, within time.Duration, ok func(Node) bool) Node {
	d.t.Helper()
	n, nodes, err := d.look(within, ok)
	if err == nil {
		return n
	}
	d.t.Fatalf("no %s after %s (%v). The screen:%s", what, within, err, words(nodes))
	return Node{}
}

func (d *Device) look(within time.Duration, ok func(Node) bool) (Node, []Node, error) {
	var nodes []Node
	var err error
	for end := time.Now().Add(within); ; time.Sleep(150 * time.Millisecond) {
		if nodes, err = d.Screen(); err == nil {
			if d.permit(nodes) {
				end = end.Add(2 * time.Second)
				continue
			}
			if i := slices.IndexFunc(nodes, ok); i >= 0 {
				return nodes[i], nodes, nil
			}
			err = errors.New("not there")
		}
		if d.left != "" || time.Now().After(end) {
			return Node{}, nodes, err
		}
	}
}

// permit answers a question of Android about a right with yes, after a picture
// of it. It reports whether there was one. On a lent device the answer is no:
// the camera would show the place where the person lives.
func (d *Device) permit(nodes []Node) bool {
	if i := slices.IndexFunc(nodes, func(n Node) bool { return n.Package == "android" && n.Press && n.is("Wait") }); i >= 0 && !lent {
		d.t.Log("Android says that the app does not respond. The walk waits")
		d.TapNode(nodes[i])
		time.Sleep(2 * time.Second)
		return true
	}
	i := slices.IndexFunc(nodes, func(n Node) bool {
		return strings.Contains(n.Package, "permissioncontroller") && n.Press && (!lent && (n.is("While using the app") || n.is("Allow")) || lent && strings.HasPrefix(n.Text, "Don"))
	})
	if i < 0 || d.refuse {
		return false
	}
	if question := words(nodes); question != d.question || time.Since(d.askedAt) > 15*time.Second {
		d.asked, d.question = d.asked+1, question
	}
	d.askedAt = time.Now()
	if err := d.shot(fmt.Sprintf("android-asks-%d", d.asked)); err != nil {
		d.t.Logf("picture: %v", err)
	}
	d.TapNode(nodes[i])
	time.Sleep(700 * time.Millisecond)
	return true
}

// Has reports whether text comes on the screen in time.
func (d *Device) Has(text string, within time.Duration) bool {
	_, _, err := d.look(within, func(n Node) bool { return n.says(text) })
	return err == nil
}

func words(nodes []Node) string {
	var b strings.Builder
	for _, n := range nodes {
		if n.Text != "" || n.Desc != "" {
			fmt.Fprintf(&b, "\n%s %q %q %v", n.Class[strings.LastIndexByte(n.Class, '.')+1:], n.Text, n.Desc, n.At)
		}
	}
	return b.String()
}

// See waits until text is on the screen.
func (d *Device) See(text string, within time.Duration) Node {
	d.t.Helper()
	return d.Find(strconv.Quote(text), within, func(n Node) bool { return n.says(text) })
}

// Gone waits until text is not on the screen.
func (d *Device) Gone(text string, within time.Duration) {
	d.t.Helper()
	for end := time.Now().Add(within); ; time.Sleep(150 * time.Millisecond) {
		nodes, err := d.Screen()
		if err == nil && !slices.ContainsFunc(nodes, func(n Node) bool { return n.says(text) }) {
			return
		}
		if time.Now().After(end) {
			d.t.Fatalf("%q is on the screen after %s", text, within)
		}
	}
}

// Tap touches the element with the label.
func (d *Device) Tap(label string) {
	d.t.Helper()
	d.TapNode(d.button(label))
}

func (d *Device) button(label string) Node {
	d.t.Helper()
	return d.Find(fmt.Sprintf("%q to tap", label), 15*time.Second, func(n Node) bool { return n.is(label) && n.Press && n.Enabled })
}

// TapNode touches the middle of n.
func (d *Device) TapNode(n Node) {
	d.t.Helper()
	x, y := n.At.center()
	d.TapAt(x, y)
}

// TapAt touches a point.
func (d *Device) TapAt(x, y int) {
	d.t.Helper()
	d.mine()
	d.touch = 0
	d.shell("input", "tap", strconv.Itoa(x), strconv.Itoa(y))
}

// Hold presses the element with the label for a long time.
func (d *Device) Hold(label string) {
	d.t.Helper()
	x, y := d.button(label).At.center()
	d.Drag(x, y, x, y, 900*time.Millisecond)
}

// Drag moves a finger from one point to another.
func (d *Device) Drag(x1, y1, x2, y2 int, took time.Duration) {
	d.t.Helper()
	d.mine()
	d.touch = took
	d.shell("input", "touchscreen", "swipe", strconv.Itoa(x1), strconv.Itoa(y1), strconv.Itoa(x2), strconv.Itoa(y2), strconv.FormatInt(took.Milliseconds(), 10))
}

// Type types text with the keys of the device. The text must be ASCII.
func (d *Device) Type(text string) {
	d.t.Helper()
	d.mine()
	d.shell("input", "text", "'"+strings.ReplaceAll(strings.ReplaceAll(text, "'", `'\''`), " ", "%s")+"'")
}

// Key presses a key by its Android name, as BACK or ENTER.
func (d *Device) Key(name string) {
	d.t.Helper()
	d.mine()
	d.may = name == "BACK" || name == "HOME"
	d.shell("input", "keyevent", "KEYCODE_"+name)
}

// Fill touches the field with the label and types text into it. The device must
// have Android 16: before that, uiautomator does not give the label.
func (d *Device) Fill(label, text string) {
	d.t.Helper()
	d.TapNode(d.Find("the field "+strconv.Quote(label), 15*time.Second, func(n Node) bool {
		return strings.HasSuffix(n.Class, "EditText") && (n.is(label) || n.says(label))
	}))
	time.Sleep(700 * time.Millisecond)
	d.Type(text)
}

// Holds returns the text in the field with the label.
func (d *Device) Holds(label string) string {
	d.t.Helper()
	return d.Find("the field "+strconv.Quote(label), 10*time.Second, func(n Node) bool {
		return strings.HasSuffix(n.Class, "EditText") && n.says(label)
	}).Text
}

// KeyboardShows reports whether the keyboard is on the screen.
func (d *Device) KeyboardShows() bool {
	d.t.Helper()
	return strings.Contains(d.shell("dumpsys", "input_method"), "mInputShown=true")
}

// Shot saves a picture of the screen as name.png.
func (d *Device) Shot(name string) {
	d.t.Helper()
	if err := d.shot(name); err != nil {
		d.t.Errorf("picture %s: %v", name, err)
	}
}

func (d *Device) shot(name string) error {
	if err := d.alone(); err != nil {
		return err
	}
	hide, err := d.private()
	if err != nil {
		return err
	}
	out, err := d.try("exec-out", "screencap", "-p")
	if err != nil {
		return err
	}
	i := strings.Index(out, "\x89PNG")
	if i < 0 {
		return errors.New("the device gives no picture: " + out[:min(len(out), 200)])
	}
	picture := []byte(out[i:])
	if lent {
		if err := d.alone(); err != nil {
			return err
		}
		if picture, err = cover(picture, hide); err != nil {
			return err
		}
	}
	return os.WriteFile(filepath.Join(d.shots, name+".png"), picture, 0o644)
}

// Record films the screen until the returned function ends it and saves the
// clip as name.mp4, small with half the pixels. The device ends a clip after
// three minutes itself. On a lent device it saves a row of pictures instead.
func (d *Device) Record(name string, small bool) func() {
	if lent {
		return d.row(name)
	}
	const file = "/sdcard/walk.mp4"
	args := []string{"shell", "screenrecord", "--bit-rate", "16000000", file}
	if small {
		args = []string{"shell", "screenrecord", "--bit-rate", "4000000", "--size", fmt.Sprintf("%dx%d", d.width/2&^1, d.high/2&^1), file}
	}
	cmd := exec.Command(adbTool, args...)
	if err := cmd.Start(); err != nil {
		d.t.Logf("clip %s: %v", name, err)
		return func() {}
	}
	return func() {
		time.Sleep(400 * time.Millisecond)
		_, _ = d.try("shell", "pkill", "-INT", "screenrecord")
		_ = cmd.Wait()
		if _, err := d.try("pull", file, filepath.Join(d.shots, name+".mp4")); err != nil {
			d.t.Logf("clip %s: %v", name, err)
		}
		_, _ = d.try("shell", "rm", "-f", file)
	}
}

// Turn rotates the device by quarters of a turn from how it lies by itself.
func (d *Device) Turn(quarters int) {
	d.t.Helper()
	d.shell("settings", "put", "system", "accelerometer_rotation", "0")
	d.shell("settings", "put", "system", "user_rotation", strconv.Itoa((d.lies+quarters)%4))
	time.Sleep(1500 * time.Millisecond)
	d.size()
}

var touchDevice = regexp.MustCompile(`(?s)add device \d+: (/dev/input/event\d+)\n\s+name:\s+"([^"]*)"(.*?)(?:$|\n\s+input props)`)

// Pinch moves two fingers on a line through the point, from a distance of from
// pixels to one of to pixels. It writes to the touch screen itself, as the
// tools of Android have one finger only.
func (d *Device) Pinch(x, y, from, to int) {
	d.t.Helper()
	d.mine()
	if !lent {
		_, _ = d.try("root")
		d.adb("wait-for-device")
	}
	name, most := "", [2]int{}
	for _, m := range touchDevice.FindAllStringSubmatch(d.shell("getevent", "-lp"), -1) {
		ax, ay := axis.FindStringSubmatch(m[3]), axisY.FindStringSubmatch(m[3])
		if ax == nil || ay == nil || name != "" && !strings.HasSuffix(m[2], "_1") {
			continue
		}
		name = m[1]
		most[0], _ = strconv.Atoi(ax[1])
		most[1], _ = strconv.Atoi(ay[1])
	}
	if name == "" {
		d.t.Fatal("the device has no touch screen for two fingers")
	}
	var script strings.Builder
	send := func(kind, code, value int) { fmt.Fprintf(&script, "sendevent %s %d %d %d\n", name, kind, code, value) }
	const moves = 14
	for i := range moves + 1 {
		half := (from + (to-from)*i/moves) / 2
		for finger, side := range []int{-1, 1} {
			send(3, 47, finger)
			if i == 0 {
				send(3, 57, 100+finger)
				send(3, 58, 512)
			}
			rawX, rawY := unturn(x+side*half, y, d.width, d.high, d.lies)
			send(3, 53, int(rawX*float64(most[0])))
			send(3, 54, int(rawY*float64(most[1])))
		}
		if i == 0 {
			send(1, 330, 1)
		}
		send(0, 0, 0)
	}
	for finger := range 2 {
		send(3, 47, finger)
		send(3, 57, -1)
	}
	send(1, 330, 0)
	send(0, 0, 0)
	cmd := exec.Command(adbTool, "shell", "sh")
	cmd.Stdin = strings.NewReader(script.String())
	out, err := cmd.CombinedOutput()
	if lent && strings.Contains(strings.ToLower(string(out)), "denied") {
		d.t.Skip("this device takes two fingers only from a hand")
	}
	if err != nil {
		d.t.Fatalf("pinch: %v\n%s", err, out)
	}
}

// unturn gives the place on the touch screen, from 0 to 1 on each axis, of a
// point on a screen of width by high that is turned by quarters.
func unturn(x, y, width, high, quarters int) (float64, float64) {
	across, down := float64(x)/float64(width), float64(y)/float64(high)
	switch quarters {
	case 1:
		return 1 - down, across
	case 2:
		return 1 - across, 1 - down
	case 3:
		return down, 1 - across
	}
	return across, down
}

var (
	axis  = regexp.MustCompile(`ABS_MT_POSITION_X.*?max (\d+)`)
	axisY = regexp.MustCompile(`ABS_MT_POSITION_Y.*?max (\d+)`)
)

// The parts of inputType in EditorInfo that a terminal must not have, and the
// one that it needs.
const (
	inputCapitals      = 0x7000
	inputCorrects      = 0x8000
	inputCompletes     = 0x10000
	inputNoSuggestions = 0x80000
)

var inputKind = regexp.MustCompile(`inputType=0x([0-9a-f]+)`)

// EditorKind returns the inputType that the keyboard got from the text box in
// use.
func (d *Device) EditorKind() (int64, bool) {
	d.t.Helper()
	found := inputKind.FindStringSubmatch(d.shell("dumpsys", "input_method"))
	if found == nil {
		return 0, false
	}
	n, err := strconv.ParseInt(found[1], 16, 64)
	return n, err == nil
}

// editorFaults says what the keyboard may do with text that a terminal gets.
func editorFaults(kind int64) []string {
	var out []string
	for _, f := range []struct {
		part  int64
		words string
	}{{inputCapitals, "starts words with a capital"}, {inputCorrects, "corrects words"}, {inputCompletes, "completes words"}} {
		if kind&f.part != 0 {
			out = append(out, f.words)
		}
	}
	if kind != 0 && kind&inputNoSuggestions == 0 {
		out = append(out, "suggests words")
	}
	return out
}

// Log returns what the device wrote to its log since the app was installed.
func (d *Device) Log() string {
	out, _ := os.ReadFile(d.log)
	return string(out)
}

var crash = regexp.MustCompile(`FATAL EXCEPTION|Fatal signal|ANR in |panic: |fatal error: `)

// crashes returns the lines of the log that say that the app fell over. The log
// has the crashes of other apps too. Android names the app in the lines after a
// crash, and the end of its name in the line of a signal.
func crashes(log string) []string {
	var out []string
	lines := strings.Split(log, "\n")
	for i, line := range lines {
		found := crash.FindString(line)
		after := strings.Join(lines[i:min(i+6, len(lines))], "\n") + "\n"
		switch {
		case found == "":
			continue
		case found == "FATAL EXCEPTION" && !strings.Contains(after, "Process: "+pkg+","),
			found == "ANR in " && !strings.Contains(line+" ", "ANR in "+pkg+" "),
			found == "Fatal signal" && !strings.Contains(line, pkg[len(pkg)-12:]+")"):
			continue
		}
		out = append(out, strings.TrimSpace(line))
	}
	return out
}

var ended = regexp.MustCompile(`(?s)timestamp=([^\n]*?) pid=(\d+).*?reason=(\d+) \(([^\n]*?)\) `)

// Ends returns the times that Android ended the app for a fault.
func (d *Device) Ends() []string {
	d.t.Helper()
	out, _ := d.try("shell", "dumpsys", "activity", "exit-info", pkg)
	return ends(out)
}

func ends(info string) []string {
	var out []string
	for _, m := range ended.FindAllStringSubmatch(info, -1) {
		if m[3] == "4" || m[3] == "5" || m[3] == "6" {
			out = append(out, fmt.Sprintf("Android ended the app (process %s): %s", m[2], m[4]))
		}
	}
	return out
}
