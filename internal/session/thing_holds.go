package session

import (
	"cmp"
	"context"
	"encoding/json"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/Gaurav-Gosain/tuios/internal/config"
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

const (
	thingAsk      = 20 * time.Second
	thingMaxName  = 4096
	thingMaxOfOne = 64
)

var thingEpoch = time.Now()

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

type thingHold struct {
	handoffHold
	dirs [][]fs.FileInfo
	told map[string]heldTold
}

type thingTable struct {
	list  []*thingHold
	last  uint64
	now   func() time.Time
	wall  func() time.Time
	ask   time.Duration
	timer *time.Timer
	moved chan struct{}
	notes []thingNote
}

func holdReason(raw string) (string, *verbError) {
	reason := strings.Join(strings.Fields(strings.Map(func(r rune) rune {
		if unicode.IsControl(r) && !unicode.IsSpace(r) || InvisibleFormatRune(r) {
			return -1
		}
		return r
	}, raw)), " ")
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

func (d *Daemon) mayHold(cs *connState, path string) *verbError {
	if cs == nil || !cs.viaLink || d.linkPolicy(cs).Allows(config.LinkAllowOpen) {
		return nil
	}
	fsys, verr := d.linkWriteFS(cs, path)
	if verr == nil {
		fsys.Close()
	}
	return verr
}

func (d *Daemon) resolveThing(cs *connState, raw string) (string, *verbError) {
	kind, key, _ := strings.Cut(raw, ":")
	switch {
	case len(raw) > thingMaxName:
		return "", invalidParam("things", "a thing is at most 4096 bytes long")
	case strings.ContainsFunc(raw, unicode.IsControl):
		return "", invalidParam("things", "a thing cannot hold a control character")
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
	if verr := d.mayHold(cs, path); verr != nil {
		return "", verr
	}
	if kind == "checkout" {
		if path = gitstate.Find(path).Root; path == "" {
			return "", invalidParam("things", echoName(key)+" is not in a checkout on this machine")
		}
		if verr := d.mayHold(cs, path); verr != nil {
			return "", verr
		}
	}
	return kind + ":" + filepath.Clean(path), nil
}

func (e *thingHold) add(thing string) {
	e.Things = append(e.Things, thing)
	var dirs []fs.FileInfo
	if kind, path, _ := strings.Cut(thing, ":"); kind != "phone" {
		for up := ""; up != path; path = filepath.Dir(path) {
			fi, err := os.Stat(path)
			if err != nil || !fi.IsDir() {
				fi = nil
			}
			dirs, up = append(dirs, fi), path
			if filepath.Dir(path) == path {
				break
			}
		}
	}
	e.dirs = append(e.dirs, dirs)
}

func dirIn(a, b []fs.FileInfo) bool {
	return len(a) > 0 && a[0] != nil && slices.ContainsFunc(b, func(fi fs.FileInfo) bool { return fi != nil && os.SameFile(a[0], fi) })
}

func thingsOverlap(a, b *thingHold) bool {
	for i, x := range a.Things {
		_, x, _ = strings.Cut(x, ":")
		for j, y := range b.Things {
			_, y, _ = strings.Cut(y, ":")
			if x == "/" || y == "/" || pathUnder(x, y) || pathUnder(y, x) || dirIn(a.dirs[i], b.dirs[j]) || dirIn(b.dirs[j], a.dirs[i]) {
				return true
			}
		}
	}
	return false
}

func (t *thingTable) clock() int64 {
	if t.now != nil {
		return int64(t.now().Sub(thingEpoch))
	}
	return int64(time.Since(thingEpoch))
}

func (t *thingTable) date() int64 {
	switch {
	case t.wall != nil:
		return t.wall().UnixNano()
	case t.now != nil:
		return t.now().UnixNano()
	}
	return time.Now().UnixNano()
}

func (t *thingTable) find(id string) *thingHold {
	for _, e := range t.list {
		if e.ID == id {
			return e
		}
	}
	return nil
}

func (t *thingTable) before(e *thingHold) *thingHold {
	for _, o := range t.list {
		if o == e {
			break
		}
		if thingsOverlap(o, e) {
			return o
		}
	}
	return nil
}

func (t *thingTable) row(e *thingHold) HoldRow {
	row := HoldRow{
		Name: strings.Join(e.Things, ", "), Reason: e.Reason, Label: e.Label, Number: e.Number,
		Holder: e.Window, HolderHost: e.Link, HolderRemotePane: e.Far, TakenAt: e.TakenAt, ExpiresAt: t.date() + e.Expires - t.clock(),
	}
	if e.Number == 0 {
		if b := t.before(e); b != nil {
			row.WaitsFor = b.Label + ". Reason: " + b.Reason
		}
	}
	return row
}

func (t *thingTable) next() uint64 {
	t.last = max(t.last+1, uint64(max(t.date(), 0)/1e6))
	return t.last
}

func (h *holdTable) noteThing(e *thingHold, action, reason string) {
	h.things.notes = append(h.things.notes, thingNote{action, reason, h.things.row(e)})
	saved := e.handoffHold
	op := &logRow{Op: rowHold, Hold: &saved}
	if action == holdReleased {
		op = &logRow{Op: rowUnhold, Name: e.Name}
	}
	h.log.add(op)
}

func (h *holdTable) endThings(reason string, match func(*thingHold) bool) {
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
	h.endThings(holdReasonTTL, func(e *thingHold) bool { return e.Expires <= now })
	f(now)
	if t.timer != nil {
		t.timer.Stop()
		t.timer = nil
	}
	left := int64(ThingMaxTTL)
	for _, e := range t.list {
		if e.Number == 0 && t.before(e) == nil {
			e.Number, e.TakenAt = t.next(), t.date()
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

func (t *thingTable) held(e *thingHold) *verbError {
	return verbErrDetail(ErrVerbHeld, holdSentence(strings.Join(e.Things, ", "), e.Label, e.Reason, time.Duration(t.date()-e.TakenAt))+" Try again when it is free, or ask the holder.", "Nothing changed.")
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
	var fresh thingHold
	asks := p.Number == 0 && !p.Release
	if asks {
		if len(p.ID) < 8 || len(p.ID) > 64 || len(p.Things) == 0 || len(p.Things) > 8 {
			return nil, invalidParam("id", "hold-thing needs an id of 8 to 64 characters, and 1 to 8 things")
		}
		who := holdEntry{name: "thing/" + p.ID, owner: owner}
		if who.reason, verr = holdReason(p.Reason); verr != nil {
			return nil, verr
		}
		fresh.handoffHold = who.handoffRecord()
		for _, raw := range p.Things {
			thing, verr := d.resolveThing(cs, raw)
			if verr != nil {
				return nil, verr
			}
			fresh.add(thing)
		}
		fresh.ID, fresh.Label = p.ID, d.holdRow(&who).Label
		fresh.TTL = int64(min(max(cmp.Or(time.Duration(p.TTL)*time.Millisecond, ThingTTL), ThingMinTTL), ThingMaxTTL))
	}

	h := &d.holds
	t := &h.things
	var row HoldRow
	var moved chan struct{}
	waited := false
	look := func(now int64) {
		e := t.find(p.ID)
		switch {
		case e == nil && waited:
			row = t.row(&fresh)
			return
		case e == nil && asks:
			e = &fresh
			b := t.before(e)
			if b != nil && !p.Wait {
				verr = t.held(b)
				return
			}
			if len(t.list) >= holdMaxCount || t.countOf(e) >= thingMaxOfOne {
				verr = newVerbError(ErrVerbBusy, "too many holds: the daemon keeps at most 256, and 64 for one pane or linked machine. Try again when one ends")
				return
			}
			e.Seq, e.TakenAt, e.Expires = t.next(), t.date(), now+e.TTL
			t.list = append(t.list, e)
			if b != nil {
				h.noteThing(e, "waiting", "")
			}
		case e == nil || !e.owner().same(owner) || p.Number != 0 && p.Number != e.Number:
			verr = thingStale()
			return
		case p.Release:
			h.endThings(holdReasonReleased, func(o *thingHold) bool { return o == e })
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
		waited = true
		d.changeThings(look)
	}
	if verr != nil {
		return nil, verr
	}
	return map[string]any{"type": "thing_hold", "hold": row}, nil
}

func (t *thingTable) countOf(e *thingHold) (n int) {
	for _, o := range t.list {
		if o.owner().same(e.owner()) || e.Link != "" && o.Link == e.Link {
			n++
		}
	}
	return n
}

func (d *Daemon) keepHold(ctx context.Context, cs *connState, pass string) *verbError {
	owner, verr := d.holdCaller(cs)
	if verr != nil {
		return verr
	}
	ttl := int64(0)
	keep := func() bool {
		ttl = 0
		d.changeThings(func(now int64) {
			if e := d.holds.things.find(pass); e != nil && e.Number != 0 && e.owner().same(owner) {
				ttl = e.TTL
				e.Expires = now + ttl
			}
		})
		return ttl > 0
	}
	if !keep() {
		return thingStale()
	}
	tick := time.NewTicker(time.Duration(ttl) / 4)
	go func() {
		defer tick.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-tick.C:
				if !keep() {
					return
				}
			}
		}
	}()
	return nil
}

type pathHold struct {
	Number  uint64 `json:"number,omitempty"`
	Label   string `json:"label,omitempty"`
	Code    string `json:"code,omitempty"`
	Message string `json:"message,omitempty"`
}

func (h pathHold) refused() *verbError {
	if h.Code == "" {
		return nil
	}
	return newVerbError(h.Code, h.Message)
}

func twoHolds(from, to pathHold, apart bool) *verbError {
	if from.Label == "" || to.Label == "" || !apart && from.Number == to.Number {
		return nil
	}
	return verbErrDetail(ErrVerbHeld, "The source is held by "+from.Label+" and the target is held by "+to.Label+". A move cannot use two holds. Try again when one of them is free.", "Nothing changed.")
}

func (d *Daemon) holdOn(path, pass string) pathHold {
	h, verr := d.heldOver(path, pass)
	if verr != nil {
		h.Code, h.Message = verr.Code, verr.Message
	}
	return h
}

func (d *Daemon) heldMove(from, to, pass string) *verbError {
	a, averr := d.heldOver(from, pass)
	b, bverr := d.heldOver(to, pass)
	return cmp.Or(twoHolds(a, b, false), averr, bverr)
}

func (d *Daemon) heldAgainst(path, pass string) *verbError {
	_, verr := d.heldOver(path, pass)
	return verr
}

func (d *Daemon) heldOver(path, pass string) (over pathHold, verr *verbError) {
	t := &d.holds.things
	d.holds.mu.Lock()
	idle := len(t.list) == 0 && pass == ""
	d.holds.mu.Unlock()
	if idle {
		return over, nil
	}
	want := &thingHold{}
	want.add("file:" + realPath(path))
	if at := realParent(path); "file:"+at != want.Things[0] {
		want.add("file:" + at)
	}
	d.changeThings(func(int64) {
		if e := t.find(pass); pass != "" && (e == nil || e.Number == 0) {
			verr = thingStale()
			return
		}
		for _, e := range t.list {
			if e.Number == 0 || !thingsOverlap(e, want) {
				continue
			}
			if e.ID != pass {
				verr = t.held(e)
			} else if verr != nil {
				continue
			}
			over = pathHold{Number: e.Number, Label: e.Label}
		}
	})
	return over, verr
}

func (d *Daemon) heldCheck(path, pass string) func(string) *verbError {
	return func(final string) *verbError {
		return d.heldAgainst(filepath.Join(filepath.Dir(path), filepath.Base(final)), pass)
	}
}

func (h *holdTable) restoreThing(r handoffHold) {
	t := &h.things
	r.Expires = t.clock() + r.TTL
	t.last = max(t.last, r.Seq, r.Number)
	e := &thingHold{handoffHold: r}
	e.Things = nil
	for _, thing := range r.Things {
		e.add(thing)
	}
	t.list = append(t.list, e)
	slices.SortFunc(t.list, func(a, b *thingHold) int { return cmp.Compare(a.Seq, b.Seq) })
}

func (h *holdTable) holdAllThings() {
	h.restoreThing(handoffHold{
		ID: "damaged", Name: "thing/damaged", Things: []string{"file:/"}, Label: "tuios", TTL: int64(ThingMaxTTL), Number: 1, TakenAt: h.things.date(),
		Reason: "the file with the saved holds was damaged. This hold ends by itself after 5 minutes",
	})
}

func (d *Daemon) endPaneThings(window string) {
	d.changeThings(func(int64) {
		d.holds.endThings(holdReasonPaneClosed, func(e *thingHold) bool { return e.Window == window })
	})
}
