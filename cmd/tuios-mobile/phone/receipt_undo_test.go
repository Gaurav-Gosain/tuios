package phone

import (
	"encoding/json"
	"errors"
	"reflect"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/Gaurav-Gosain/mygo/v2/ui"

	"github.com/Gaurav-Gosain/tuios/internal/appui"
	"github.com/Gaurav-Gosain/tuios/internal/appui/termview"
	dc "github.com/Gaurav-Gosain/tuios/internal/daemonclient"
)

const (
	receiptLine = "Ship on Friday."
	receiptBody = "Use local time."
	receiptText = "> " + receiptLine + "\n\n" + receiptBody
)

type receiptAttempt struct {
	kind, machine, session, window, id, text string
}

type receiptBack struct {
	*askBack
	gates           map[string]chan struct{}
	started, posted chan string
	attempts        []receiptAttempt
	marks           []string
	refused, queued bool
}

func (b *receiptBack) hold(key string) {
	b.started <- key
	if gate := b.gates[key]; gate != nil {
		<-gate
	}
}

func (b *receiptBack) Mark(machine string, p map[string]any) (string, error) {
	id := p["id"].(string)
	key := p["action"].(string) + " " + id
	b.mu.Lock()
	b.marks = append(b.marks, machine+" "+key)
	b.mu.Unlock()
	b.hold(key)
	return id, nil
}

// Snooze and Undo call Refresh after posting their UI callbacks.
func (b *receiptBack) Refresh() { b.posted <- "mark" }

func (b *receiptBack) attempt(call receiptAttempt) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.attempts = append(b.attempts, call)
}

func (b *receiptBack) Queue(machine string, q dc.QueuedPrompt) (string, error) {
	b.attempt(receiptAttempt{"queue", machine, q.Session, q.Window, q.ID, q.Text})
	if err := q.Sending("run1"); err != nil {
		return "", err
	}
	b.hold("send")
	if b.refused {
		return "", &dc.VerbCallError{Code: "invalid_params", Message: "refused"}
	}
	b.mu.Lock()
	b.queued = true
	b.mu.Unlock()
	return "q1", nil
}

func (b *receiptBack) Queued(to Target) ([]Queued, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.queued && to.Window == "w2" {
		return []Queued{{ID: "q1", Daemon: "run1", State: "waiting", Preview: "> " + receiptLine}}, nil
	}
	return nil, nil
}

func (b *receiptBack) Mail(machine, session, window, text string) error {
	b.attempt(receiptAttempt{"mail", machine, session, window, "", text})
	b.hold("send")
	if b.refused {
		return &dc.VerbCallError{Code: "invalid_params", Message: "refused"}
	}
	return nil
}

type receiptRig struct {
	*askRig
	back       *receiptBack
	disk       keptFiles
	release    map[string]func()
	mail       bool
	row        Unsent
	receipt    string
	failTalk   bool
	fullWrites int
}

func newReceiptRig(t *testing.T, mail, refused bool) *receiptRig {
	t.Helper()
	base := &askBack{term: termview.New(60, 20, TermPalette(true), func() {}), ms: []Machine{{Name: "devbox"}}}
	base.talk = appui.Page{Entries: []appui.Entry{{ID: "1", Role: "user", Kind: "text", Text: receiptLine}}, Cursor: "1"}
	b := &receiptBack{askBack: base, gates: map[string]chan struct{}{}, started: make(chan string, 8), posted: make(chan string, 8), refused: refused}
	r := &receiptRig{askRig: &askRig{t: t, b: base, now: talkNow}, back: b, release: map[string]func(){}, mail: mail, receipt: "Queued for writer"}
	for _, key := range []string{"send", "snooze i1", "snooze i2", "restore i1", "restore i2"} {
		gate := make(chan struct{})
		b.gates[key] = gate
		r.release[key] = sync.OnceFunc(func() { close(gate) })
	}
	r.link(dc.TransportUp, 1)
	items := []dc.AttentionItem{
		{ID: "i1", Kind: dc.AttentionMail, Session: "web", Window: "w1", Name: "reader", Harness: "claude-code", Summary: "Green"},
		{ID: "i2", Kind: dc.AttentionMail, Session: "web", Window: "w3", Name: "editor", Summary: "Ready"},
	}
	if mail {
		r.receipt = "Sent to writer"
		items = append(items, dc.AttentionItem{ID: "letter", Kind: dc.AttentionMail, Session: "web", Window: "w2", Name: "writer", Summary: "When?"})
	}
	r.items(items...)
	if mail {
		r.set(func(m *Machine) { m.State.Agents = m.State.Agents[:1] })
	}
	h := r.disk.hooks()
	if err := h.Keep(keptTalks, []byte(`[
		{"Machine":"devbox","Session":"web","Window":"w5","Lines":[{"ID":"2","Role":"user","Text":"Newer"}]},
		{"Machine":"devbox","Session":"web","Window":"w6","Lines":[{"ID":"1","Role":"user","Text":"Older"}]}
	]`)); err != nil {
		t.Fatal(err)
	}
	keep := h.Keep
	h.Keep = func(key string, data []byte) error {
		if key == keptTalks && r.failTalk {
			if len(r.a.pending) != 64 {
				t.Fatalf("the conversation write saw %d waiting callbacks", len(r.a.pending))
			}
			r.fullWrites++
			return errors.New("full")
		}
		return keep(key, data)
	}
	h.KeepRunning = func(why string) func() {
		return func() {
			if why == "Sending a message" {
				b.posted <- "send"
			}
		}
	}
	r.a = New(b, h, Settings{})
	r.a.Now = func() time.Time { return r.now }
	r.Tester = ui.NewTesterWith(r.a.View, 393, 852, ui.TesterOptions{Dark: true, Now: talkNow})
	t.Cleanup(r.Close)
	for _, release := range r.release {
		t.Cleanup(release)
	}
	r.settle()
	return r
}

func (r *receiptRig) expect(ch <-chan string, want string) {
	r.t.Helper()
	select {
	case got := <-ch:
		if got != want {
			r.t.Fatalf("worker reported %q, want %q", got, want)
		}
	case <-time.After(5 * time.Second):
		r.t.Fatalf("worker did not report %q: %q", want, r.Texts())
	}
}

// Wait for the actual producer to finish posting. No frame or fake time
// passes here, including when a slot opens in a full callback queue.
func (r *receiptRig) post(key string) {
	r.t.Helper()
	n := len(r.a.pending)
	r.release[key]()
	if key == "send" {
		r.expect(r.back.posted, "send")
	} else {
		r.expect(r.back.posted, "mark")
	}
	if got := len(r.a.pending); got != n+1 {
		r.t.Fatalf("%s posted with %d callbacks waiting, now %d", key, n, got)
	}
}

// Drain the asynchronous item read before taking a callback count.
func (r *receiptRig) openMail(id string) {
	r.t.Helper()
	r.openItem(id)
	r.until("the Inbox item "+id, func() bool {
		row, ok := r.a.itemRow(r.page())
		v := r.a.asks[row.Key()]
		return ok && row.Item != nil && row.Item.ID == id && v != nil && v.mail.loaded
	})
}

func (r *receiptRig) openWriter() {
	if r.mail {
		r.openMail("letter")
		return
	}
	r.a.Open(Route{Kind: routeTalk, Machine: "devbox", Session: "web", Window: "w2", Title: "writer", Harness: "codex"}, false)
	r.settle()
}

// Queue uses a conversation quote and the message box. Mail replies to
// an Inbox item from a pane with no agent.
func (r *receiptRig) sendFromPhone() {
	r.t.Helper()
	r.openWriter()
	if !r.mail {
		r.until("the writer's message", func() bool { return r.HasText(receiptLine) })
		box, ok := r.Find(receiptLine)
		if !ok {
			r.t.Fatal("the quote is missing")
		}
		pt := ui.Point{X: box.X + 10, Y: box.Y + 8}
		r.FingerDown(pt)
		r.Advance(900 * time.Millisecond)
		r.FingerUp(pt)
		r.settle()
		r.tap("Quote")
		r.until("the saved quote", func() bool {
			_, ok := r.AccessNamed("Remove comment 1")
			return ok
		})
	}
	if err := r.Focus("Message writer"); err != nil {
		r.t.Fatal(err)
	}
	r.Type(receiptBody)
	r.settle()
	r.tap("Send")
	r.expect(r.back.started, "send")
	rows := r.a.out.records()
	if len(rows) != 1 || rows[0].ID == "" || rows[0].State != sendGoing || rows[0].SentAt == 0 || rows[0].Mail != r.mail ||
		rows[0].Machine != "devbox" || rows[0].Session != "web" || rows[0].Window != "w2" || rows[0].Title != "writer" {
		r.t.Fatalf("wrong message in flight: %+v", rows)
	}
	r.row = rows[0]
	r.checkOutbox(rows)
}

func (r *receiptRig) snooze(id string) {
	r.t.Helper()
	r.openMail(id)
	r.tap("Snooze")
	r.tap("1 hour")
	r.expect(r.back.started, "snooze "+id)
	if _, over := r.a.peekTop(); over || r.a.tab.Peek() != TabHome || len(r.a.pending) != 0 {
		r.t.Fatal("Snooze must leave Home ready for the callbacks")
	}
}

func (r *receiptRig) checkOutbox(rows []Unsent) {
	r.t.Helper()
	var stored []Unsent
	if err := json.Unmarshal(r.disk.get(keptUnsent), &stored); err != nil || stored == nil || !reflect.DeepEqual(stored, rows) {
		r.t.Fatalf("saved Outbox %+v, live %+v, error %v", stored, rows, err)
	}
}

func (r *receiptRig) accounting() {
	r.t.Helper()
	rows := r.a.out.records()
	r.checkOutbox(rows)
	want := receiptAttempt{"queue", "devbox", "web", "w2", r.row.ID, receiptText}
	if r.mail {
		want = receiptAttempt{"mail", "devbox", "web", "w2", "", receiptBody}
	}
	r.back.mu.Lock()
	calls := slices.Clone(r.back.attempts)
	r.back.mu.Unlock()
	if !slices.Equal(calls, []receiptAttempt{want}) {
		r.t.Fatalf("send attempts %+v, want exactly %+v", calls, want)
	}
	s := r.a.sends
	if r.back.refused {
		if len(rows) != 1 || rows[0].ID != r.row.ID || rows[0].State != sendRefused || rows[0].Why == "" || rows[0].whole() != want.text || s.gen != 0 {
			r.t.Fatalf("refused delivery changed the message: %+v, successes %d", rows, s.gen)
		}
		original := r.row
		original.State, original.Why = sendRefused, rows[0].Why
		if !reflect.DeepEqual(rows[0], original) {
			r.t.Fatalf("refusal changed the stored message: %+v, want %+v", rows[0], original)
		}
	} else if len(rows) != 0 || s.gen != 1 || len(s.after) != 0 || len(s.carry) != 0 {
		r.t.Fatalf("delivery left %+v, successes %d, retries %v, transfers %v", rows, s.gen, s.after, s.carry)
	}
	if r.mail || r.back.refused {
		if len(s.texts) != 0 || s.kept != 0 {
			r.t.Fatal("Mail or rejection populated the Queue text cache")
		}
		return
	}
	q := Queued{ID: "q1", Daemon: "run1", Preview: "> " + receiptLine}
	if len(s.texts) != 1 || s.kept != 1 || r.a.textOf(r.row.route(), q) != receiptText || s.texts[queuedKey{r.row.key(), q.ID}].daemon != q.Daemon {
		r.t.Fatalf("wrong text after delivery: %+v", s.texts)
	}
}

func (r *receiptRig) complete(key string) {
	r.t.Helper()
	r.post(key)
	r.Frame()
	if len(r.a.pending) != 0 {
		r.t.Fatalf("callbacks remain after %s", key)
	}
	if key == "send" {
		r.accounting()
	}
}

func (r *receiptRig) button(n notice) ui.Point {
	r.t.Helper()
	if got := r.a.note.Peek(); got != n || n.act != "Undo" || r.a.noteUndo == nil || !r.HasExactText(n.text) {
		r.t.Fatalf("lost the original action %+v, got %+v and %q", n, got, r.Texts())
	}
	b := r.at("Undo")
	if b.Offscreen || b.Bounds.W <= 0 || b.Bounds.H <= 0 {
		r.t.Fatalf("Undo is not visible: %v", b.Bounds)
	}
	return centre(b)
}

func (r *receiptRig) offer(id, name string) notice {
	r.t.Helper()
	n := notice{n: r.a.noteN + 1, text: "Snoozed " + name + " for an hour.", act: "Undo"}
	r.complete("snooze " + id)
	r.Advance(350 * time.Millisecond)
	r.button(n)
	return n
}

func (r *receiptRig) restore(id string, at ui.Point, held bool) {
	r.t.Helper()
	if !held {
		r.FingerDown(at)
	}
	r.FingerUp(at)
	r.expect(r.back.started, "restore "+id)
	if r.a.note.Peek().act != "" || r.a.noteUndo != nil {
		r.t.Fatal("the action stayed active after the press")
	}
}

func (r *receiptRig) restored(id string) {
	r.t.Helper()
	r.complete("restore " + id)
	r.sees("Undone.")
}

func (r *receiptRig) checkCalls(marks ...string) {
	r.t.Helper()
	r.accounting()
	r.back.mu.Lock()
	defer r.back.mu.Unlock()
	if !slices.Equal(r.back.marks, marks) || len(r.back.started) != 0 || len(r.back.posted) != 0 {
		r.t.Fatalf("mark attempts %q, want %q with no extra calls", r.back.marks, marks)
	}
}

// A failed promotion at the start of step must not consume a callback
// slot. The two real workers refill the first two slots as they open.
// Both completions run in the same drain, before the next paint.
func (r *receiptRig) fullFIFO(sendFirst bool) {
	r.t.Helper()
	a := r.a
	if cap(a.pending) != 64 || len(a.pending) != 0 {
		r.t.Fatalf("unexpected initial FIFO: %d/%d", len(a.pending), cap(a.pending))
	}
	first, second := "snooze i1", "send"
	if sendFirst {
		first, second = second, first
	}
	initial := a.noteN
	var trace []string
	after := a.after
	last := initial
	a.after = func(d time.Duration, fn func()) func() {
		if n := a.note.Peek(); n.n > last {
			trace = append(trace, n.text)
			last = n.n
		}
		return after(d, fn)
	}
	r.failTalk = true
	a.talkOf(Route{Kind: routeTalk, Machine: "devbox", Session: "web", Window: "w6"})
	if !a.talksDirty || a.savedTalks[0].Window != "w6" {
		r.t.Fatal("the older conversation was not promoted")
	}
	ran := 0
	for i := 1; i <= 64; i++ {
		step := func() {
			ran++
			if ran != i || a.noteN != initial || a.sends.gen != 0 || r.fullWrites != 1 {
				r.t.Fatalf("old callback %d ran at %d, notice %d, deliveries %d, writes %d", i, ran, a.noteN, a.sends.gen, r.fullWrites)
			}
			switch i {
			case 1:
				r.post(first)
			case 2:
				r.post(second)
			}
		}
		select {
		case a.pending <- step:
		default:
			r.t.Fatalf("callback %d did not fit", i)
		}
	}
	r.Frame()
	r.failTalk = false
	a.after = after
	r.accounting()
	want := []string{saveWarning}
	if sendFirst {
		want = append(want, r.receipt)
	}
	const text = "Snoozed reader for an hour."
	want = append(want, text)
	if !slices.Equal(trace, want) || ran != 64 || len(a.pending) != 0 || a.talkWarningAt != 0 || r.fullWrites != 1 {
		r.t.Fatalf("notices %q, want %q, ran %d, pending %d, warning at %d, writes %d", trace, want, ran, len(a.pending), a.talkWarningAt, r.fullWrites)
	}
	r.Advance(350 * time.Millisecond)
	r.restore("i1", r.button(notice{n: initial + len(want), text: text, act: "Undo"}), false)
	r.restored("i1")
}

// Advance ends in a 16 ms frame. Inspect the last frame before the
// original deadline and the frame exactly at it.
func (r *receiptRig) expire(n notice, due time.Time) {
	r.t.Helper()
	const frame = 16 * time.Millisecond
	r.Advance(due.Sub(r.Now()) - 2*frame)
	r.button(n)
	r.Frame()
	if !r.Now().Equal(due) || r.a.note.Peek() != (notice{}) {
		r.t.Fatalf("notice at the original deadline: %+v", r.a.note.Peek())
	}
	if _, ok := r.AccessNamed("Undo"); ok {
		r.t.Fatal("the expired Undo button is still present")
	}
}

func TestPhoneReceiptUndo(t *testing.T) {
	for _, kind := range []string{"queue", "mail"} {
		for _, phase := range []string{
			"full_snooze_first", "full_send_first", "deadline", "held", "newer", "refused",
			"matched", "expired", "page_entry", "passive", "restoring",
		} {
			t.Run(kind+"/"+phase, func(t *testing.T) {
				r := newReceiptRig(t, kind == "mail", phase == "refused")
				r.sendFromPhone()
				r.snooze("i1")
				r.checkReceiptOrder(phase)
			})
		}
	}
}

func (r *receiptRig) checkReceiptOrder(phase string) {
	r.t.Helper()
	a := r.a
	const first = "devbox snooze i1"
	switch phase {
	case "full_snooze_first", "full_send_first":
		r.fullFIFO(phase == "full_send_first")
		r.checkCalls(first, "devbox restore i1")
		return
	case "newer":
		r.snooze("i2")
	case "matched":
		r.openWriter()
		if r.page().key() != r.row.key() {
			r.t.Fatalf("wrong page for matching delivery: %+v", r.page())
		}
		before := a.noteN
		r.complete("send")
		if a.noteN != before {
			r.t.Fatalf("the matching page showed a receipt: %+v", a.note.Peek())
		}
	}
	due := r.Now().Add(10 * time.Second)
	n := r.offer("i1", "reader")
	switch phase {
	case "newer":
		r.Advance(5 * time.Second)
		at := r.button(n)
		r.FingerDown(at)
		newer := r.offer("i2", "editor")
		r.complete("send")
		r.button(newer)
		r.FingerUp(at)
		r.Advance(5 * time.Second)
		r.checkCalls(first, "devbox snooze i2")
		r.restore("i2", r.button(newer), false)
		r.restored("i2")
		r.checkCalls(first, "devbox snooze i2", "devbox restore i2")
		return
	case "deadline":
		r.Advance(5 * time.Second)
		r.complete("send")
		r.expire(n, due)
		r.checkCalls(first)
		return
	case "expired", "page_entry", "passive":
		switch phase {
		case "expired":
			r.expire(n, due)
		case "page_entry":
			r.openMail("i2")
		case "passive":
			a.Toast("Saved.")
			r.Frame()
			r.sees("Saved.")
		}
		if a.note.Peek().act != "" {
			r.t.Fatal("the earlier action is still visible")
		}
		r.complete("send")
		r.sees(r.receipt)
		r.checkCalls(first)
		return
	case "restoring":
		r.restore("i1", r.button(n), false)
		r.complete("send")
		r.sees(r.receipt)
	case "held":
		at := r.button(n)
		r.FingerDown(at)
		r.complete("send")
		r.button(n)
		r.restore("i1", at, true)
	case "refused", "matched":
		if phase == "refused" {
			r.complete("send")
		}
		r.restore("i1", r.button(n), false)
	}
	r.restored("i1")
	r.checkCalls(first, "devbox restore i1")
}
