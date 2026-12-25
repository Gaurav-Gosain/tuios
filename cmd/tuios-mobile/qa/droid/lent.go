package droid

import (
	"archive/zip"
	"bytes"
	"cmp"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"io"
	"os"
	"os/signal"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"time"
	"unicode/utf16"
)

// A device that a person lends holds their life. With TUIOS_LENT the driver
// keeps to these rules, and stops when it cannot:
//
//   - It installs, opens and removes only the package lentPackage. The app that
//     the person uses, with their machines in it, is another package.
//   - It touches and types only while that package is in front. When another
//     app or the lock screen comes there, the walk ends and does not come back.
//     It starts only from the home screen, and never unlocks the device.
//   - It takes a picture or a clip, and reads the screen, only while no other
//     app shows. The bars of Android and the keyboard are black in each
//     picture, as they show notices, other apps and words of the person.
//   - It reads the log of its own package only.
//   - It writes down each setting before it changes it, and puts it back.

// lentPackage is the app for the test on such a device.
const lentPackage = "dev.tuios.mobile.qa"

// setting is a setting of the device as it was.
type setting struct{ space, name, value string }

// undo returns the words for adb that put the setting back.
func (s setting) undo() []string {
	if s.value == "null" {
		return []string{"shell", "settings", "delete", s.space, s.name}
	}
	return []string{"shell", "settings", "put", s.space, s.name, s.value}
}

// borrow makes the device ready and returns what adb logcat needs to show the
// log of the app only.
func (d *Device) borrow(apk string) []string {
	d.t.Helper()
	if err := holds(apk, lentPackage); err != nil {
		d.t.Fatal(err)
	}
	if d.may = true; !d.free() {
		d.t.Fatal("the test starts only on an unlocked device that shows its home screen")
	}
	if out, _ := d.try("shell", "pm", "path", lentPackage); strings.Contains(out, "package:") {
		d.t.Fatal("the app of an earlier test is on the device. Undo that test first")
	}
	quit := make(chan os.Signal, 1)
	signal.Notify(quit, os.Interrupt, syscall.SIGTERM, syscall.SIGHUP)
	go func() {
		<-quit
		d.left = "the test was told to stop"
	}()
	for _, s := range []setting{{"global", "heads_up_notifications_enabled", ""}, {"system", "accelerometer_rotation", ""}, {"system", "user_rotation", ""}} {
		s.value = strings.TrimSpace(d.shell("settings", "get", s.space, s.name))
		d.kept = append(d.kept, s)
	}
	var undo strings.Builder
	undo.WriteString("uninstall " + lentPackage + "\n")
	for _, s := range d.kept {
		undo.WriteString(strings.Join(s.undo(), " ") + "\n")
	}
	list := cmp.Or(os.Getenv("TUIOS_LENT_UNDO"), filepath.Join(d.shots, "undo.txt"))
	if err := os.WriteFile(list, []byte(undo.String()), 0o600); err != nil {
		d.t.Fatal(err)
	}
	d.t.Cleanup(func() {
		_, _ = d.try("uninstall", lentPackage)
		for _, s := range d.kept {
			if _, err := d.try(s.undo()...); err != nil {
				d.t.Errorf("the setting %s is not back at %s: %v", s.name, s.value, err)
				return
			}
		}
		_ = os.Remove(list)
	})
	d.adb("install", apk)
	d.shell("settings", "put", "global", "heads_up_notifications_enabled", "0")
	turn, _ := strconv.Atoi(d.kept[2].value)
	lies := twoNumbers.FindStringSubmatch(d.shell("wm", "size"))
	if lies == nil {
		d.t.Fatal("the device does not say its size")
	}
	width, _ := strconv.Atoi(lies[1])
	high, _ := strconv.Atoi(lies[2])
	d.lies = onItsSide(turn, width, high)
	d.Turn(0)
	found := regexp.MustCompile(`(?:userId|appId)=(\d+)`).FindStringSubmatch(d.shell("dumpsys", "package", lentPackage))
	if found == nil {
		d.t.Fatal("Android does not say the number of the app")
	}
	return []string{"-T", "1", "--uid=" + found[1]}
}

// holds checks that the app in the file is the package and no other.
func holds(apk, name string) error {
	z, err := zip.OpenReader(apk)
	if err != nil {
		return err
	}
	defer func() { _ = z.Close() }()
	f, err := z.Open("AndroidManifest.xml")
	if err != nil {
		return err
	}
	manifest, err := io.ReadAll(f)
	if err != nil {
		return err
	}
	if !hasName(manifest, name) {
		return fmt.Errorf("%s does not hold the package %s", apk, name)
	}
	return nil
}

// hasName reports whether a binary manifest has name as a whole string, in
// UTF-8 or UTF-16.
func hasName(manifest []byte, name string) bool {
	wide := []byte{byte(len(name)), 0}
	for _, c := range utf16.Encode([]rune(name)) {
		wide = append(wide, byte(c), byte(c>>8))
	}
	wide = append(wide, 0, 0)
	narrow := append(append([]byte{byte(len(name)), byte(len(name))}, name...), 0)
	return bytes.Contains(manifest, wide) || bytes.Contains(manifest, narrow)
}

// reach makes a port of this computer reachable from the device and returns
// the address for it.
func (d *Device) reach(port string) string {
	d.t.Helper()
	if !lent {
		return emulatorHost
	}
	d.adb("reverse", "tcp:"+port, "tcp:"+port)
	d.whole.Cleanup(func() { _, _ = d.try("reverse", "--remove", "tcp:"+port) })
	return "127.0.0.1"
}

var (
	windowStart = regexp.MustCompile(`(?m)^\s*Window #\d+ Window\{`)
	windowOwner = regexp.MustCompile(`\bpackage=(\S+)`)
	windowKind  = regexp.MustCompile(`\bty=(\S+)`)
	appWindow   = regexp.MustCompile(`APPLICATION|TOAST|PHONE|PRESENTATION|ALERT|NOTIFICATION_SHADE|KEYGUARD`)
	inFront     = regexp.MustCompile(`mCurrentFocus=(.*)`)
)

// strangers reads the windows that show, from front to back, and returns those
// that a picture must not have. home is the app of the home screen: it may be
// behind the app, which covers it.
func strangers(windows, home string) ([]string, error) {
	starts := windowStart.FindAllStringIndex(windows, -1)
	var out []string
	mine := false
	for i, at := range starts {
		end := len(windows)
		if i+1 < len(starts) {
			end = starts[i+1][0]
		}
		w := windows[at[0]:end]
		owner, kind := windowOwner.FindStringSubmatch(w), windowKind.FindStringSubmatch(w)
		if owner == nil || kind == nil {
			return nil, errors.New("Android does not say whose window shows")
		}
		if ours(owner[1]) {
			mine = true
		} else if appWindow.MatchString(kind[1]) && (!mine || owner[1] != home) {
			out = append(out, kind[1])
		}
	}
	if !mine && len(out) == 0 {
		return nil, errors.New("the app does not show")
	}
	return out, nil
}

func ours(owner string) bool {
	return owner == pkg || strings.HasSuffix(owner, ".permissioncontroller")
}

// alone reports an error when something other than the app shows on a lent
// device. It waits a second for a window on its way out.
func (d *Device) alone() error {
	if !lent {
		return nil
	}
	var err error
	for end := time.Now().Add(2 * time.Second); ; time.Sleep(100 * time.Millisecond) {
		if err = d.stranger(); err == nil || d.left != "" {
			return err
		}
		if time.Now().After(end) {
			if out, err := d.try("shell", "dumpsys window | grep mCurrentFocus"); err != nil || !focused(out) {
				d.left = "another app, the home screen or the lock screen is in front"
			}
			return err
		}
	}
}

func (d *Device) stranger() error {
	out, err := d.try("shell", "dumpsys", "window", "visible")
	if err != nil {
		return err
	}
	others, err := strangers(out, d.home)
	if err != nil {
		return err
	}
	if len(others) > 0 {
		return fmt.Errorf("something else shows on the screen (%s)", strings.Join(others, ", "))
	}
	return nil
}

// onItsSide returns the turn that lays a screen of width by high on its side:
// the one that the device had, or one quarter more.
func onItsSide(turn, width, high int) int {
	if (width > high) == (turn%2 == 0) {
		return turn
	}
	return (turn + 1) % 4
}

// mine ends the walk when a touch or a key would not go to the app.
func (d *Device) mine() {
	d.t.Helper()
	if !lent {
		return
	}
	for end := time.Now().Add(2 * time.Second); d.left == ""; time.Sleep(100 * time.Millisecond) {
		out, err := d.try("shell", "dumpsys window | grep mCurrentFocus")
		if err == nil && focused(out) {
			d.may = false
			return
		}
		if time.Now().After(end) {
			d.left = "another app, the home screen or the lock screen is in front"
		}
	}
	d.t.Fatalf("the test ends: %s", d.left)
}

// ask lets the test open the app when it is in front, or when the test took it
// from there itself and the home screen shows.
func (d *Device) ask() {
	d.t.Helper()
	if !lent || d.left == "" && d.free() {
		return
	}
	d.mine()
}

// free reports whether the home screen of an unlocked device shows because the
// test left it there.
func (d *Device) free() bool {
	if !d.may {
		return false
	}
	home, err := d.try("shell", "cmd", "package", "resolve-activity", "--brief", "-a", "android.intent.action.MAIN", "-c", "android.intent.category.HOME")
	lines := strings.Fields(home)
	if err != nil || len(lines) == 0 {
		return false
	}
	owner, _, _ := strings.Cut(lines[len(lines)-1], "/")
	d.home = owner
	for end := time.Now().Add(3 * time.Second); time.Now().Before(end); time.Sleep(100 * time.Millisecond) {
		out, err := d.try("shell", "dumpsys window | grep mCurrentFocus")
		if err == nil && owner != "" && strings.Contains(out, " "+owner+"/") {
			return true
		}
	}
	return false
}

func focused(out string) bool {
	return slices.ContainsFunc(inFront.FindAllStringSubmatch(out, -1), func(m []string) bool {
		_, name, _ := strings.Cut(m[1], " u")
		_, name, _ = strings.Cut(name, " ")
		owner, _, isActivity := strings.Cut(strings.TrimSuffix(strings.TrimSpace(name), "}"), "/")
		return isActivity && ours(owner)
	})
}

var inset = regexp.MustCompile(`InsetsSource\b[^\n]*?type=(\S+)[^\n]*?[fF]rame=\[(-?\d+),(-?\d+)\]\[(-?\d+),(-?\d+)\][^\n]*?isible=(true|false)`)

// privateParts returns the places of the bars of Android and the keyboard.
func privateParts(displays string, keyboard bool) ([]Rect, error) {
	var out []Rect
	status, keys := false, false
	for _, m := range inset.FindAllStringSubmatch(displays, -1) {
		kind := strings.ToLower(m[1])
		bar := strings.Contains(kind, "status")
		ime := strings.HasSuffix(kind, "ime")
		if !bar && !strings.Contains(kind, "navigation") && (!ime || m[6] != "true") {
			continue
		}
		var at [4]int
		for i := range at {
			at[i], _ = strconv.Atoi(m[i+2])
		}
		r := Rect{at[0], at[1], at[2], at[3]}
		if r.X2 <= r.X1 || r.Y2 <= r.Y1 {
			continue
		}
		status, keys = status || bar, keys || ime
		if !slices.Contains(out, r) {
			out = append(out, r)
		}
	}
	if !status {
		return nil, errors.New("Android does not say where its status bar is")
	}
	if keyboard && !keys {
		return nil, errors.New("Android does not say where the keyboard is")
	}
	return out, nil
}

// private returns the places that a picture of a lent device must not show.
func (d *Device) private() ([]Rect, error) {
	if !lent {
		return nil, nil
	}
	shows, err := d.try("shell", "dumpsys", "input_method")
	if err != nil {
		return nil, err
	}
	displays, err := d.try("shell", "dumpsys", "window", "displays")
	if err != nil {
		return nil, err
	}
	parts, err := privateParts(displays, strings.Contains(shows, "mInputShown=true"))
	whole := func(r Rect) bool { return r.X2-r.X1 >= d.width*9/10 && r.Y2-r.Y1 >= d.high*9/10 }
	if err != nil || !slices.ContainsFunc(parts, whole) {
		return parts, err
	}
	keys, err := d.try("shell", "dumpsys window InputMethod | grep 'touchable region='")
	at := touchRegion.FindStringSubmatch(keys)
	if err != nil || at == nil {
		return parts, nil
	}
	var in [4]int
	for i := range in {
		in[i], _ = strconv.Atoi(at[i+1])
	}
	small := Rect{in[0], in[1], in[2], in[3]}
	if whole(small) || small.Y2 <= small.Y1 || small.X2 <= small.X1 {
		return parts, nil
	}
	return append(slices.DeleteFunc(parts, whole), small), nil
}

// touchRegion is the part of the keyboard's window that has the keys. Some
// keyboards have a window as large as the screen.
var touchRegion = regexp.MustCompile(`touchable region=SkRegion\(\((\d+),(\d+),(\d+),(\d+)\)\)`)

func cover(picture []byte, hide []Rect) ([]byte, error) {
	from, err := png.Decode(bytes.NewReader(picture))
	if err != nil {
		return nil, err
	}
	to := image.NewRGBA(from.Bounds())
	draw.Draw(to, to.Bounds(), from, from.Bounds().Min, draw.Src)
	for _, r := range hide {
		draw.Draw(to, image.Rect(r.X1, r.Y1, r.X2, r.Y2), image.NewUniform(color.Black), image.Point{}, draw.Src)
	}
	var out bytes.Buffer
	err = png.Encode(&out, to)
	return out.Bytes(), err
}

// watch looks at the screen while a clip runs. The function that it returns
// ends that and gives the places to cover, or the reason to throw the clip
// away.
func (d *Device) watch() func() ([]Rect, error) {
	if !lent {
		return func() ([]Rect, error) { return nil, nil }
	}
	stop, done := make(chan struct{}), make(chan struct{})
	var hide []Rect
	var fault error
	look := func() {
		if err := d.stranger(); err != nil {
			fault = err
			return
		}
		parts, err := d.private()
		if err != nil {
			return
		}
		for _, r := range parts {
			if !slices.Contains(hide, r) {
				hide = append(hide, r)
			}
		}
	}
	look()
	go func() {
		defer close(done)
		for fault == nil {
			look()
			select {
			case <-stop:
				return
			case <-time.After(100 * time.Millisecond):
			}
		}
		<-stop
	}()
	return func() ([]Rect, error) {
		close(stop)
		<-done
		if fault == nil && len(hide) == 0 {
			fault = errors.New("no place of the bars of Android")
		}
		return hide, fault
	}
}

// row takes pictures one after the other until the returned function ends it.
// It keeps them, with the milliseconds since the start in their names, only
// when nothing else came on the screen in that time.
func (d *Device) row(name string) func() {
	type picture struct {
		at  time.Duration
		png []byte
	}
	var all []picture
	watched, began := d.watch(), time.Now()
	stop, done := make(chan struct{}), make(chan struct{})
	go func() {
		defer close(done)
		for {
			select {
			case <-stop:
				return
			default:
			}
			at := time.Since(began)
			out, err := d.try("exec-out", "screencap", "-p")
			if i := strings.Index(out, "\x89PNG"); err == nil && i >= 0 {
				all = append(all, picture{at, []byte(out[i:])})
			}
		}
	}()
	return func() {
		close(stop)
		<-done
		hide, err := watched()
		if err != nil {
			d.t.Logf("the pictures of %s are not kept: %v", name, err)
			return
		}
		for _, p := range all {
			covered, err := cover(p.png, hide)
			if err == nil {
				err = os.WriteFile(filepath.Join(d.shots, fmt.Sprintf("%s-%05d.png", name, p.at.Milliseconds())), covered, 0o644)
			}
			if err != nil {
				d.t.Logf("picture of %s: %v", name, err)
			}
		}
	}
}

// again starts the app from new after a step that failed. The failure of a
// touch in it ends only this function.
func (d *Device) again() {
	if lent {
		if out, err := d.try("shell", "dumpsys window | grep mCurrentFocus"); d.left == "" && (err != nil || !focused(out)) && !d.free() {
			d.left = "another app, the home screen or the lock screen is in front"
		}
		if d.left != "" {
			return
		}
	}
	if _, err := d.try("shell", "am", "force-stop", pkg); err != nil {
		return
	}
	d.may = true
	time.Sleep(500 * time.Millisecond)
	d.Open()
}
