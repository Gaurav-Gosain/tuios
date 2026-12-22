package tuie2e

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Gaurav-Gosain/tuitest"
	"github.com/godbus/dbus/v5"
)

// TestScreenReaderBridgeShowsFocusAndPanel: with screen reader mode on, the
// client joins a private accessibility bus. A reader that walks the AT-SPI
// tree over D-Bus, as Orca does, finds the focused pane, then the open
// palette as a dialog with its selected row focused, and the focus moves
// with the selection. The move is announced, and the bridge sends no focus
// event: one would make Orca stop reading the terminal that tuios runs in.
// Negative controls: make publishA11y a no-op; emit a Focus event again.
func TestScreenReaderBridgeShowsFocusAndPanel(t *testing.T) {
	bus := startA11yBus(t)
	base := t.TempDir()
	writeConfig(t, base, "[appearance]\nscreen_reader = true\n")
	killDaemon(t, base)
	if out, err := tuiosCLI(t, base, "new", "e2e-atspi", "--detach"); err != nil {
		t.Fatalf("create detached session: %v: %s", err, out)
	}
	env := []string{"AT_SPI_BUS_ADDRESS=" + bus, "DBUS_SESSION_BUS_ADDRESS=" + bus}
	term := startIn(t, base, startOpts{args: []string{"attach", "e2e-atspi"}, env: env})
	if err := term.WaitFor(func(s tuitest.Screen) bool { return countWindows(s) == 1 }, bootTimeout); err != nil {
		t.Fatalf("client never attached: %v\n%s", err, term.Snapshot())
	}
	if err := term.SendKeys(tuitest.Alt(tuitest.Esc)); err != nil {
		t.Fatal(err)
	}
	waitWindowMode(t, term)

	conn, err := dbus.Connect(bus)
	if err != nil {
		t.Fatalf("connect to the test bus: %v", err)
	}
	defer conn.Close()

	waitFocus(t, conn, "the focused pane", func(n a11yNode) bool { return n.role == 60 })

	if err := term.SendKeys(legacyCtrlP); err != nil {
		t.Fatal(err)
	}
	waitPaletteOpen(t, term, "after ctrl+p")
	first := waitFocus(t, conn, "the selected palette row", func(n a11yNode) bool {
		return n.role == 32 && n.selected && n.name != "" && n.parentRole == 16
	})
	for _, member := range []string{"StateChanged", "Announcement"} {
		if err := conn.AddMatchSignal(dbus.WithMatchInterface("org.a11y.atspi.Event.Object"), dbus.WithMatchMember(member)); err != nil {
			t.Fatal(err)
		}
	}
	if err := conn.AddMatchSignal(dbus.WithMatchInterface("org.a11y.atspi.Event.Focus")); err != nil {
		t.Fatal(err)
	}
	events := make(chan *dbus.Signal, 64)
	conn.Signal(events)
	if err := term.SendKeys(tuitest.Down); err != nil {
		t.Fatal(err)
	}
	next := waitFocus(t, conn, "the next palette row", func(n a11yNode) bool {
		return n.role == 32 && n.selected && n.name != first.name
	})
	t.Logf("focus moved from %q to %q", first.name, next.name)
	waitAnnouncement(t, events, next.name)
	libatspiCheck(t, bus, next.name)
}

// TestScreenReaderFollowsThePaneNotTheTerminal: when the terminal that tuios
// runs in is on the accessibility bus, tuios takes the reader's focus for the
// pane, so the reader does not also read whole rows of the terminal. A line a
// command prints is announced once, and detach gives the focus back to the
// terminal. Negative controls: return false from findHost; drop the emit from
// release.
func TestScreenReaderFollowsThePaneNotTheTerminal(t *testing.T) {
	bus := startA11yBus(t)
	host := startHostTerminal(t, bus)
	base := t.TempDir()
	writeConfig(t, base, "[appearance]\nscreen_reader = true\n")
	killDaemon(t, base)
	if out, err := tuiosCLI(t, base, "new", "e2e-atspi-host", "--detach"); err != nil {
		t.Fatalf("create detached session: %v: %s", err, out)
	}
	conn, err := dbus.Connect(bus)
	if err != nil {
		t.Fatalf("connect to the test bus: %v", err)
	}
	defer conn.Close()
	if err := conn.AddMatchSignal(dbus.WithMatchInterface("org.a11y.atspi.Event.Object")); err != nil {
		t.Fatal(err)
	}
	events := make(chan *dbus.Signal, 256)
	conn.Signal(events)

	env := []string{"AT_SPI_BUS_ADDRESS=" + bus, "DBUS_SESSION_BUS_ADDRESS=" + bus}
	term := startIn(t, base, startOpts{args: []string{"attach", "e2e-atspi-host"}, env: env})
	if err := term.WaitFor(func(s tuitest.Screen) bool { return countWindows(s) == 1 }, bootTimeout); err != nil {
		t.Fatalf("client never attached: %v\n%s", err, term.Snapshot())
	}
	waitEvent(t, events, "a focus claim for the pane", func(member string, body []any) bool {
		return member == "StateChanged" && body[0] == "focused" && body[1] == int32(1)
	})

	if err := term.Type("echo one$((1+1))three"); err != nil {
		t.Fatal(err)
	}
	if err := term.SendKeys(tuitest.Enter); err != nil {
		t.Fatal(err)
	}
	said := func(member string, body []any) bool {
		v, _ := body[3].(dbus.Variant)
		s, _ := v.Value().(string)
		return strings.Contains(s, "one2three")
	}
	waitEvent(t, events, "the printed line", said)

	if err := term.SendKeys(tuitest.Ctrl('b'), "d"); err != nil {
		t.Fatal(err)
	}
	waitEvent(t, events, "the focus back on the terminal", func(member string, body []any) bool {
		if said(member, body) {
			t.Fatalf("ASSERTION: the printed line was read again: %s %v", member, body)
		}
		v, _ := body[3].(dbus.Variant)
		var to a11yRef
		return member == "ActiveDescendantChanged" && v.Store(&to) == nil && to == host
	})
}

func waitEvent(t *testing.T, events <-chan *dbus.Signal, what string, match func(member string, body []any) bool) {
	t.Helper()
	var seen []string
	timeout := time.After(uiTimeout)
	for {
		select {
		case s := <-events:
			member := s.Name[strings.LastIndexByte(s.Name, '.')+1:]
			if len(s.Body) >= 4 && match(member, s.Body) {
				return
			}
			seen = append(seen, fmt.Sprint(member, s.Body))
		case <-timeout:
			t.Fatalf("ASSERTION: no event for %s; events: %v", what, seen)
		}
	}
}

type hostNode struct {
	role   uint32
	states []uint32
	kids   []a11yRef
}

func (n hostNode) GetRole() (uint32, *dbus.Error)        { return n.role, nil }
func (n hostNode) GetState() ([]uint32, *dbus.Error)     { return n.states, nil }
func (n hostNode) GetChildren() ([]a11yRef, *dbus.Error) { return n.kids, nil }

func startHostTerminal(t *testing.T, bus string) a11yRef {
	t.Helper()
	conn, err := dbus.Connect(bus)
	if err != nil {
		t.Fatalf("connect to the test bus: %v", err)
	}
	t.Cleanup(func() { _ = conn.Close() })
	const root, acc = "/org/a11y/atspi/accessible/root", "org.a11y.atspi.Accessible"
	term := a11yRef{conn.Names()[0], "/org/a11y/atspi/accessible/1"}
	for path, n := range map[dbus.ObjectPath]hostNode{
		root:      {role: 75, states: []uint32{0, 0}, kids: []a11yRef{term}},
		term.Path: {role: 60, states: []uint32{1 << 12, 0}, kids: []a11yRef{}},
	} {
		if err := conn.Export(n, path, acc); err != nil {
			t.Fatal(err)
		}
	}
	var parent a11yRef
	if err := conn.Object("org.a11y.atspi.Registry", root).Call("org.a11y.atspi.Socket.Embed", 0, a11yRef{term.Name, root}).Store(&parent); err != nil {
		t.Fatalf("put the terminal on the test bus: %v", err)
	}
	return term
}

const libatspiProbe = `
import sys, gi
gi.require_version("Atspi", "2.0")
from gi.repository import Atspi
def walk(o, d):
    if o is None or d > 6:
        return
    if o.get_state_set().contains(Atspi.StateType.FOCUSED):
        print(o.get_role_name() + ": " + o.get_name())
    for i in range(o.get_child_count()):
        walk(o.get_child_at_index(i), d + 1)
desk = Atspi.get_desktop(0)
for i in range(desk.get_child_count()):
    app = desk.get_child_at_index(i)
    if app is not None and app.get_name() == "tuios":
        walk(app, 0)
`

func libatspiCheck(t *testing.T, bus, want string) {
	t.Helper()
	py, err := exec.LookPath("python3")
	if err != nil {
		t.Log("python3 is not installed: the libatspi check does not run")
		return
	}
	cmd := exec.Command(py, "-I", "-c", libatspiProbe)
	cmd.Env = append(os.Environ(), "AT_SPI_BUS_ADDRESS="+bus, "DBUS_SESSION_BUS_ADDRESS="+bus)
	out, err := cmd.CombinedOutput()
	if err != nil {
		if strings.Contains(string(out), "Namespace Atspi not available") {
			t.Log("the Atspi typelib is not installed: the libatspi check does not run")
			return
		}
		t.Fatalf("libatspi probe: %v\n%s", err, out)
	}
	t.Logf("libatspi reads the focus as:\n%s", out)
	if !strings.Contains(string(out), "list item: "+want) {
		t.Fatalf("libatspi does not see the focused row %q:\n%s", want, out)
	}
}

type a11yNode struct {
	name       string
	role       uint32
	focused    bool
	selected   bool
	parentRole uint32
	depth      int
}

func waitFocus(t *testing.T, conn *dbus.Conn, what string, match func(a11yNode) bool) a11yNode {
	t.Helper()
	var got a11yNode
	waitUntil(t, "the AT-SPI tree shows "+what, uiTimeout, func() (bool, string) {
		nodes, err := readA11yTree(conn)
		if err != nil {
			return false, err.Error()
		}
		var b strings.Builder
		for _, n := range nodes {
			fmt.Fprintf(&b, "%s role=%d focused=%v selected=%v %q\n", strings.Repeat("  ", n.depth), n.role, n.focused, n.selected, n.name)
			if n.focused && match(n) {
				got = n
				return true, ""
			}
		}
		return false, b.String()
	})
	return got
}

func waitAnnouncement(t *testing.T, events <-chan *dbus.Signal, want string) {
	t.Helper()
	var seen []string
	heard := false
	timeout := time.After(uiTimeout)
	var settle <-chan time.Time
	for {
		select {
		case s := <-events:
			claim := strings.HasSuffix(s.Name, ".Focus.Focus") ||
				strings.HasSuffix(s.Name, ".StateChanged") && len(s.Body) >= 2 && s.Body[0] == "focused" && s.Body[1] == int32(1)
			if claim {
				t.Fatalf("ASSERTION: the bridge sent a focus event (%s %v); Orca would stop reading the terminal", s.Name, s.Body)
			}
			seen = append(seen, fmt.Sprint(s.Name, s.Body))
			if heard || !strings.HasSuffix(s.Name, ".Announcement") || len(s.Body) < 4 {
				continue
			}
			if v, ok := s.Body[3].(dbus.Variant); ok {
				if said, _ := v.Value().(string); strings.Contains(said, want) {
					heard = true
					settle = time.After(500 * time.Millisecond)
				}
			}
		case <-settle:
			return
		case <-timeout:
			t.Fatalf("ASSERTION: no announcement said %q after the selection moved; events: %v", want, seen)
		}
	}
}

type a11yRef struct {
	Name string
	Path dbus.ObjectPath
}

func readA11yTree(conn *dbus.Conn) ([]a11yNode, error) {
	var apps []a11yRef
	if err := conn.Object("org.a11y.atspi.Registry", "/org/a11y/atspi/accessible/root").
		Call("org.a11y.atspi.Accessible.GetChildren", 0).Store(&apps); err != nil {
		return nil, fmt.Errorf("list the applications: %w", err)
	}
	for _, app := range apps {
		v, err := conn.Object(app.Name, app.Path).GetProperty("org.a11y.atspi.Accessible.Name")
		if err != nil || v.Value() != "tuios" {
			continue
		}
		var out []a11yNode
		err = walkA11y(conn, app, 0, 0, &out)
		return out, err
	}
	return nil, fmt.Errorf("no tuios application among %d on the bus", len(apps))
}

func walkA11y(conn *dbus.Conn, r a11yRef, parentRole uint32, depth int, out *[]a11yNode) error {
	o := conn.Object(r.Name, r.Path)
	n := a11yNode{parentRole: parentRole, depth: depth}
	v, err := o.GetProperty("org.a11y.atspi.Accessible.Name")
	if err != nil {
		return err
	}
	n.name, _ = v.Value().(string)
	if err := o.Call("org.a11y.atspi.Accessible.GetRole", 0).Store(&n.role); err != nil {
		return err
	}
	var st []uint32
	if err := o.Call("org.a11y.atspi.Accessible.GetState", 0).Store(&st); err != nil {
		return err
	}
	if len(st) > 0 {
		n.focused = st[0]&(1<<12) != 0
		n.selected = st[0]&(1<<23) != 0
	}
	*out = append(*out, n)
	var kids []a11yRef
	if err := o.Call("org.a11y.atspi.Accessible.GetChildren", 0).Store(&kids); err != nil {
		return err
	}
	for _, k := range kids {
		if err := walkA11y(conn, k, n.role, depth+1, out); err != nil {
			return err
		}
	}
	return nil
}

const a11yBusConfig = `<!DOCTYPE busconfig PUBLIC "-//freedesktop//DTD D-Bus Bus Configuration 1.0//EN"
 "http://www.freedesktop.org/standards/dbus/1.0/busconfig.dtd">
<busconfig>
  <type>session</type>
  <listen>unix:path=%s</listen>
  <auth>EXTERNAL</auth>
  <policy context="default">
    <allow send_destination="*" eavesdrop="true"/>
    <allow eavesdrop="true"/>
    <allow own="*"/>
  </policy>
</busconfig>
`

func startA11yBus(t *testing.T) string {
	t.Helper()
	daemon, err := exec.LookPath("dbus-daemon")
	if err != nil {
		t.Skip("dbus-daemon is not installed")
	}
	registryd := "/usr/lib/at-spi2-registryd"
	if _, err := os.Stat(registryd); err != nil {
		t.Skip("at-spi2-registryd is not installed")
	}
	dir, err := os.MkdirTemp("", "a11ybus")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	sock := filepath.Join(dir, "bus")
	conf := filepath.Join(dir, "bus.conf")
	if err := os.WriteFile(conf, fmt.Appendf(nil, a11yBusConfig, sock), 0o600); err != nil {
		t.Fatal(err)
	}
	addr := "unix:path=" + sock
	bus := exec.Command(daemon, "--config-file="+conf, "--nofork", "--nopidfile")
	if err := bus.Start(); err != nil {
		t.Fatalf("start dbus-daemon: %v", err)
	}
	t.Cleanup(func() { _ = bus.Process.Kill(); _ = bus.Wait() })
	reg := exec.Command(registryd)
	reg.Env = append(os.Environ(), "AT_SPI_BUS_ADDRESS="+addr, "DBUS_SESSION_BUS_ADDRESS="+addr)
	waitUntil(t, "the test bus to listen", uiTimeout, func() (bool, string) {
		_, err := os.Stat(sock)
		return err == nil, fmt.Sprint(err)
	})
	if err := reg.Start(); err != nil {
		t.Fatalf("start at-spi2-registryd: %v", err)
	}
	t.Cleanup(func() { _ = reg.Process.Kill(); _ = reg.Wait() })
	waitUntil(t, "the registry on the test bus", uiTimeout, func() (bool, string) {
		c, err := dbus.Connect(addr)
		if err != nil {
			return false, err.Error()
		}
		defer c.Close()
		var has bool
		err = c.BusObject().Call("org.freedesktop.DBus.NameHasOwner", 0, "org.a11y.atspi.Registry").Store(&has)
		return err == nil && has, fmt.Sprint(err)
	})
	return addr
}
