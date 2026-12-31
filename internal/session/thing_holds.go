package session

import (
	"cmp"
	"encoding/json"
	"path/filepath"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/Gaurav-Gosain/tuios/internal/gitstate"
)

// ErrVerbStaleHold reports a renewal, a release or a write with a hold that
// has ended.
const ErrVerbStaleHold = "stale_hold"

// The ttl of a hold on a thing: the default and its limits.
const (
	ThingTTL    = 2 * time.Minute
	ThingMinTTL = 10 * time.Second
	ThingMaxTTL = 5 * time.Minute
)

const thingAsk = 20 * time.Second

// HoldThing is the params of hold-thing.
type HoldThing struct {
	ID      string   `json:"id"`
	Things  []string `json:"things,omitempty"`
	Reason  string   `json:"reason,omitempty"`
	TTL     int64    `json:"ttl,omitempty"`
	Wait    bool     `json:"wait,omitempty"`
	Number  uint64   `json:"number,omitempty"`
	Release bool     `json:"release,omitempty"`
}

type thingNote struct {
	action, reason string
	row            HoldRow
}

type thingTable struct {
	list  []*handoffHold
	last  uint64
	now   func() time.Time
	ask   time.Duration
	timer *time.Timer
	moved chan struct{}
	notes []thingNote
}

func holdReason(raw string) (string, *verbError) {
	reason := strings.Join(strings.Fields(raw), " ")
	if reason == "" {
		return "", invalidParam("reason", "reason is required: it tells the panes that wait what the hold is for")
	}
	if utf8.RuneCountInString(reason) > holdMaxReason {
		return "", invalidParam("reason", "reason is at most 200 characters")
	}
	return reason, nil
}

func holdSentence(name, label, reason string, taken time.Duration) string {
	return name + " is held by " + label + ". It was taken " + holdSpan(taken) + " ago. Reason: " + reason + "."
}

func resolveThing(raw string) (string, *verbError) {
	kind, key, _ := strings.Cut(raw, ":")
	switch {
	case kind == "phone" && key != "" && !strings.ContainsAny(key, "/ "):
		return raw, nil
	case kind != "checkout" && kind != "file" || key == "":
		return "", invalidParam("things", "a thing is checkout:PATH, file:PATH or phone:SERIAL, not "+echoName(raw))
	}
	path, verr := expandPath(key)
	if verr != nil {
		return "", verr
	}
	path = realPath(path)
	if kind == "checkout" {
		if path = gitstate.Find(path).Root; path == "" {
			return "", invalidParam("things", echoName(key)+" is not in a checkout on this machine")
		}
	}
	return kind + ":" + filepath.Clean(path), nil
}

func thingsOverlap(a, b []string) bool {
	for _, x := range a {
		_, x, _ = strings.Cut(x, ":")
		for _, y := range b {
			_, y, _ = strings.Cut(y, ":")
			if x == "/" || y == "/" || pathUnder(x, y) || pathUnder(y, x) {
				return true
			}
		}
	}
	return false
}

func (t *thingTable) clock() int64 {
	if t.now != nil {
		return t.now().UnixNano()
	}
	return time.Now().UnixNano()
}

func (t *thingTable) find(id string) *handoffHold {
	for _, e := range t.list {
		if e.ID == id {
			return e
		}
	}
	return nil
}

func (t *thingTable) before(e *handoffHold) *handoffHold {
	for _, o := range t.list {
		if o == e {
			break
		}
		if thingsOverlap(o.Things, e.Things) {
			return o
		}
	}
	return nil
}

func (t *thingTable) row(e *handoffHold) HoldRow {
	row := HoldRow{
		Name: strings.Join(e.Things, ", "), Reason: e.Reason, Label: e.Label, Number: e.Number,
		Holder: e.Window, HolderHost: e.Link, HolderRemotePane: e.Far, TakenAt: e.TakenAt, ExpiresAt: e.Expires,
	}
	if b := t.before(e); b != nil && e.Number == 0 {
		row.WaitsFor = b.Label + ". Reason: " + b.Reason
	}
	return row
}

func (t *thingTable) next(now int64) uint64 {
	t.last = max(t.last+1, uint64(now/1e6))
	return t.last
}

func (h *holdTable) noteThing(e *handoffHold, action, reason string) {
	h.things.notes = append(h.things.notes, thingNote{action, reason, h.things.row(e)})
	saved := *e
	op := &logRow{Op: rowHold, Hold: &saved}
	if action == holdReleased {
		op = &logRow{Op: rowUnhold, Name: e.Name}
	}
	h.log.add(op)
}

func (h *holdTable) endThings(reason string, match func(*handoffHold) bool) {
	kept := h.things.list[:0:0]
	for _, e := range h.things.list {
		if match(e) {
			h.noteThing(e, holdReleased, reason)
		} else {
			kept = append(kept, e)
		}
	}
	h.things.list = kept
}

func (d *Daemon) changeThings(f func(now int64)) {
	h := &d.holds
	t := &h.things
	h.mu.Lock()
	now := t.clock()
	h.endThings(holdReasonTTL, func(e *handoffHold) bool { return e.Expires <= now })
	f(now)
	if t.timer != nil {
		t.timer.Stop()
		t.timer = nil
	}
	left := int64(ThingMaxTTL)
	for _, e := range t.list {
		if e.Number == 0 && t.before(e) == nil {
			e.Number, e.TakenAt = t.next(now), now
			h.noteThing(e, holdTaken, "")
		}
		left = min(left, e.Expires-now)
	}
	if len(t.list) > 0 {
		t.timer = time.AfterFunc(time.Duration(left)+time.Millisecond, d.sweepThings)
	}
	notes := t.notes
	t.notes = nil
	if len(notes) > 0 && t.moved != nil {
		close(t.moved)
		t.moved = nil
	}
	h.mu.Unlock()
	for i := range notes {
		d.publishHold(notes[i].action, notes[i].reason, notes[i].row)
	}
}

func (d *Daemon) sweepThings() { d.changeThings(func(int64) {}) }

func (d *Daemon) thingRows() (rows []HoldRow) {
	t := &d.holds.things
	d.changeThings(func(int64) {
		for _, e := range t.list {
			rows = append(rows, t.row(e))
		}
	})
	return rows
}

func thingHeld(e *handoffHold, now int64) *verbError {
	return verbErrDetail(ErrVerbHeld, holdSentence(strings.Join(e.Things, ", "), e.Label, e.Reason, time.Duration(now-e.TakenAt))+" Try again when it is free, or ask the holder.", "Nothing changed.")
}

func thingStale() *verbError {
	return verbErrDetail(ErrVerbStaleHold, "This hold ended. Its holder was silent for too long, or its pane closed. Take the hold again before you change the thing.", "Nothing changed.")
}

func (d *Daemon) verbHoldThing(cs *connState, params json.RawMessage) (any, *verbError) {
	var p HoldThing
	if verr := decodeParams(params, &p); verr != nil {
		return nil, verr
	}
	owner, verr := d.holdCaller(cs)
	if verr != nil {
		return nil, verr
	}
	var fresh handoffHold
	asks := p.Number == 0 && !p.Release
	if asks {
		if len(p.ID) < 8 || len(p.ID) > 64 || len(p.Things) == 0 || len(p.Things) > 8 {
			return nil, invalidParam("id", "hold-thing needs an id of 8 to 64 characters, and 1 to 8 things")
		}
		who := holdEntry{name: "thing/" + p.ID, owner: owner}
		if who.reason, verr = holdReason(p.Reason); verr != nil {
			return nil, verr
		}
		fresh = who.handoffRecord()
		for _, raw := range p.Things {
			thing, verr := resolveThing(raw)
			if verr != nil {
				return nil, verr
			}
			fresh.Things = append(fresh.Things, thing)
		}
		fresh.ID, fresh.Label = p.ID, d.holdRow(&who).Label
		fresh.TTL = int64(min(max(cmp.Or(time.Duration(p.TTL)*time.Millisecond, ThingTTL), ThingMinTTL), ThingMaxTTL))
	}

	h := &d.holds
	t := &h.things
	var row HoldRow
	var moved chan struct{}
	look := func(now int64) {
		e := t.find(p.ID)
		switch {
		case e == nil && asks:
			e = &fresh
			b := t.before(e)
			if b != nil && !p.Wait {
				verr = thingHeld(b, now)
				return
			}
			if len(t.list) >= holdMaxCount {
				verr = newVerbError(ErrVerbBusy, "the daemon keeps at most 256 holds. Release one first")
				return
			}
			e.Seq, e.TakenAt, e.Expires = t.next(now), now, now+e.TTL
			t.list = append(t.list, e)
			if b != nil {
				h.noteThing(e, "waiting", "")
			}
		case e == nil || !e.owner().same(owner) || p.Number != 0 && p.Number != e.Number:
			verr = thingStale()
			return
		case p.Release:
			h.endThings(holdReasonReleased, func(o *handoffHold) bool { return o == e })
			return
		}
		e.Expires = now + e.TTL
		row = t.row(e)
		if t.moved == nil {
			t.moved = make(chan struct{})
		}
		moved = t.moved
	}
	d.changeThings(look)
	if verr == nil && asks && row.Number == 0 {
		if fresh.Expires == 0 {
			select {
			case <-moved:
			case <-time.After(cmp.Or(t.ask, min(thingAsk, time.Duration(fresh.TTL)/4))):
			case <-d.ctx.Done():
			}
		}
		d.changeThings(look)
	}
	if verr != nil {
		return nil, verr
	}
	return map[string]any{"type": "thing_hold", "hold": row}, nil
}

func (d *Daemon) heldAgainst(path, pass string) (verr *verbError) {
	t := &d.holds.things
	d.holds.mu.Lock()
	idle := len(t.list) == 0 && pass == ""
	d.holds.mu.Unlock()
	if idle {
		return nil
	}
	want := []string{"file:" + realPath(path)}
	d.changeThings(func(now int64) {
		if e := t.find(pass); pass != "" && (e == nil || e.Number == 0) {
			verr = thingStale()
			return
		}
		for _, e := range t.list {
			if e.Number != 0 && e.ID != pass && thingsOverlap(e.Things, want) {
				verr = thingHeld(e, now)
			}
		}
	})
	return verr
}

func (d *Daemon) heldCheck(path, pass string) func() *verbError {
	return func() *verbError { return d.heldAgainst(path, pass) }
}

func (h *holdTable) restoreThing(r handoffHold) {
	t := &h.things
	r.Expires = t.clock() + r.TTL
	t.last = max(t.last, r.Seq, r.Number)
	t.list = append(t.list, &r)
	slices.SortFunc(t.list, func(a, b *handoffHold) int { return cmp.Compare(a.Seq, b.Seq) })
}

func (h *holdTable) holdAllThings() {
	h.restoreThing(handoffHold{
		ID: "damaged", Name: "thing/damaged", Things: []string{"file:/"}, Label: "tuios", TTL: int64(ThingMaxTTL), Number: 1,
		Reason: "the file with the saved holds was damaged",
	})
}

func (d *Daemon) endPaneThings(window string) {
	d.changeThings(func(int64) {
		d.holds.endThings(holdReasonPaneClosed, func(e *handoffHold) bool { return e.Window == window })
	})
}
