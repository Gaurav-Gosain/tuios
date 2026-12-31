package phone

import (
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Gaurav-Gosain/mygo/v2/ui"

	"github.com/Gaurav-Gosain/tuios/internal/appui"
	"github.com/Gaurav-Gosain/tuios/internal/appui/termview"
	dc "github.com/Gaurav-Gosain/tuios/internal/daemonclient"
)

type talkBack struct {
	Backend
	mu      sync.Mutex
	m       Machine
	entries []appui.Entry
	refuse  error
	noSend  error
	reads   int
	older   chan struct{}
	asks    bool
	calls   []string
	queue   []Queued

	oldDaemon bool
	onPrompt  func()
}

func (b *talkBack) OpenPane(string, string, string, func()) Pane {
	return artPane{termview.New(80, 24, termview.Palette{}, func() {})}
}

func (b *talkBack) Snapshot() Snapshot {
	b.mu.Lock()
	defer b.mu.Unlock()
	return Snapshot{Machines: []Machine{b.m}}
}

func (b *talkBack) note(words ...string) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.calls = append(b.calls, strings.Join(words, " "))
}

func (b *talkBack) called(words string) bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	return slices.Contains(b.calls, words)
}

func (b *talkBack) AskRights(string) Rights { return b.m.Rights }
func (b *talkBack) Refresh()                {}
func (b *talkBack) Retry(string)            {}

func (b *talkBack) Windows(string, string) ([]dc.WindowRow, error) {
	return nil, errors.New("none")
}

func (b *talkBack) Layout(string, string) (*Tree, error) { return nil, errors.New("none") }

func (b *talkBack) Queue(_ string, q dc.QueuedPrompt) (string, error) {
	b.mu.Lock()
	err := b.noSend
	b.mu.Unlock()
	if err != nil {
		return "", err
	}
	b.note("queue", q.Text)
	return "q1", q.Sending("run1")
}

func (b *talkBack) Queued(t Target) ([]Queued, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	for _, q := range b.queue {
		if t.Daemon != "" && q.Daemon != "" && q.Daemon != t.Daemon {
			return nil, dc.ErrOtherDaemon
		}
	}
	return slices.Clone(b.queue), nil
}

func (b *talkBack) Conditions(Target) (bool, error) { return !b.oldDaemon, nil }

func (b *talkBack) Unqueue(_ Target, id string, _ dc.Expect) error {
	b.note("unqueue", id)
	b.mu.Lock()
	defer b.mu.Unlock()
	b.queue = slices.DeleteFunc(slices.Clone(b.queue), func(q Queued) bool { return q.ID == id })
	return nil
}

func (b *talkBack) SendNow(_ Target, text string, _ dc.Expect) error {
	b.note("send-now", text)
	return nil
}

func (b *talkBack) Prompt(string, string, string) (dc.Prompt, error) {
	b.note("prompt")
	if b.onPrompt != nil {
		b.onPrompt()
	}
	return dc.Prompt{Found: b.asks}, nil
}

func (b *talkBack) Approval(_, id string) (dc.Approval, error) {
	return dc.Approval{}, errors.New("no approval " + id)
}

func (b *talkBack) CallAs(t Target, verb string, params map[string]any, _ any) error {
	_, err := b.Do(t.Machine, verb, params)
	return err
}

func (b *talkBack) Do(_, verb string, params map[string]any) (map[string]any, error) {
	keys, _ := params["keys"].(string)
	b.note(verb, keys)
	return nil, nil
}

func (b *talkBack) Transcript(_, _, window, after, before string) (appui.Page, error) {
	if before != "" {
		<-b.older
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	b.reads++
	if b.refuse != nil {
		return appui.Page{}, b.refuse
	}
	if window != "w1" {
		return appui.Page{Entries: []appui.Entry{{ID: "other", Role: "assistant", Kind: "text", Text: "The other agent."}}, Cursor: "1"}, nil
	}
	from, to := max(0, len(b.entries)-appui.TranscriptPage), len(b.entries)
	if after != "" {
		from, _ = strconv.Atoi(after)
		to = min(to, from+appui.TranscriptPage)
	}
	if before != "" {
		to, _ = strconv.Atoi(before)
		from = max(0, to-appui.TranscriptPage)
	}
	p := appui.Page{Entries: slices.Clone(b.entries[from:to]), Cursor: strconv.Itoa(to), More: after != "" && to < len(b.entries)}
	if from > 0 && after == "" {
		p.Older = strconv.Itoa(from)
	}
	return p, nil
}

func lineOf(i int) string { return fmt.Sprintf("Line %04d.", i) }

func (b *talkBack) grow(n int) {
	b.mu.Lock()
	defer b.mu.Unlock()
	for range n {
		i := len(b.entries) + 1
		b.entries = append(b.entries, appui.Entry{ID: strconv.Itoa(i), Role: "assistant", Kind: "text", Text: lineOf(i)})
	}
}

func (b *talkBack) set(fn func(m *Machine)) {
	b.mu.Lock()
	defer b.mu.Unlock()
	fn(&b.m)
}

func (b *talkBack) mark(n uint64) {
	b.set(func(m *Machine) { m.State.Grown = map[string]uint64{"w1": n} })
}

type talkRig struct {
	*ui.Tester
	t testing.TB
	a *App
	b *talkBack
	x float32
	y float32
}

var talkNow = time.Date(2026, 12, 6, 9, 41, 0, 0, time.UTC)

var readerAt = Route{Kind: routeTalk, Machine: "devbox", Session: "web", Window: "w1", Title: "reader", Harness: "claude-code"}

func newTalk(t testing.TB, entries int, w, h float32, h2 Hooks, prep ...func(*talkBack)) *talkRig {
	t.Helper()
	ago := func(d time.Duration) int64 { return talkNow.Add(-d).UnixNano() }
	b := &talkBack{older: make(chan struct{}), m: Machine{Name: "devbox", Status: dc.TransportStatus{State: dc.TransportUp}, State: appui.State{
		Up: true, Opened: 1, Read: 1,
		Agents: []dc.Agent{
			{Window: "w1", Session: "web", Name: "reader", Harness: "claude-code", State: dc.AgentIdle, StateAt: ago(2 * time.Hour)},
			{Window: "w2", Session: "web", Name: "finisher", Harness: "claude-code", State: "done", FinishedUnread: true, StateAt: ago(time.Hour)},
		},
	}}}
	b.grow(entries)
	for _, fn := range prep {
		fn(b)
	}
	a := New(b, h2, Settings{})
	a.Now = func() time.Time { return talkNow }
	tt := ui.NewTesterWith(a.View, w, h, ui.TesterOptions{Dark: true, Now: talkNow})
	t.Cleanup(tt.Close)
	r := &talkRig{Tester: tt, t: t, a: a, b: b, x: 60, y: 400}
	r.settle()
	return r
}

func openTalk(t testing.TB, entries int, w, h float32, prep ...func(*talkBack)) *talkRig {
	t.Helper()
	r := newTalk(t, entries, w, h, Hooks{}, prep...)
	r.a.start(TabHome, readerAt)
	if entries > 0 {
		r.until("the last line shows", func() bool { return r.HasText(lineOf(entries)) })
	}
	r.settle()
	return r
}

func (r *talkRig) settle() { r.Advance(500 * time.Millisecond) }

func (r *talkRig) until(what string, ok func() bool) {
	r.t.Helper()
	for end := time.Now().Add(10 * time.Second); !ok(); r.Advance(20 * time.Millisecond) {
		if time.Now().After(end) {
			r.t.Fatalf("not reached: %s: %q", what, r.Texts())
		}
		r.a.Redraw()
		time.Sleep(time.Millisecond)
	}
}

func (r *talkRig) tap(name string) {
	r.t.Helper()
	if err := r.Click(name); err != nil {
		r.t.Fatalf("%v: %q", err, r.Texts())
	}
	r.settle()
}

func (r *talkRig) scroll(dy float32) {
	r.Scroll(ui.Point{X: r.x + 100, Y: 400}, 0, dy)
	r.settle()
}

func (r *talkRig) talk() *talk { return r.a.talkOf(readerAt) }

func (r *talkRig) wantAll(n int) {
	r.t.Helper()
	got := r.talk().conv.Entries
	if len(got) != n {
		r.t.Fatalf("the app holds %d entries, want %d", len(got), n)
	}
	for i, e := range got {
		if e.ID != strconv.Itoa(i+1) {
			r.t.Fatalf("entry %d is %s: the conversation has a gap or a duplicate", i+1, e.ID)
		}
	}
}

func (r *talkRig) top() (string, float32) {
	r.t.Helper()
	for _, s := range r.Texts() {
		if at, ok := r.Find(s); ok && strings.HasPrefix(s, "Line ") && at.Y > 160 {
			return s, at.Y
		}
	}
	r.t.Fatalf("no line shows: %q", r.Texts())
	return "", 0
}

func (r *talkRig) wantAt(what, text string, y float32) {
	r.t.Helper()
	at, ok := r.Find(text)
	if !ok || at.Y < y-1 || at.Y > y+1 {
		r.t.Fatalf("%s: %q is at %v (shown %v), want %v", what, text, at.Y, ok, y)
	}
}

func (r *talkRig) opened(kind routeKind) {
	r.t.Helper()
	if top, ok := r.a.peekTop(); !ok || top.Kind != kind || top.key() != readerAt.key() {
		r.t.Fatalf("the page is %+v (%v), want kind %d of the same agent", top, ok, kind)
	}
}

// TestConversationPagesBackward: scrolling up reads each older page once, and
// the line under the eyes stays where it is as a page lands.
func TestConversationPagesBackward(t *testing.T) {
	r := openTalk(t, 450, 393, 852)
	for step := 0; len(r.talk().conv.Entries) < 450; step++ {
		if step > 400 {
			t.Fatalf("%d entries after %d steps", len(r.talk().conv.Entries), step)
		}
		held := len(r.talk().conv.Entries)
		r.scroll(-300)
		if first := ui.Untrack(func() int { f, _ := r.talk().list.Visible(); return f }); first <= talkNearTop {
			text, y := r.top()
			r.until("a read of the older page", func() bool {
				select {
				case r.b.older <- struct{}{}:
					return true
				default:
					return false
				}
			})
			r.until("an older page", func() bool { return len(r.talk().conv.Entries) > held })
			r.settle()
			r.wantAt("an older page moved the text", text, y)
		}
	}
	r.wantAll(450)
	r.scroll(-100000)
	if !r.HasText(lineOf(1)) {
		t.Fatalf("the first line does not show: %q", r.Texts())
	}
	if r.b.reads != 5 {
		t.Errorf("%d reads for 450 entries, want 5", r.b.reads)
	}
}

// TestConversationFollowsLive: new entries show at the end, and a person who
// reads higher up keeps their place and sees how many came.
func TestConversationFollowsLive(t *testing.T) {
	r := openTalk(t, 60, 393, 852)
	r.b.grow(1)
	r.b.mark(10)
	r.until("the new line", func() bool { return r.HasText(lineOf(61)) })
	r.scroll(-900)
	text, y := r.top()
	r.b.grow(3)
	r.b.mark(11)
	r.until("a word of the new lines", func() bool { return r.HasText("3 new") })
	r.wantAt("new lines moved the text", text, y)
	r.tap("Jump to the latest message")
	r.until("the end", func() bool { return r.HasText(lineOf(64)) })
	r.wantAll(64)
}

// TestReconnectReadsWhatWasMissed: events do not come again after a reconnect,
// so the open stream alone must make the app read on, for as many pages as it
// takes.
func TestReconnectReadsWhatWasMissed(t *testing.T) {
	r := openTalk(t, 60, 393, 852)
	r.b.set(func(m *Machine) { m.Status.State = dc.TransportDown })
	r.b.grow(250)
	r.until("the word that it is offline", func() bool {
		_, named := r.AccessNamed("devbox is not connected. Messages that you send wait here.")
		return named && r.HasText("Not connected")
	})
	if !r.HasText(lineOf(60)) {
		t.Fatalf("the conversation is gone while offline: %q", r.Texts())
	}
	r.b.set(func(m *Machine) { m.Status.State, m.State.Opened = dc.TransportUp, 20 })
	r.until("the missed lines", func() bool { return r.HasText(lineOf(310)) })
	r.wantAll(310)
}

// TestTerminalAndBack: the terminal is one tap away, and the way back finds the
// same line at the same place and the draft as it was.
func TestTerminalAndBack(t *testing.T) {
	r := openTalk(t, 90, 393, 852)
	r.scroll(-1200)
	if err := r.Focus("Message reader"); err != nil {
		t.Fatal(err)
	}
	r.Type("half a thought")
	r.settle()
	text, y := r.top()
	r.tap("Terminal")
	r.opened(routePane)
	if !r.a.back() {
		t.Fatal("Back leaves the app")
	}
	r.settle()
	r.opened(routeTalk)
	r.wantAt("the way back lost the place", text, y)
	draft := r.a.draft(talkDraft + readerAt.key())
	if got := draft.Peek(); got != "half a thought" {
		t.Fatalf("the draft is %q", got)
	}
	r.tap("Send")
	if got := draft.Peek(); got != "" {
		t.Fatalf("Send leaves %q", got)
	}
	r.until("the message goes out", func() bool { return r.b.called("queue half a thought") })
}

// TestNoConversationSaysWhy: a refusal names the machine and the setting in
// words, takes away what was read before, and offers the terminal.
func TestNoConversationSaysWhy(t *testing.T) {
	verb := func(code string, h *dc.VerbHint) error {
		return &dc.VerbCallError{Code: code, Message: "raw words of the daemon", Hint: h}
	}
	for name, tc := range map[string]struct {
		err  error
		want []string
	}{
		"missing grant": {verb("forbidden", &dc.VerbHint{Missing: []string{"transcripts"}, Table: "[hosts.tablet]"}),
			[]string{"devbox does not let this device read conversations.", "[hosts.tablet]\nallow = [..., \"transcripts\"]"}},
		"not the person":  {dc.ErrNotPerson, []string{"devbox shows conversations only to you, and it cannot tell that this device is yours."}},
		"no transcript":   {verb("no_transcript", nil), []string{"reader has no conversation to show yet.", "tuios integration install claude-code"}},
		"unknown harness": {verb("unsupported_harness", nil), []string{"Open the terminal to see what the agent does."}},
		"older tuios":     {verb(dc.ErrVerbUnknownVerb, nil), []string{"devbox runs an older tuios."}},
	} {
		t.Run(name, func(t *testing.T) {
			r := openTalk(t, 5, 393, 852)
			r.b.mu.Lock()
			r.b.refuse = tc.err
			r.b.mu.Unlock()
			r.b.mark(30)
			for _, s := range tc.want {
				r.until(strconv.Quote(s), func() bool { return r.HasText(s) })
			}
			for _, s := range []string{lineOf(5), "raw words"} {
				if r.HasText(s) {
					t.Errorf("the screen still shows %q", s)
				}
			}
			r.tap("Open terminal")
			r.opened(routePane)
			r.a.back()
			r.b.mu.Lock()
			r.b.refuse = nil
			r.b.mu.Unlock()
			r.settle()
			r.tap("Try again")
			r.until("a new read", func() bool { return r.HasText(lineOf(5)) })
		})
	}
}

// TestTabletShowsListAndConversation: the list and a conversation stand side by
// side, a tap changes only the conversation, and Back from the terminal shows
// it again.
func TestTabletShowsListAndConversation(t *testing.T) {
	r := newTalk(t, 5, 1280, 800, Hooks{})
	r.a.start(TabHome, readerAt)
	r.until("the conversation", func() bool { return r.HasText(lineOf(5)) })
	at, ok := r.Find("finisher")
	if !ok || at.X > 420 {
		t.Fatalf("the list is gone: %v %v", at, ok)
	}
	if at, _ := r.Find(lineOf(5)); at.X < 420 {
		t.Fatalf("the conversation is at %v, over the list", at.X)
	}
	if _, ok := r.AccessNamed("Back"); ok {
		t.Error("Back shows beside the list")
	}
	r.ClickAt(ui.Point{X: at.X, Y: at.Y})
	r.until("the other conversation", func() bool { return r.HasText("The other agent.") })
	r.a.Open(readerAt, true)
	r.settle()
	r.a.showTerminal(readerAt)
	r.settle()
	r.opened(routePane)
	r.a.back()
	r.settle()
	if !r.HasText(lineOf(5)) {
		t.Fatalf("Back does not show the conversation: %q", r.Texts())
	}
}

// TestKeyboardLeavesTheEndInView: with the on-screen keyboard open the last
// line, the draft and Send are above it.
func TestKeyboardLeavesTheEndInView(t *testing.T) {
	r := openTalk(t, 60, 393, 852)
	r.SetInsets(24, 0, 300, 0)
	r.settle()
	send, ok := r.AccessNamed("Send")
	if !ok || send.Bounds.Y+send.Bounds.H > 552 {
		t.Fatalf("Send is at %v (shown %v), the keyboard starts at 552", send.Bounds, ok)
	}
	if at, ok := r.Find(lineOf(60)); !ok || at.Y+at.H > send.Bounds.Y {
		t.Fatalf("the last line is at %v (shown %v), Send at %v", at, ok, send.Bounds)
	}
}

// TestFailedSendKeepsTheWords: words that did not go out stay over the message
// box, and Edit brings them back into it.
func TestFailedSendKeepsTheWords(t *testing.T) {
	r := openTalk(t, 5, 393, 852, func(b *talkBack) { b.noSend = errors.New("the link closed") })
	d := r.a.draft(talkDraft + readerAt.key())
	d.Set("keep me")
	r.settle()
	r.tap("Send")
	r.until("the message waits", func() bool { return r.HasText("Not sent yet. The app tries again.") })
	r.openQueue()
	r.tap("Edit: keep me")
	if d.Peek() != "keep me" || len(r.a.out.all()) != 0 {
		t.Fatalf("the draft is %q and %d messages wait", d.Peek(), len(r.a.out.all()))
	}
}

// TestLatestNeverMovesTheLayout: the Latest button floats in one place over the
// messages. The end of the list stays where it is as the button comes and goes,
// and as the finger turns back down.
func TestLatestNeverMovesTheLayout(t *testing.T) {
	for name, tc := range map[string]struct {
		draft string
		w, h  float32
	}{"phone": {"", 393, 852}, "tablet": {"", 1280, 752}, "a draft of three lines": {"one\ntwo\nthree", 393, 852}} {
		t.Run(name, func(t *testing.T) {
			r := openTalk(t, 90, tc.w, tc.h)
			r.x = tc.w * 0.5
			r.a.draft(talkDraft + readerAt.key()).Set(tc.draft)
			r.settle()
			low := func() float32 {
				l, ok := r.AccessNamed("Send")
				if !ok {
					t.Fatal("no Send")
				}
				return l.Bounds.Y
			}
			end := low()
			if r.HasText("Latest") {
				t.Fatal("the button shows at the end")
			}
			r.scroll(-20)
			at, ok := r.AccessNamed("Jump to the latest message")
			if !ok || low() != end {
				t.Fatalf("the button (%v) moved the message box from %v to %v", ok, end, low())
			}
			r.scroll(-600)
			if on := r.talk().reading.Peek(); on != (tc.w < 600) {
				t.Fatalf("reading is %v at a width of %v", on, tc.w)
			}
			if got, _ := r.AccessNamed("Jump to the latest message"); got.Bounds != at.Bounds || low() != end {
				t.Fatalf("on the way up the button went from %v to %v and the message box from %v to %v", at.Bounds, got.Bounds, end, low())
			}
			r.scroll(40)
			if got, _ := r.AccessNamed("Jump to the latest message"); r.talk().reading.Peek() || got.Bounds != at.Bounds || low() != end {
				t.Fatalf("on the way down the button went from %v to %v and the message box from %v to %v", at.Bounds, got.Bounds, end, low())
			}
			r.tap("Jump to the latest message")
			if !r.HasText(lineOf(90)) || low() != end || r.HasText("Latest") {
				t.Fatalf("at the end the message box is at %v, was %v: %q", low(), end, r.Texts())
			}
		})
	}
}

func atWork(b *talkBack) {
	b.m.State.Agents[0].State, b.m.State.Agents[0].StateAt = dc.AgentWorking, talkNow.Add(-time.Minute).UnixNano()
}

// TestStopStopsOnlyWork: Stop sends Escape to an agent at work. It sends
// nothing when a question is open, because Escape rejects it.
func TestStopStopsOnlyWork(t *testing.T) {
	for _, asks := range []bool{false, true} {
		r := openTalk(t, 5, 393, 852, atWork, func(b *talkBack) { b.asks = asks })
		r.tap("Stop")
		if asks {
			r.until("the reason", func() bool { return r.HasText("Not stopped. reader asks you something. Answer it first.") })
		} else {
			r.until("the key", func() bool { return r.b.called("send-keys Escape") })
		}
		if r.b.called("send-keys Escape") == asks {
			t.Errorf("asks %v: the app did %q", asks, r.b.calls)
		}
	}
	r := openTalk(t, 5, 393, 852, atWork, func(b *talkBack) { b.m.State.Agents[0].Harness = "opencode" })
	if _, ok := r.AccessNamed("Stop"); ok {
		t.Error("Stop shows for an agent whose Escape does something else")
	}
}

// TestStopEndsOnlyTheWorkThatThePersonSaw: the machine sees no question, but the
// app hears of one, or of other work, before the key goes.
func TestStopEndsOnlyTheWorkThatThePersonSaw(t *testing.T) {
	for want, then := range map[string]func(*dc.Agent){
		"": func(ag *dc.Agent) { ag.State = dc.AgentIdle },
		"Not stopped. reader started other work.": func(ag *dc.Agent) { ag.StateAt++ },
	} {
		r := openTalk(t, 5, 393, 852, atWork)
		r.b.onPrompt = func() {
			r.b.mu.Lock()
			defer r.b.mu.Unlock()
			r.b.m.State.Agents = slices.Clone(r.b.m.State.Agents)
			then(&r.b.m.State.Agents[0])
		}
		r.tap("Stop")
		r.until("the look", func() bool { return r.b.called("prompt") })
		r.settle()
		if want != "" {
			r.until("the reason", func() bool { return r.HasText(want) })
		}
		if r.b.called("send-keys Escape") {
			t.Errorf("%q: Escape went to other work", want)
		}
	}
}

// TestStopStaysWhileThePersonTypes: with words in the box both Stop and Send
// show, and Send adds the message to the work.
func TestStopStaysWhileThePersonTypes(t *testing.T) {
	r := openTalk(t, 5, 393, 852, atWork)
	if _, ok := r.AccessNamed("Send"); ok {
		t.Error("Send shows with nothing to send")
	}
	if err := r.Focus("Add a message"); err != nil {
		t.Fatal(err)
	}
	r.Type("and the docs")
	r.settle()
	stop, ok := r.AccessNamed("Stop")
	if !ok || stop.Bounds.W < 44 || stop.Bounds.H < 44 {
		t.Fatalf("Stop is %v (shown %v)", stop.Bounds, ok)
	}
	r.tap("Send")
	r.until("the message", func() bool { return r.b.called("queue and the docs") })
}

// TestQueueShowsAndGivesBack: the messages that wait on the machine show over
// the box. Take back puts the words into it, and Send now sends them at once.
func TestQueueShowsAndGivesBack(t *testing.T) {
	r := openTalk(t, 5, 393, 852, atWork, func(b *talkBack) {
		b.queue = []Queued{{ID: "q7", Preview: "then the docs", State: "waiting"}, {ID: "q8", Preview: "and the ch", State: "waiting"}}
	})
	r.until("the queue", func() bool { return r.HasText("2 messages wait") })
	r.openQueue()
	r.a.change(func() { r.a.keepText(readerAt, "", "q8", "and the changelog") })
	r.settle()
	r.tap("Send now: and the changelog")
	r.until("the message goes at once", func() bool { return r.b.called("send-now and the changelog") && r.HasText("1 message waits") })
	r.a.change(func() { r.a.keepText(readerAt, "", "q7", "then the docs, please") })
	r.settle()
	r.openQueue()
	r.tap("Take back: then the docs, please")
	d := r.a.draft(talkDraft + readerAt.key())
	r.until("the words come back", func() bool { return d.Peek() == "then the docs, please" })
	if r.HasText("messages wait") || r.HasText("message waits") {
		t.Errorf("the queue still shows: %q", r.Texts())
	}
}

// TestWorkShowsAsSteps: the work in hand shows a line for each step and a card
// for the one that runs. The work of an earlier turn is one line.
func TestWorkShowsAsSteps(t *testing.T) {
	r := openTalk(t, 0, 393, 852, atWork, func(b *talkBack) {
		b.entries = []appui.Entry{
			{ID: "1", Role: "user", Kind: "text", Text: "First ask"},
			{ID: "2", Role: "assistant", Kind: "tool_call", Tool: "Read", Target: "a/old.go", Status: "ok", ToolID: "t1"},
			{ID: "3", Role: "assistant", Kind: "tool_call", Tool: "Read", Target: "a/older.go", Status: "ok", ToolID: "t2"},
			{ID: "4", Role: "user", Kind: "text", Text: "Second ask"},
			{ID: "5", Role: "assistant", Kind: "tool_call", Tool: "Read", Target: "a/new.go", Status: "ok", ToolID: "t3"},
			{ID: "6", Role: "tool", Kind: "tool_result", Status: "ok", ToolID: "t3", Text: "one\ntwo\n"},
			{ID: "7", Role: "assistant", Kind: "tool_call", Tool: "Bash", Target: "go test ./...", Status: "running", ToolID: "t4", At: talkNow.Add(-20 * time.Second).UnixMilli()},
		}
	})
	r.until("the conversation", func() bool { return r.HasText("Second ask") })
	for _, want := range []string{"Read 2 files", "Read new.go", "2 lines", "Running all tests", "$ go test ./...", "0:20"} {
		if !r.HasText(want) {
			t.Errorf("%q does not show: %q", want, r.Texts())
		}
	}
	if r.HasText("old.go") {
		t.Error("the files of an earlier turn show")
	}
	r.tap("Read 2 files")
	if !r.HasText("old.go") || !r.HasText("older.go") {
		t.Errorf("a touch does not show the files: %q", r.Texts())
	}
	r.b.set(func(m *Machine) { m.Status.State = dc.TransportDown })
	r.until("the lost link", func() bool { return r.HasText("Not connected") })
	if r.HasText("Running all tests") {
		t.Error("the app says that a command runs, but it cannot know")
	}
}

// TestNoticeLeavesTheNewestMessage: a notice in a conversation does not cover
// the message that the person just sent, or the message box.
func TestNoticeLeavesTheNewestMessage(t *testing.T) {
	r := openTalk(t, 1, 393, 852)
	r.a.Toast("Saved.")
	r.settle()
	at, ok := r.Find("Saved.")
	last, seen := r.Find(lineOf(1))
	field, writing := r.AccessNamed("Message reader")
	if !ok || !seen || !writing || at.Y < last.Y+last.H+8 || at.Y+at.H+8 > field.Bounds.Y {
		t.Fatalf("The last message is at %v, the notice at %v and the message box at %v", last, at, field.Bounds)
	}
	full := openTalk(t, 100, 393, 852)
	full.a.Toast("Saved.")
	full.settle()
	if at, ok := full.Find("Saved."); !ok || at.Y > 200 {
		t.Fatalf("The notice is at %v over a full conversation", at)
	}
}

func TestOlderMessagesWaitForTheForeground(t *testing.T) {
	r := openTalk(t, 250, 393, 852)
	c := r.talk()
	r.b.set(func(m *Machine) { m.Status.State = dc.TransportDown })
	r.a.Redraw()
	r.settle()
	r.scroll(-100000)
	r.a.SetAway(true)
	r.settle()
	r.b.set(func(m *Machine) { m.Status.State = dc.TransportUp })
	r.a.Redraw()
	r.settle()
	close(r.b.older)
	if c.busy {
		t.Error("The app requested older messages while it was away.")
	}
	r.a.SetAway(false)
	r.until("older messages on return", func() bool { return len(c.conv.Entries) > appui.TranscriptPage })
}
