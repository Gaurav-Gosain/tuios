//go:build mygo0

package phone

import (
	"maps"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/Gaurav-Gosain/mygo/v2/ui"

	"github.com/Gaurav-Gosain/tuios/internal/appui"
	dc "github.com/Gaurav-Gosain/tuios/internal/daemonclient"
)

type wanted struct {
	r  Row
	at time.Time
}

const wantFor = 20 * time.Second

// OpenAlert opens what a notification is about: the live request, or the
// Inbox when r has no item. It waits for a machine that still connects. It is
// safe on any goroutine.
func (a *App) OpenAlert(r Row) {
	a.pending <- func() {
		a.SetTab(TabInbox)
		a.searching, a.query = false, ""
		a.want = nil
		if r.Item != nil {
			a.want = &wanted{r: r, at: a.now()}
		}
	}
	a.redraw()
}

func (a *App) openWanted(c *ui.Context) {
	w := a.want
	if w == nil {
		return
	}
	m := a.machineOf(w.r.Machine)
	if m != nil && m.Up() && m.State.Fresh() {
		a.want = nil
		live, ok := a.liveRow(w.r)
		if !ok {
			a.toast, a.toastAt = "This is closed. Someone answered it, or the agent went on.", a.now()
			return
		}
		it := live.Item
		for i := range m.State.Agents {
			if ag := m.State.Agents[i]; it.Window != "" && ag.Session == it.Session && ag.Window == it.Window {
				live.Agent, live.State = &ag, ag.State
			}
		}
		live.Since = it.Since
		if asksInPane(it) && live.Harness() != "" {
			a.openTalk(talkRoute(live))
			return
		}
		a.OpenItem(live)
		return
	}
	if m == nil || m.Status.State == dc.TransportDown || a.now().Sub(w.at) > wantFor {
		a.want = nil
		words := w.r.Machine + " is not connected. The request shows in the Inbox when it connects."
		if m == nil {
			words = w.r.Machine + " is not paired with this device."
		}
		a.toast, a.toastAt = words, a.now()
		return
	}
	a.toast, a.toastAt = "Connecting to "+w.r.Machine, a.now()
	c.After(time.Second)
}

func (a *App) lookedAt() {
	now := a.judging[:0]
	covered := a.ask != nil || a.jump != nil || a.restore != nil
	for _, m := range a.snap.Machines {
		for i := range m.State.Items {
			it := &m.State.Items[i]
			if !Alerts(it) {
				continue
			}
			k := seenKey(m.Name, it.ID)
			on := a.litRows[k]
			for name, f := range a.surfaces {
				if f.frame == a.frame && strings.HasPrefix(f.sig, k+"\x00") && (a.sheet == nil || name == "sheet") {
					on = true
				}
			}
			on = on && !covered || it.Window != "" && a.inView[Route{Machine: m.Name, Session: it.Session, Window: it.Window}.key()]
			if on {
				k += "\x00on"
			}
			now = append(now, k)
		}
	}
	for _, k := range slices.Sorted(maps.Keys(a.inView)) {
		now = append(now, viewMark+k)
	}
	a.judging = now
	if old := a.judged.Load(); old != nil && slices.Equal(*old, now) {
		return
	}
	kept := slices.Clone(now)
	a.judged.Store(&kept)
	if a.Hooks.Looked != nil {
		a.Hooks.Looked()
	}
}

// OnScreen reports whether a request is on the screen, as the last frame drew
// it. known is false for a request that no frame has seen. It is safe on any
// goroutine.
func (a *App) OnScreen(machine, id string) (on, known bool) {
	list := a.judged.Load()
	if list == nil {
		return false, false
	}
	k := seenKey(machine, id)
	if slices.Contains(*list, k+"\x00on") {
		return true, true
	}
	return false, slices.Contains(*list, k)
}

// LooksAt reports whether a pane or the conversation of its agent is on the
// screen, as the last frame drew it. It is safe on any goroutine.
func (a *App) LooksAt(machine, session, window string) bool {
	list := a.judged.Load()
	return list != nil && window != "" && slices.Contains(*list, viewMark+Route{Machine: machine, Session: session, Window: window}.key())
}

func (a *App) litRow(c *ui.Context, el ui.Element, r Row) {
	if r.Item == nil || a.tab != TabInbox || a.top() != nil || a.sheet != nil {
		return
	}
	_, h := c.Size()
	b := el.LayoutBounds()
	if b.H == 0 {
		c.Invalidate()
	}
	if b.H == 0 || b.Y+b.H/2 > 0 && b.Y+b.H/2 < h {
		a.litRows[seenKey(r.Machine, r.Item.ID)] = true
	}
}
