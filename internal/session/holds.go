package session

import (
	"cmp"
	"encoding/json"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/Gaurav-Gosain/tuios/internal/lazyre"
)

// EventHoldChanged says a hold was taken, renewed or released. Hold carries
// the hold's row. Action is taken, renewed or released, and on released
// Reason says why: released, ttl, pane_closed or forced. It names no session.
const EventHoldChanged = "hold-changed"

// ErrVerbHeld reports a hold another holder has: take-hold and check-hold on
// a held name, and release-hold of another holder's hold without force.
const ErrVerbHeld = "held"

const (
	holdTaken    = "taken"
	holdRenewed  = "renewed"
	holdReleased = "released"

	holdReasonReleased   = "released"
	holdReasonTTL        = "ttl"
	holdReasonPaneClosed = "pane_closed"
	holdReasonForced     = "forced"
)

const (
	holdMaxCount  = 256
	holdMaxReason = 200
	holdMaxTTL    = 7 * 24 * time.Hour
)

var holdNameRE = lazyre.New(`^[A-Za-z0-9][A-Za-z0-9._:-]{0,63}$`)

type holdOwner struct {
	window  string
	link    string
	far     string
	plugin  string
	outside bool
	pid     int
}

func (o holdOwner) same(p holdOwner) bool {
	return o.window == p.window && o.link == p.link && o.far == p.far && o.plugin == p.plugin && o.outside == p.outside
}

type holdEntry struct {
	name    string
	reason  string
	owner   holdOwner
	takenAt time.Time
	expires time.Time
	timer   *time.Timer
	gen     uint64
}

type holdTable struct {
	log   *messageLog
	mu    sync.Mutex
	holds map[string]*holdEntry
	gen   uint64

	things thingTable
}

// HoldRow is one hold as list-holds, check-hold and hold-changed give it.
type HoldRow struct {
	Name   string `json:"name"`
	Reason string `json:"reason"`
	// Holder is the holding pane's window id, empty for a holder in no pane.
	Holder        string `json:"holder,omitempty"`
	HolderName    string `json:"holder_name,omitempty"`
	HolderSession string `json:"holder_session,omitempty"`
	// HolderHost is the linked machine that took the hold over a link.
	HolderHost string `json:"holder_host,omitempty"`
	// HolderRemotePane is the holding pane's window id on HolderHost.
	HolderRemotePane string `json:"holder_remote_pane,omitempty"`
	HolderPlugin     string `json:"holder_plugin,omitempty"`
	HolderPID        int    `json:"holder_pid,omitempty"`
	// Label says who holds it in words, for a person.
	Label   string `json:"label"`
	TakenAt int64  `json:"taken_at"`
	// ExpiresAt is when the ttl ends, Unix nanoseconds, 0 for no ttl.
	ExpiresAt int64 `json:"expires_at,omitempty"`
	// Number is set for a hold on a thing. It rises with every such hold.
	Number uint64 `json:"number,omitempty"`
	// WaitsFor says who holds the thing and why, for a caller that waits for it.
	WaitsFor string `json:"waits_for,omitempty"`
}

func holdVerbs() map[string]verbEntry {
	return buildVerbMap([]verbDef{
		{name: "take-hold", scope: scopeMail, link: needMail, rules: ruleSaves, handler: (*Daemon).verbTakeHold},
		{name: "release-hold", scope: scopeMail, link: needMail, rules: ruleSaves, handler: (*Daemon).verbReleaseHold},
		{name: "hold-thing", scope: scopeMail, link: needMail, rules: ruleSaves, handler: (*Daemon).verbHoldThing},
		{name: "check-hold", scope: scopeOpen, link: needList, handler: (*Daemon).verbCheckHold},
		{name: "list-holds", scope: scopeOpen, link: needList, handler: (*Daemon).verbListHolds},
	})
}

func holdName(raw string) (string, *verbError) {
	name := strings.TrimSpace(raw)
	if name == "" {
		return "", invalidParam("name", "name is required")
	}
	if !holdNameRE().MatchString(name) {
		return "", invalidParam("name", "a hold name is 1 to 64 letters, digits and . _ : -, and starts with a letter or a digit, not "+echoName(raw))
	}
	return name, nil
}

func (d *Daemon) holdCaller(cs *connState) (holdOwner, *verbError) {
	if cs == nil {
		return holdOwner{outside: true}, nil
	}
	if cs.viaLink {
		cs.mu.Lock()
		defer cs.mu.Unlock()
		return holdOwner{link: cmp.Or(cs.linkPeer, "unknown"), far: cs.linkPane, pid: cs.peerPID}, nil
	}
	pa := d.paneAuthority(cs)
	if pa == nil {
		return holdOwner{outside: true, pid: cs.peerPID}, nil
	}
	if pa.plugin != "" {
		return holdOwner{plugin: pa.plugin, pid: cs.peerPID}, nil
	}
	ref := d.callerPaneRef(cs)
	if ref == nil {
		return holdOwner{}, newVerbError(ErrVerbForbidden, "the daemon cannot tell which pane makes this call, so it cannot take or release a hold for it. Nothing changed. Run the command again from the pane's own shell")
	}
	return holdOwner{window: ref.Window, pid: cs.peerPID}, nil
}

func (d *Daemon) holdAdmin(cs *connState) bool {
	if cs == nil {
		return true
	}
	if cs.viaLink {
		return false
	}
	if pa := d.paneAuthority(cs); pa != nil {
		return pa.grants.Has(GrantAdmin)
	}
	return cs.scope.Load() == nil
}

func (d *Daemon) holdRow(e *holdEntry) HoldRow {
	row := HoldRow{
		Name:             e.name,
		Reason:           e.reason,
		Holder:           e.owner.window,
		HolderHost:       e.owner.link,
		HolderRemotePane: e.owner.far,
		HolderPlugin:     e.owner.plugin,
		HolderPID:        e.owner.pid,
		TakenAt:          e.takenAt.UnixNano(),
	}
	if !e.expires.IsZero() {
		row.ExpiresAt = e.expires.UnixNano()
	}
	switch {
	case e.owner.window != "":
		row.Label = "pane " + shortWindowID(e.owner.window)
		if sess := d.sessionHoldingWindow(e.owner.window); sess != nil {
			row.HolderSession = sess.Name()
			st := sess.GetState()
			if i, err := findWindowStateIndex(st.Windows, e.owner.window); err == nil {
				row.HolderName = windowLabelOf(&st.Windows[i])
			}
			if row.HolderName != "" {
				row.Label = "pane " + row.HolderName + " (" + shortWindowID(e.owner.window) + ")"
			}
			row.Label += " in session " + row.HolderSession
		}
	case e.owner.far != "":
		row.Label = "pane " + shortWindowID(e.owner.far) + " on " + e.owner.link
	case e.owner.link != "":
		row.Label = "machine " + e.owner.link + " over a link"
	case e.owner.plugin != "":
		row.Label = "plugin " + e.owner.plugin
	default:
		row.Label = "a process in no pane"
		if e.owner.pid > 0 {
			row.Label += " (pid " + strconv.Itoa(e.owner.pid) + ")"
		}
	}
	return row
}

func (d *Daemon) heldError(e *holdEntry, now time.Time, detail string) *verbError {
	row := d.holdRow(e)
	msg := holdSentence(e.name, row.Label, e.reason, now.Sub(e.takenAt))
	if !e.expires.IsZero() {
		msg += " Its ttl ends in " + holdSpan(e.expires.Sub(now)) + "."
	}
	return verbErrCmd(ErrVerbHeld, msg, "tuios wait-for hold-released "+e.name, detail)
}

func holdSpan(d time.Duration) string {
	return max(d, 0).Round(time.Second).String()
}

func (d *Daemon) publishHold(action, reason string, row HoldRow) {
	d.events.publish(streamEvent{Type: EventHoldChanged, Action: action, Reason: reason, Hold: &row})
}

func (d *Daemon) verbTakeHold(cs *connState, params json.RawMessage) (any, *verbError) {
	var p struct {
		Name   string `json:"name"`
		Reason string `json:"reason"`
		TTL    int64  `json:"ttl"`
	}
	if verr := decodeParams(params, &p); verr != nil {
		return nil, verr
	}
	name, verr := holdName(p.Name)
	if verr != nil {
		return nil, verr
	}
	reason, verr := holdReason(p.Reason)
	if verr != nil {
		return nil, verr
	}
	if p.TTL < 0 || time.Duration(p.TTL)*time.Millisecond > holdMaxTTL {
		return nil, invalidParam("ttl", "ttl is milliseconds from 1 to "+strconv.FormatInt(holdMaxTTL.Milliseconds(), 10)+" (7 days)")
	}
	ttl := time.Duration(p.TTL) * time.Millisecond
	owner, verr := d.holdCaller(cs)
	if verr != nil {
		return nil, verr
	}
	if owner.window == "" && ttl == 0 {
		return nil, invalidParam("ttl", "a hold taken from outside a pane needs a ttl: no pane closes to end it. Pass ttl in milliseconds")
	}

	now := time.Now()
	h := &d.holds
	h.mu.Lock()
	e := h.holds[name]
	if e != nil && !e.owner.same(owner) {
		other := *e
		h.mu.Unlock()
		return nil, d.heldError(&other, now, "Wait for it to be released, or ask its holder.")
	}
	if e == nil && len(h.holds) >= holdMaxCount {
		h.mu.Unlock()
		return nil, newVerbError(ErrVerbInvalidParams, "the daemon keeps at most "+strconv.Itoa(holdMaxCount)+" holds. Release one first")
	}
	renewed := e != nil
	if e == nil {
		if h.holds == nil {
			h.holds = map[string]*holdEntry{}
		}
		e = &holdEntry{name: name, takenAt: now}
		h.holds[name] = e
	}
	h.gen++
	e.gen = h.gen
	e.reason = reason
	e.owner = owner
	if e.timer != nil {
		e.timer.Stop()
		e.timer = nil
	}
	e.expires = time.Time{}
	if ttl > 0 {
		e.expires = now.Add(ttl)
		gen := e.gen
		e.timer = time.AfterFunc(ttl, func() { d.endHold(name, gen, holdReasonTTL) })
	}
	snap := *e
	saved := e.handoffRecord()
	h.log.add(&logRow{Op: rowHold, Hold: &saved})
	h.mu.Unlock()

	row := d.holdRow(&snap)
	action := holdTaken
	if renewed {
		action = holdRenewed
	}
	LogBasic("Hold %s %s by %s: %s", name, action, row.Label, reason)
	d.publishHold(action, "", row)
	return map[string]any{"type": "hold", "renewed": renewed, "hold": row}, nil
}

func (d *Daemon) endHold(name string, gen uint64, reason string) {
	h := &d.holds
	h.mu.Lock()
	e := h.holds[name]
	if e == nil || e.gen != gen {
		h.mu.Unlock()
		return
	}
	snap := h.dropLocked(e)
	h.mu.Unlock()
	row := d.holdRow(&snap)
	LogBasic("Hold %s released (%s), held by %s", name, reason, row.Label)
	d.publishHold(holdReleased, reason, row)
}

func (h *holdTable) dropLocked(e *holdEntry) holdEntry {
	delete(h.holds, e.name)
	h.log.add(&logRow{Op: rowUnhold, Name: e.name})
	if e.timer != nil {
		e.timer.Stop()
	}
	return *e
}

func (d *Daemon) verbReleaseHold(cs *connState, params json.RawMessage) (any, *verbError) {
	var p struct {
		Name  string `json:"name"`
		Force bool   `json:"force"`
	}
	if verr := decodeParams(params, &p); verr != nil {
		return nil, verr
	}
	name, verr := holdName(p.Name)
	if verr != nil {
		return nil, verr
	}
	owner, verr := d.holdCaller(cs)
	if verr != nil {
		return nil, verr
	}
	admin := d.holdAdmin(cs)
	h := &d.holds
	h.mu.Lock()
	e := h.holds[name]
	if e == nil {
		h.mu.Unlock()
		return map[string]any{"type": "hold_release", "released": false, "name": name}, nil
	}
	reason := holdReasonReleased
	if !e.owner.same(owner) {
		if !admin {
			h.mu.Unlock()
			return nil, verbErrDetail(ErrVerbForbidden, "release-hold of "+name+" is refused: another holder has it, and releasing it needs the admin grant", "Nothing changed. Ask its holder to release it, or wait for it with tuios wait-for hold-released "+name+".")
		}
		if !p.Force {
			other := *e
			h.mu.Unlock()
			return nil, d.heldError(&other, time.Now(), "Nothing changed. To release another holder's hold, pass force.")
		}
		reason = holdReasonForced
	}
	snap := h.dropLocked(e)
	h.mu.Unlock()
	row := d.holdRow(&snap)
	LogBasic("Hold %s released (%s), held by %s", name, reason, row.Label)
	d.publishHold(holdReleased, reason, row)
	return map[string]any{"type": "hold_release", "released": true, "name": name, "hold": row}, nil
}

func (d *Daemon) verbCheckHold(_ *connState, params json.RawMessage) (any, *verbError) {
	var p struct {
		Name string `json:"name"`
	}
	if verr := decodeParams(params, &p); verr != nil {
		return nil, verr
	}
	name, verr := holdName(p.Name)
	if verr != nil {
		return nil, verr
	}
	if e, ok := d.holds.get(name); ok {
		return nil, d.heldError(&e, time.Now(), "Wait for it with tuios wait-for hold-released "+name+", then run again.")
	}
	return map[string]any{"type": "hold_check", "name": name, "held": false}, nil
}

func (d *Daemon) verbListHolds(_ *connState, _ json.RawMessage) (any, *verbError) {
	rows := d.holdRows()
	return map[string]any{"type": "hold_list", "holds": rows, "total": len(rows)}, nil
}

func (d *Daemon) addHolds(out map[string]any) {
	if rows := d.holdRows(); len(rows) > 0 {
		out["holds"] = rows
	}
}

func (h *holdTable) get(name string) (holdEntry, bool) {
	h.mu.Lock()
	defer h.mu.Unlock()
	e := h.holds[name]
	if e == nil {
		return holdEntry{}, false
	}
	return *e, true
}

func (d *Daemon) holdRows() []HoldRow {
	h := &d.holds
	h.mu.Lock()
	snaps := make([]*holdEntry, 0, len(h.holds))
	for _, e := range h.holds {
		c := *e
		snaps = append(snaps, &c)
	}
	h.mu.Unlock()
	slices.SortFunc(snaps, func(a, b *holdEntry) int {
		return cmp.Or(a.takenAt.Compare(b.takenAt), strings.Compare(a.name, b.name))
	})
	rows := make([]HoldRow, 0, len(snaps))
	for _, e := range snaps {
		rows = append(rows, d.holdRow(e))
	}
	return append(rows, d.thingRows()...)
}

func (d *Daemon) noteHoldPaneClosed(window string) {
	h := &d.holds
	h.mu.Lock()
	var held []holdEntry
	for _, e := range h.holds {
		if e.owner.window == window {
			held = append(held, *e)
		}
	}
	idle := len(held)+len(h.things.list) == 0
	h.mu.Unlock()
	if idle {
		return
	}
	go func() {
		windowMove.Lock()
		kept := d.sessionHoldingWindow(window) != nil
		windowMove.Unlock()
		if kept {
			return
		}
		for _, e := range held {
			d.endHold(e.name, e.gen, holdReasonPaneClosed)
		}
		d.endPaneThings(window)
	}()
}

func (d *Daemon) waitHoldReleased(name string, deadline <-chan struct{}) (any, *verbError) {
	sub := d.events.subscribe(eventFilter{types: map[string]bool{EventHoldChanged: true}}, defaultEventQueue)
	defer d.events.unsubscribe(sub)
	e, held := d.holds.get(name)
	if !held {
		return waitMatched("hold-released", map[string]any{"name": name, "was_held": false}), nil
	}
	for {
		select {
		case <-deadline:
			return nil, verbErrParamVerb(ErrVerbTimeout, "timed out waiting for hold "+name+" to be released", "timeout", "list-holds", "It is held by "+d.holdRow(&e).Label+": "+e.reason+". Raise timeout (milliseconds), or ask its holder.")
		case <-sub.ch:
			if e, held = d.holds.get(name); !held {
				return waitMatched("hold-released", map[string]any{"name": name, "was_held": true}), nil
			}
		}
	}
}

type handoffHold struct {
	Name    string `json:"name"`
	Reason  string `json:"reason"`
	Window  string `json:"window,omitempty"`
	Link    string `json:"link,omitempty"`
	Far     string `json:"far,omitempty"`
	Plugin  string `json:"plugin,omitempty"`
	Outside bool   `json:"outside,omitempty"`
	PID     int    `json:"pid,omitempty"`
	TakenAt int64  `json:"taken_at"`
	Expires int64  `json:"expires,omitempty"`

	ID     string   `json:"id,omitempty"`
	Things []string `json:"things,omitempty"`
	Label  string   `json:"label,omitempty"`
	TTL    int64    `json:"ttl,omitempty"`
	Seq    uint64   `json:"seq,omitempty"`
	Number uint64   `json:"number,omitempty"`
}

func (r *handoffHold) owner() holdOwner {
	return holdOwner{window: r.Window, link: r.Link, far: r.Far, plugin: r.Plugin, outside: r.Outside, pid: r.PID}
}

func (h *holdTable) handoffState() []handoffHold {
	h.mu.Lock()
	defer h.mu.Unlock()
	out := make([]handoffHold, 0, len(h.holds)+len(h.things.list))
	for _, e := range h.holds {
		out = append(out, e.handoffRecord())
	}
	for _, e := range h.things.list {
		out = append(out, e.handoffHold)
	}
	return out
}

func (e *holdEntry) handoffRecord() handoffHold {
	r := handoffHold{
		Name: e.name, Reason: e.reason, Window: e.owner.window, Link: e.owner.link, Far: e.owner.far,
		Plugin: e.owner.plugin, Outside: e.owner.outside, PID: e.owner.pid, TakenAt: e.takenAt.UnixNano(),
	}
	if !e.expires.IsZero() {
		r.Expires = e.expires.UnixNano()
	}
	return r
}

func (d *Daemon) restoreHolds(in []handoffHold) {
	now := time.Now()
	h := &d.holds
	h.mu.Lock()
	defer h.mu.Unlock()
	for _, r := range in {
		if r.ID != "" {
			h.restoreThing(r)
			continue
		}
		if _, verr := holdName(r.Name); verr != nil || len(h.holds) >= holdMaxCount {
			continue
		}
		e := &holdEntry{
			name: r.Name, reason: r.Reason, takenAt: time.Unix(0, r.TakenAt),
			owner: r.owner(),
		}
		h.gen++
		e.gen = h.gen
		if r.Expires != 0 {
			e.expires = time.Unix(0, r.Expires)
			left := e.expires.Sub(now)
			if left <= 0 {
				continue
			}
			name, gen := e.name, e.gen
			e.timer = time.AfterFunc(left, func() { d.endHold(name, gen, holdReasonTTL) })
		}
		if h.holds == nil {
			h.holds = map[string]*holdEntry{}
		}
		h.holds[e.name] = e
	}
}

func (d *Daemon) checkRestoredHolds() {
	h := &d.holds
	h.mu.Lock()
	var gone []holdEntry
	for _, e := range h.holds {
		if e.owner.window != "" {
			gone = append(gone, *e)
		}
	}
	h.mu.Unlock()
	for _, e := range gone {
		if d.sessionHoldingWindow(e.owner.window) == nil {
			d.endHold(e.name, e.gen, holdReasonPaneClosed)
		}
	}
}
