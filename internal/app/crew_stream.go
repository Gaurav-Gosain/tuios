package app

import (
	"context"
	"errors"
	"slices"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/Gaurav-Gosain/tuios/internal/crashexit"
	"github.com/Gaurav-Gosain/tuios/internal/federation"
	"github.com/Gaurav-Gosain/tuios/internal/jsonx"
	"github.com/Gaurav-Gosain/tuios/internal/session"
)

const (
	crewEventsKept = 256
	crewSpan       = 3 * time.Minute
	crewBuckets    = 18
	crewRetryMax   = 30 * time.Second
)

var errCrewEnded = errors.New("the crew subscription ended")

type crewHost struct {
	host    string
	stop    context.CancelFunc
	ch      chan tea.Msg
	agents  map[string]session.CrewAgent
	events  []session.CrewEvent
	samples map[string]*crewUsage
	sampled int64
	live    bool
	old     bool
}

type crewUsage struct {
	points []session.CrewSample
	shown  crewShown
}

type crewShown struct {
	cpu, mem int
	measured bool
	levels   [crewBuckets]uint8
}

type crewMapMsg struct {
	h    *crewHost
	view session.CrewMap
	err  error
	old  bool
}

func (m *OS) crewWatched() bool {
	return m.ShowInbox && m.Inbox.ck.mp.on && m.agentsOn() && m.IsDaemonSession && m.DaemonClient != nil && !m.ScriptMode
}

func (m *OS) crewMapSync() tea.Cmd {
	mp := &m.Inbox.ck.mp
	if !m.crewWatched() {
		if len(mp.hosts) > 0 {
			m.crewMapStop()
		}
		return nil
	}
	if mp.hosts != nil && mp.hostsAt == m.federationGen && mp.attached == m.AttachedHost {
		return nil
	}
	if mp.attached != m.AttachedHost {
		m.crewMapStop()
	}
	mp.hostsAt, mp.attached = m.federationGen, m.AttachedHost
	want := map[string]string{"": m.attachedMachine()}
	for _, h := range m.FederationHosts {
		if h.Name != federation.LocalHostName && h.Name != m.attachedMachine() && h.Status == string(federation.StatusUp) {
			want[h.Name] = h.Name
		}
	}
	if mp.hosts == nil {
		mp.hosts = map[string]*crewHost{}
	}
	for name, h := range mp.hosts {
		if _, ok := want[name]; !ok {
			h.stop()
			delete(mp.hosts, name)
			mp.changed()
		}
	}
	var cmds []tea.Cmd
	for name, machine := range want {
		if mp.hosts[name] != nil {
			continue
		}
		ctx, cancel := context.WithCancel(context.Background())
		h := &crewHost{host: name, stop: cancel, ch: make(chan tea.Msg, 16)}
		mp.hosts[name] = h
		go runCrewWatch(ctx, m.machineDialer(machine), h)
		cmds = append(cmds, h.listen())
	}
	return batchCmds(cmds...)
}

func (m *OS) crewMapStop() {
	mp := &m.Inbox.ck.mp
	for _, h := range mp.hosts {
		h.stop()
	}
	mp.hosts, mp.pulses, mp.flash = nil, nil, nil
	mp.changed()
}

func (h *crewHost) listen() tea.Cmd {
	return func() tea.Msg {
		msg, ok := <-h.ch
		if !ok {
			return nil
		}
		return msg
	}
}

func runCrewWatch(ctx context.Context, dial inboxDial, h *crewHost) {
	defer crashexit.Recover()
	defer close(h.ch)
	wait := time.Second
	for ctx.Err() == nil {
		began, err := crewWatchOnce(ctx, dial, h)
		if ctx.Err() != nil {
			return
		}
		old := session.VerbErrCode(err) == session.ErrVerbUnknownVerb
		inboxSend(ctx, h.ch, crewMapMsg{h: h, err: err, old: old})
		if old {
			return
		}
		if began {
			wait = time.Second
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(wait):
		}
		wait = min(wait*2, crewRetryMax)
	}
}

func crewWatchOnce(ctx context.Context, dial inboxDial, h *crewHost) (bool, error) {
	client, err := dial()
	if err != nil {
		return false, err
	}
	stop := context.AfterFunc(ctx, func() { _ = client.Close() })
	defer stop()
	defer func() { _ = client.Close() }()
	raw, err := client.CallWithTimeout("crew-map", map[string]any{"all_sessions": true, "watch": true}, 10*time.Second)
	if err != nil {
		return false, err
	}
	for {
		var view session.CrewMap
		if err := jsonx.Unmarshal(raw, &view); err != nil {
			return true, err
		}
		if view.Type != "crew_map" && view.Type != "crew_delta" {
			return true, errCrewEnded
		}
		if !inboxSend(ctx, h.ch, crewMapMsg{h: h, view: view}) {
			return true, ctx.Err()
		}
		raw, err = client.ReadEventLine(0)
		if err != nil {
			return true, err
		}
	}
}

func (m *OS) applyCrewMap(msg crewMapMsg) tea.Cmd {
	mp := &m.Inbox.ck.mp
	h := msg.h
	if mp.hosts[h.host] != h {
		m.renderSkipped = true
		return nil
	}
	redraw := false
	switch {
	case msg.err != nil:
		redraw = h.live || h.old != msg.old
		h.live, h.old = false, msg.old
	case msg.view.Type == "crew_map":
		h.agents, h.events, h.samples = map[string]session.CrewAgent{}, nil, map[string]*crewUsage{}
		h.live, h.sampled = true, 0
		h.merge(msg.view)
		redraw = true
	default:
		fresh := h.merge(msg.view)
		redraw = fresh || len(msg.view.Agents)+len(msg.view.Removed)+len(msg.view.Events) > 0
		m.crewPulse(h, msg.view.Events)
	}
	if !redraw {
		m.renderSkipped = true
		return h.listen()
	}
	mp.changed()
	m.cockpitTouch()
	return h.listen()
}

func (h *crewHost) merge(v session.CrewMap) bool {
	for _, id := range v.Removed {
		delete(h.agents, id)
		delete(h.samples, id)
	}
	for _, a := range v.Agents {
		h.agents[a.Window] = a
	}
	h.events = append(h.events, v.Events...)
	if n := len(h.events) - crewEventsKept; n > 0 {
		h.events = slices.Delete(h.events, 0, n)
	}
	touched := map[string]bool{}
	for _, p := range v.Samples {
		u := h.samples[p.Window]
		if u == nil {
			u = &crewUsage{}
			h.samples[p.Window] = u
		}
		u.add(p)
		touched[p.Window] = true
		h.sampled = max(h.sampled, p.At)
	}
	fresh := false
	for id := range touched {
		u := h.samples[id]
		if now := u.show(h.sampled); now != u.shown {
			u.shown, fresh = now, true
		}
	}
	return fresh
}

func (u *crewUsage) add(p session.CrewSample) {
	pts := u.points
	for len(pts) > 0 && p.At-pts[0].At > int64(crewSpan) {
		pts = pts[1:]
	}
	if n := len(pts); n >= 2 && pts[n-1].At-pts[n-2].At < int64(10*time.Second) {
		pts = pts[:n-1]
	}
	u.points = append(pts, p)
}

func (u *crewUsage) show(at int64) crewShown {
	last := u.points[len(u.points)-1]
	s := crewShown{mem: int(last.Memory >> 20 / 100)}
	if last.CPU != nil {
		s.cpu, s.measured = int(*last.CPU+0.5), true
	}
	for i, v := range u.series(crewBuckets, at, true) {
		if v >= 0 {
			s.levels[i] = uint8(1 + min(v/50, 200))
		}
	}
	return s
}

func (u *crewUsage) series(n int, at int64, cpu bool) []float64 {
	out := make([]float64, n)
	step := int64(crewSpan) / int64(n)
	from := at - int64(crewSpan)
	k := 0
	last := -1.0
	for i := range out {
		end := from + step*int64(i+1)
		for k < len(u.points) && u.points[k].At <= end {
			switch p := u.points[k]; {
			case !cpu:
				last = float64(p.Memory)
			case p.CPU != nil:
				last = *p.CPU
			}
			k++
		}
		out[i] = last
	}
	return out
}
