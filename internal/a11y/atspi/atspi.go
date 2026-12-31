//go:build linux

// Package atspi hands the a11y tree to the desktop over AT-SPI, the D-Bus
// protocol that Orca and other Linux screen readers read. It joins the
// accessibility bus as one application, answers the Accessible calls from
// the latest tree, and sends name, children and announcement events as the
// tree changes.
package atspi

import (
	"errors"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/godbus/dbus/v5"

	"github.com/Gaurav-Gosain/tuios/internal/a11y"
)

const (
	rootPath   dbus.ObjectPath = "/org/a11y/atspi/accessible/root"
	nodePrefix                 = "/org/a11y/atspi/accessible/"
	cachePath  dbus.ObjectPath = "/org/a11y/atspi/cache"
	registry                   = "org.a11y.atspi.Registry"
	ifAcc                      = "org.a11y.atspi.Accessible"
	ifApp                      = "org.a11y.atspi.Application"
	ifText                     = "org.a11y.atspi.Text"
	ifProps                    = "org.freedesktop.DBus.Properties"
	ifIntro                    = "org.freedesktop.DBus.Introspectable"
)

var errUnknownProp = errors.New("no such property")

type ref struct {
	Name string
	Path dbus.ObjectPath
}

// ScreenReaderOn reports whether the desktop says a screen reader runs. It
// asks the session bus once and never starts a service.
func ScreenReaderOn() bool {
	addr := os.Getenv("DBUS_SESSION_BUS_ADDRESS")
	if addr == "" {
		return false
	}
	c, err := dbus.Connect(addr)
	if err != nil {
		return false
	}
	defer c.Close()
	v, err := c.Object("org.a11y.Bus", "/org/a11y/bus").GetProperty("org.a11y.Status.ScreenReaderEnabled")
	if err != nil {
		return false
	}
	on, _ := v.Value().(bool)
	return on
}

func busAddress() (string, error) {
	if a := os.Getenv("AT_SPI_BUS_ADDRESS"); a != "" {
		return a, nil
	}
	addr := os.Getenv("DBUS_SESSION_BUS_ADDRESS")
	if addr == "" {
		return "", errors.New("no session bus")
	}
	c, err := dbus.Connect(addr)
	if err != nil {
		return "", err
	}
	defer c.Close()
	var a string
	err = c.Object("org.a11y.Bus", "/org/a11y/bus").Call("org.a11y.Bus.GetAddress", 0).Store(&a)
	return a, err
}

// Bridge is one application on the accessibility bus.
//
// tuios has no window of its own: it draws inside a terminal that holds the
// desktop focus. When that terminal is on the accessibility bus too, a reader
// that follows it reads whole screen rows, side panel and dock included. The
// bridge then claims the focus for the pane or row the keyboard is on, so the
// reader reads tuios instead, and hands the focus back to the terminal when
// the keyboard goes to something the tree does not hold and on Close.
//
// With no such terminal it never sends a focus event, since nothing would
// take the focus back. It announces each move of the focus instead.
type Bridge struct {
	conn   *dbus.Conn
	parent ref
	kick   chan struct{}
	done   chan struct{}
	due    chan struct{}
	talk   speaker
	timer  *time.Timer
	ended  chan struct{}
	seen   chan *dbus.Signal
	host   ref
	held   string
	tried  bool

	mu     sync.Mutex
	tree   a11y.Tree
	next   a11y.Tree
	fresh  bool
	paths  map[string]dbus.ObjectPath
	ids    map[dbus.ObjectPath]string
	serial int
	appID  int32
}

// Start joins the accessibility bus and embeds tuios under the registry.
func Start() (*Bridge, error) {
	addr, err := busAddress()
	if err != nil {
		return nil, err
	}
	b := &Bridge{
		kick:  make(chan struct{}, 1),
		done:  make(chan struct{}),
		due:   make(chan struct{}, 1),
		ended: make(chan struct{}),
		seen:  make(chan *dbus.Signal, 16),
		paths: map[string]dbus.ObjectPath{"app": rootPath},
		ids:   map[dbus.ObjectPath]string{rootPath: "app"},
		tree:  a11y.Tree{Root: a11y.Node{ID: "app", Role: a11y.RoleApplication, Name: "tuios"}},
	}
	conn, err := dbus.Connect(addr, dbus.WithHandler(b))
	if err != nil {
		return nil, err
	}
	b.conn = conn
	plug := ref{conn.Names()[0], rootPath}
	if err := conn.Object(registry, rootPath).Call("org.a11y.atspi.Socket.Embed", 0, plug).Store(&b.parent); err != nil {
		conn.Close()
		return nil, err
	}
	conn.Signal(b.seen)
	_ = conn.AddMatchSignal(dbus.WithMatchInterface(registry), dbus.WithMatchMember("EventListenerRegistered"))
	go b.loop()
	return b, nil
}

// Publish hands the bridge a new tree. It never blocks.
func (b *Bridge) Publish(t a11y.Tree) {
	b.mu.Lock()
	b.next, b.fresh = carry(b.next, t, b.fresh), true
	b.mu.Unlock()
	select {
	case b.kick <- struct{}{}:
	default:
	}
}

func carry(last, t a11y.Tree, unread bool) a11y.Tree {
	if unread {
		t.Say = append(last.Say, t.Say...)
		t.Output = append(last.Output, t.Output...)
		t.More += last.More
	}
	n, _, ok := t.Find(t.Focus)
	if !ok || n.Role != a11y.RoleTerminal || n.TextReady {
		return t
	}
	if was, _, ok := last.Find(n.ID); ok && was.TextReady {
		n.TextReady = true
		n.Text, n.Caret, n.Top = was.Text, was.Caret, was.Top
	}
	return t
}

// Close hands the focus back to the terminal and leaves the accessibility bus.
func (b *Bridge) Close() {
	select {
	case <-b.done:
		return
	default:
	}
	close(b.done)
	select {
	case <-b.ended:
	case <-time.After(2 * hostWait):
	}
	b.conn.Object(registry, rootPath).Go("org.a11y.atspi.Socket.Unembed", dbus.FlagNoReplyExpected, nil, ref{b.conn.Names()[0], rootPath})
	b.conn.Close()
}

func (b *Bridge) loop() {
	defer close(b.ended)
	claim := time.NewTimer(time.Hour)
	claim.Stop()
	defer claim.Stop()
	for {
		select {
		case <-b.done:
			if b.release(&b.tree) {
				time.Sleep(releaseWait)
			}
			return
		case _, ok := <-b.seen:
			if !ok {
				b.seen = nil
				continue
			}
			claim.Reset(readerWait)
			continue
		case <-claim.C:
			b.claim(&b.tree)
			continue
		case <-b.due:
			if s := b.talk.flush(time.Now()); s != "" {
				b.emit("app", "Object", "Announcement", "", livePolite, s)
			}
			continue
		case <-b.kick:
		}
		b.mu.Lock()
		if !b.fresh {
			b.mu.Unlock()
			continue
		}
		old := b.tree
		b.tree, b.fresh = b.next, false
		gone := map[string]dbus.ObjectPath{}
		for id, p := range b.paths {
			if _, _, ok := b.tree.Find(id); !ok {
				gone[id] = p
				delete(b.ids, p)
				delete(b.paths, id)
			}
		}
		b.register(&b.tree.Root)
		cur := b.tree
		b.mu.Unlock()
		switch {
		case !cur.Own:
			b.tried = false
			claim.Stop()
			if cur.Away {
				b.held = ""
			} else {
				b.release(&cur)
			}
		case b.held == "" && !b.tried:
			b.tried = true
			claim.Reset(claimWait)
		}
		b.emitChanges(&old, &cur, gone)
	}
}

func (b *Bridge) register(n *a11y.Node) {
	if _, ok := b.paths[n.ID]; !ok {
		b.serial++
		p := dbus.ObjectPath(nodePrefix + strconv.Itoa(b.serial))
		b.paths[n.ID], b.ids[p] = p, n.ID
	}
	for i := range n.Kids {
		b.register(&n.Kids[i])
	}
}

func (b *Bridge) emit(id, iface, member, detail string, d1 int32, v any) {
	b.emit2(id, iface, member, detail, d1, 0, v)
}

func (b *Bridge) emit2(id, iface, member, detail string, d1, d2 int32, v any) {
	b.mu.Lock()
	p, ok := b.paths[id]
	b.mu.Unlock()
	if !ok {
		return
	}
	if v == nil {
		v = int32(0)
	}
	_ = b.conn.Emit(p, "org.a11y.atspi.Event."+iface+"."+member, detail, d1, d2, dbus.MakeVariant(v), map[string]dbus.Variant{})
}

func (b *Bridge) emitChanges(old, cur *a11y.Tree, gone map[string]dbus.ObjectPath) {
	walkPairs(old, &cur.Root, "", func(n *a11y.Node, parent string, idx int, was *a11y.Node) {
		switch {
		case was == nil && parent != "":
			b.emit(parent, "Object", "ChildrenChanged", "add", int32(idx), b.ref(n.ID))
		case was != nil && was.Name != n.Name && !(n.ID == b.held && n.Role == a11y.RoleTerminal):
			b.emit(n.ID, "Object", "PropertyChange", "accessible-name", 0, n.Name)
		}
	})
	walkPairs(cur, &old.Root, "", func(n *a11y.Node, parent string, idx int, now *a11y.Node) {
		if now == nil && parent != "" {
			b.emit(parent, "Object", "ChildrenChanged", "remove", int32(idx), ref{b.conn.Names()[0], gone[n.ID]})
		}
	})
	say := focusSay(old, cur)
	s := say
	if b.held != "" {
		s = ""
		if b.held != cur.Focus {
			b.moveFocus(cur)
			if n, _, ok := cur.Find(cur.Focus); ok && n.Role == a11y.RoleTerminal {
				s = say
			}
		} else {
			b.emitText(old, cur)
		}
	}
	if s != "" {
		b.emit("app", "Object", "Announcement", "", livePolite, s)
	}
	for _, s := range cur.Say {
		b.emit("app", "Object", "Announcement", "", livePolite, s)
	}
	b.emitOutput(cur)
}

func (b *Bridge) emitOutput(cur *a11y.Tree) {
	if len(cur.Output)+cur.More == 0 {
		return
	}
	if n, _, ok := cur.Find(cur.Focus); ok && n.Text != "" && b.held == "" {
		add := strings.Join(cur.Output, "\n")
		if at := strings.LastIndex(n.Text, add); at >= 0 && add != "" {
			b.emit2(n.ID, "Object", "TextChanged", "insert", int32(utf8.RuneCountInString(n.Text[:at])), int32(utf8.RuneCountInString(add)), add)
		}
	}
	say, wait := b.talk.add(time.Now(), cur.Output, cur.More)
	if say != "" {
		b.emit("app", "Object", "Announcement", "", livePolite, say)
	}
	if wait <= 0 {
		return
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.timer == nil {
		b.timer = time.AfterFunc(wait, func() {
			b.mu.Lock()
			b.timer = nil
			b.mu.Unlock()
			select {
			case b.due <- struct{}{}:
			default:
			}
		})
	}
}

const livePolite = 1

func focusSay(old, cur *a11y.Tree) string {
	if cur.Focus == "" || cur.Focus == old.Focus {
		return ""
	}
	n, parent, ok := cur.Find(cur.Focus)
	if !ok || n.Role == a11y.RoleFrame {
		return ""
	}
	say := n.Name
	switch {
	case n.Role == a11y.RoleTerminal:
	case strings.HasPrefix(n.Desc, n.Name+" "):
		say = n.Desc
	case n.Desc != "":
		say += ", " + n.Desc
	}
	switch {
	case strings.HasPrefix(n.Pos, n.Name+" "):
		say = n.Pos
	case n.Pos != "":
		say += ", " + n.Pos
	}
	switch n.Role {
	case a11y.RoleDialog, a11y.RoleMenu:
		return n.Name + " " + n.Role.String()
	case a11y.RoleListItem, a11y.RoleMenuItem:
		if _, _, open := old.Find(parent); !open {
			if p, _, ok := cur.Find(parent); ok && (p.Role == a11y.RoleDialog || p.Role == a11y.RoleMenu) {
				return p.Name + " " + p.Role.String() + ", " + say
			}
		}
	}
	return say
}

func walkPairs(other *a11y.Tree, n *a11y.Node, parent string, fn func(n *a11y.Node, parent string, idx int, match *a11y.Node)) {
	walkIdx(other, n, parent, 0, fn)
}

func walkIdx(other *a11y.Tree, n *a11y.Node, parent string, idx int, fn func(*a11y.Node, string, int, *a11y.Node)) {
	m, _, _ := other.Find(n.ID)
	fn(n, parent, idx, m)
	if m == nil && parent != "" {
		return
	}
	for i := range n.Kids {
		walkIdx(other, &n.Kids[i], n.ID, i, fn)
	}
}

func (b *Bridge) ref(id string) ref {
	b.mu.Lock()
	defer b.mu.Unlock()
	return ref{b.conn.Names()[0], b.paths[id]}
}
