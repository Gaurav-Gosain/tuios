//go:build mygo0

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

type talkBackend struct {
	artBackend
	mu      sync.Mutex
	machine Machine
	entries []appui.Entry
	refuse  error
	noSend  error
	reads   int
	older   chan struct{}
}

func (b *talkBackend) Snapshot() Snapshot {
	b.mu.Lock()
	defer b.mu.Unlock()
	return Snapshot{Machines: []Machine{b.machine}}
}

func (b *talkBackend) OpenPane(string, string, string, func()) Pane {
	return artPane{termview.New(40, 12, termview.Palette{}, nil)}
}

func (b *talkBackend) Queue(string, dc.QueuedPrompt) (string, error) { return "", b.noSend }

func (b *talkBackend) Transcript(_, _, window, after, before string) (appui.Page, error) {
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

func (b *talkBackend) grow(n int) {
	b.mu.Lock()
	defer b.mu.Unlock()
	for range n {
		i := len(b.entries) + 1
		b.entries = append(b.entries, appui.Entry{ID: strconv.Itoa(i), Role: "assistant", Kind: "text", Text: lineOf(i)})
	}
}

func (b *talkBackend) set(fn func(m *Machine)) {
	b.mu.Lock()
	defer b.mu.Unlock()
	fn(&b.machine)
}

func (b *talkBackend) mark(n uint64) {
	b.set(func(m *Machine) { m.State.Grown = map[string]uint64{"w1": n} })
}

func talkApp(t *testing.T, entries, w, h int) (*talkBackend, *App, *ui.Tester) {
	t.Helper()
	now := time.Date(2026, 12, 6, 9, 41, 0, 0, time.UTC)
	ago := func(d time.Duration) int64 { return now.Add(-d).UnixNano() }
	b := &talkBackend{older: make(chan struct{}), machine: Machine{Name: "devbox", Status: dc.TransportStatus{State: dc.TransportUp}, State: appui.State{
		Up: true, Opened: 1,
		Agents: []dc.Agent{
			{Window: "w1", Session: "web", Name: "reader", Harness: "claude-code", State: dc.AgentIdle, StateAt: ago(2 * time.Hour)},
			{Window: "w2", Session: "web", Name: "finisher", Harness: "claude-code", State: "done", FinishedUnread: true, StateAt: ago(time.Hour)},
			{Window: "w3", Session: "api", Name: "worker", Harness: "codex", State: dc.AgentWorking, StateAt: ago(time.Minute), Message: "Editing queue.go"},
			{Window: "w4", Session: "api", Name: "asker", Harness: "codex", State: dc.AgentNeedsInput, StateAt: ago(3 * time.Minute)},
		},
		Items: []dc.AttentionItem{{ID: "q", Kind: dc.AttentionQuestion, Session: "api", Window: "w4", Name: "asker", Summary: "Keep the old name?"}},
	}}}
	b.grow(entries)
	a := New(b, Hooks{}, Settings{})
	a.Now = func() time.Time { return now }
	a.SetTab(TabAgents)
	tt := ui.NewTesterWith(a.View, w, h, ui.TesterOptions{Dark: true, Now: now})
	frames(tt)
	return b, a, tt
}

func until(t *testing.T, tt *ui.Tester, what string, ok func() bool) {
	t.Helper()
	for end := time.Now().Add(10 * time.Second); !ok(); tt.Frame() {
		if time.Now().After(end) {
			t.Fatalf("%s: %q", what, tt.Texts())
		}
		time.Sleep(time.Millisecond)
	}
}

func click(t *testing.T, tt *ui.Tester, name string) {
	t.Helper()
	if err := tt.Click(name); err != nil {
		t.Fatalf("%v: %q", err, tt.Texts())
	}
	frames(tt)
}

func openReader(t *testing.T, b *talkBackend, tt *ui.Tester) {
	t.Helper()
	click(t, tt, "reader, Quiet")
	last := lineOf(len(b.entries))
	until(t, tt, "the conversation does not open at its last line", func() bool { return tt.HasText(last) })
	frames(tt)
}

func reader(a *App) *talk {
	return a.talkOf(Route{Machine: "devbox", Session: "web", Window: "w1"})
}

func wantAll(t *testing.T, a *App, n int) {
	t.Helper()
	got := reader(a).conv.Entries
	if len(got) != n {
		t.Fatalf("the app holds %d entries, want %d", len(got), n)
	}
	for i, e := range got {
		if e.ID != strconv.Itoa(i+1) {
			t.Fatalf("entry %d is %s: the conversation has a gap or a duplicate", i+1, e.ID)
		}
	}
}

func top(t *testing.T, tt *ui.Tester) (string, float32) {
	t.Helper()
	for _, s := range tt.Texts() {
		if r, ok := tt.Find(s); ok && strings.HasPrefix(s, "Line ") && r.Y > 150 {
			return s, r.Y
		}
	}
	t.Fatalf("no line shows: %q", tt.Texts())
	return "", 0
}

func wantAt(t *testing.T, tt *ui.Tester, what, text string, y float32) {
	t.Helper()
	r, ok := tt.Find(text)
	if !ok || r.Y < y-1 || r.Y > y+1 {
		t.Fatalf("%s: %q is at %v (shown %v), want %v", what, text, r.Y, ok, y)
	}
}

// TestAgentsByState: each known agent shows once, under the state that says
// whether it needs the person, with its task, session and machine.
func TestAgentsByState(t *testing.T) {
	_, _, tt := talkApp(t, 3, 393, 852)
	last := float32(0)
	for _, pair := range [][2]string{{"Needs you", "asker"}, {"Working", "worker"}, {"Done", "finisher"}, {"Quiet", "reader"}} {
		for _, s := range pair {
			r, ok := tt.Find(s)
			if !ok || r.Y <= last {
				t.Fatalf("%q is at %v (shown %v), want it below %v: %q", s, r.Y, ok, last, tt.Texts())
			}
			last = r.Y
		}
	}
	for _, s := range []string{"Keep the old name?", "Editing queue.go", "web · devbox"} {
		if !tt.HasText(s) {
			t.Errorf("the list does not show %q: %q", s, tt.Texts())
		}
	}
}

// TestConversationPagesBackward: scrolling up reads each older page once,
// and the line under the eyes stays where it is as a page lands.
func TestConversationPagesBackward(t *testing.T) {
	b, a, tt := talkApp(t, 450, 393, 852)
	openReader(t, b, tt)
	for step := 0; len(reader(a).conv.Entries) < 450; step++ {
		if step > 400 {
			t.Fatalf("%d entries after %d steps", len(reader(a).conv.Entries), step)
		}
		held := len(reader(a).conv.Entries)
		tt.Scroll(196, 400, 0, -300)
		text, y := top(t, tt)
		if first, _ := reader(a).list.Visible(); first <= talkNearTop {
			b.older <- struct{}{}
			until(t, tt, "no older page came", func() bool { return len(reader(a).conv.Entries) > held })
			frames(tt)
			wantAt(t, tt, "an older page moved the text", text, y)
		}
	}
	wantAll(t, a, 450)
	tt.Scroll(196, 400, 0, -100000)
	frames(tt)
	if !tt.HasText(lineOf(1)) {
		t.Fatalf("the first line does not show: %q", tt.Texts())
	}
	if b.reads != 5 {
		t.Errorf("%d reads for 450 entries, want 5", b.reads)
	}
}

// TestConversationFollowsLive: new entries show at the end, and a person
// who reads higher up keeps their place and sees how many came.
func TestConversationFollowsLive(t *testing.T) {
	b, a, tt := talkApp(t, 60, 393, 852)
	openReader(t, b, tt)
	b.grow(1)
	b.mark(10)
	until(t, tt, "the new line does not show", func() bool { return tt.HasText(lineOf(61)) })
	tt.Scroll(196, 400, 0, -900)
	frames(tt)
	text, y := top(t, tt)
	b.grow(3)
	b.mark(11)
	until(t, tt, "no word of the new lines", func() bool { return tt.HasText("3 new") })
	wantAt(t, tt, "new lines moved the text", text, y)
	click(t, tt, "Jump to the latest message")
	until(t, tt, "the button does not go to the end", func() bool { return tt.HasText(lineOf(64)) })
	wantAll(t, a, 64)
}

// TestReconnectReadsWhatWasMissed: events do not come again after a
// reconnect, so the open stream alone must make the app read on, for as
// many pages as it takes.
func TestReconnectReadsWhatWasMissed(t *testing.T) {
	b, a, tt := talkApp(t, 60, 393, 852)
	openReader(t, b, tt)
	b.set(func(m *Machine) { m.Status.State = dc.TransportDown })
	b.grow(250)
	until(t, tt, "the app does not say it is offline", func() bool { return tt.HasText("devbox is not connected. Messages you send wait here.") })
	if !tt.HasText(lineOf(60)) {
		t.Fatalf("the conversation is gone while offline: %q", tt.Texts())
	}
	b.set(func(m *Machine) { m.Status.State, m.State.Opened = dc.TransportUp, 20 })
	until(t, tt, "the missed lines do not show", func() bool { return tt.HasText(lineOf(310)) })
	wantAll(t, a, 310)
}

// TestTerminalAndBack: the terminal is one tap away, and the way back
// finds the same line at the same place and the draft as it was.
func TestTerminalAndBack(t *testing.T) {
	b, a, tt := talkApp(t, 90, 393, 852)
	openReader(t, b, tt)
	tt.Scroll(196, 400, 0, -1200)
	frames(tt)
	text, y := top(t, tt)
	key := Route{Machine: "devbox", Session: "web", Window: "w1"}.key()
	tt.ClickAt(150, 820)
	tt.Type("half a thought")
	frames(tt)
	click(t, tt, "Terminal")
	if r := a.top(); r == nil || r.Kind != routePane || tt.HasText(text) {
		t.Fatalf("a tap on Terminal does not show the pane: %+v", r)
	}
	if !a.Back() {
		t.Fatal("Back leaves the app")
	}
	frames(tt)
	wantAt(t, tt, "the way back lost the place", text, y)
	if got := *a.draft("thread-" + key); got != "half a thought" {
		t.Fatalf("the draft is %q", got)
	}
	click(t, tt, "Send")
	if got := *a.draft("thread-" + key); got != "" {
		t.Fatalf("Send leaves %q", got)
	}
}

// TestNoConversationSaysWhy: a refusal names the machine and the setting
// in words, takes away what was read before, and offers the terminal.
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
			b, a, tt := talkApp(t, 5, 393, 852)
			openReader(t, b, tt)
			b.mu.Lock()
			b.refuse = tc.err
			b.mu.Unlock()
			b.mark(30)
			for _, s := range tc.want {
				until(t, tt, "the screen does not say "+strconv.Quote(s), func() bool { return tt.HasText(s) })
			}
			for _, s := range []string{lineOf(5), "raw words"} {
				if tt.HasText(s) {
					t.Errorf("the screen still shows %q", s)
				}
			}
			click(t, tt, "Open terminal")
			if r := a.top(); r == nil || r.Kind != routePane {
				t.Fatalf("Open terminal shows %+v", r)
			}
			a.Back()
			b.mu.Lock()
			b.refuse = nil
			b.mu.Unlock()
			frames(tt)
			click(t, tt, "Try again")
			until(t, tt, "Try again does not read again", func() bool { return tt.HasText(lineOf(5)) })
		})
	}
}

// TestTabletShowsListAndConversation: the list and a conversation sit side
// by side, a tap changes only the conversation, and Back from the terminal
// shows it again.
func TestTabletShowsListAndConversation(t *testing.T) {
	b, a, tt := talkApp(t, 5, 1280, 800)
	until(t, tt, "no conversation shows beside the list", func() bool { return tt.HasText("The other agent.") })
	click(t, tt, "reader, Quiet")
	until(t, tt, "the tap does not show the conversation", func() bool { return tt.HasText(lineOf(5)) })
	if r, ok := tt.Find("asker"); !ok || r.X > 420 {
		t.Fatalf("the list is gone: %v %v", r, ok)
	}
	if r, _ := tt.Find(lineOf(5)); r.X < 420 {
		t.Fatalf("the conversation is at %v, over the list", r.X)
	}
	click(t, tt, "Terminal")
	if r := a.top(); r == nil || r.Kind != routePane {
		t.Fatalf("Terminal shows %+v", r)
	}
	click(t, tt, "Back")
	if !tt.HasText(lineOf(len(b.entries))) {
		t.Fatalf("Back does not show the conversation: %q", tt.Texts())
	}
}

// TestKeyboardLeavesTheEndInView: with the on-screen keyboard open the last
// line, the draft and Send are above it.
func TestKeyboardLeavesTheEndInView(t *testing.T) {
	b, _, tt := talkApp(t, 60, 393, 852)
	openReader(t, b, tt)
	tt.SetInsets(24, 0, 300, 0)
	frames(tt)
	send, ok := tt.Access("Send")
	if !ok || send.Bounds.Y+send.Bounds.H > 552 {
		t.Fatalf("Send is at %v (shown %v), the keyboard starts at 552", send.Bounds, ok)
	}
	if r, ok := tt.Find(lineOf(60)); !ok || r.Y+r.H > send.Bounds.Y {
		t.Fatalf("the last line is at %v (shown %v), Send at %v", r, ok, send.Bounds)
	}
}

// TestFailedSendKeepsTheWords: words that did not go out stay over the message
// box, and Edit brings them back into it.
func TestFailedSendKeepsTheWords(t *testing.T) {
	b, a, tt := talkApp(t, 5, 393, 852)
	b.noSend = errors.New("the link closed")
	openReader(t, b, tt)
	d := a.draft("thread-" + Route{Machine: "devbox", Session: "web", Window: "w1"}.key())
	*d = "keep me"
	frames(tt)
	click(t, tt, "Send")
	until(t, tt, "the message does not wait", func() bool { return tt.HasText("Not sent yet. The app tries again.") })
	click(t, tt, "Edit: keep me")
	if *d != "keep me" || len(a.out.all()) != 0 {
		t.Fatalf("the draft is %q and %d messages wait", *d, len(a.out.all()))
	}
}

// TestLatestNeverMovesTheLayout: the Latest button floats in one place over
// the messages. The list and the message box stay where they are as it comes
// and goes, and as the finger turns back down.
func TestLatestNeverMovesTheLayout(t *testing.T) {
	for name, tc := range map[string]struct {
		draft string
		w, h  int
	}{"phone": {"", 393, 852}, "tablet": {"", 1280, 752}, "a draft of three lines": {"one\ntwo\nthree", 393, 852}} {
		t.Run(name, func(t *testing.T) {
			b, a, tt := talkApp(t, 90, tc.w, tc.h)
			openReader(t, b, tt)
			tt.SetPreferences(ui.Preferences{ReduceMotion: true})
			tr := reader(a)
			*a.draft("thread-" + tr.r.key()) = tc.draft
			frames(tt)
			low := func() float32 {
				l, ok := tt.AccessByRole(ui.RoleList, "")
				if !ok {
					t.Fatal("no list")
				}
				return l.Bounds.Y + l.Bounds.H
			}
			x, end := float32(tc.w)*0.6, low()
			if tt.HasText("Latest") {
				t.Fatal("the button shows at the end")
			}
			tt.Scroll(x, 300, 0, -20)
			frames(tt)
			at := box(t, tt, "Jump to the latest message")
			if tr.reading.compact || low() != end {
				t.Fatalf("the button moved the end of the list from %v to %v", end, low())
			}
			tt.Scroll(x, 300, 0, -600)
			frames(tt)
			if got := box(t, tt, "Jump to the latest message"); !tr.reading.compact || got != at {
				t.Fatalf("on the way up the button went from %v to %v", at, got)
			}
			if tc.draft == "" && low() != end {
				t.Fatalf("on the way up the end of the list went from %v to %v", end, low())
			}
			tt.Scroll(x, 300, 0, 40)
			frames(tt)
			if got := box(t, tt, "Jump to the latest message"); tr.reading.compact || got != at || low() != end {
				t.Fatalf("on the way down the button went from %v to %v and the end of the list from %v to %v", at, got, end, low())
			}
			click(t, tt, "Jump to the latest message")
			until(t, tt, "last message missing", func() bool { return tt.HasText(lineOf(90)) })
			if low() != end || tt.HasText("Latest") {
				t.Fatalf("at the end the list ends at %v, was %v: %q", low(), end, tt.Texts())
			}
		})
	}
}

func TestAgentsKeepIdleAgentsAheadOfTerminals(t *testing.T) {
	r := safeApp(t, 390, 844)
	r.b.set(func(m *Machine) {
		m.State.Agents = append(m.State.Agents, dc.Agent{Session: "web", Window: "shell", Name: "console", State: "none", StateAt: r.now.UnixNano()}, dc.Agent{Session: "web", Window: "question", Name: "region", State: "none"})
		m.State.Items = []dc.AttentionItem{{Session: "web", Window: "question", Kind: dc.AttentionAsk, ID: "region"}}
	})
	frames(r.tt)
	l := BuildAgents(r.b.Snapshot().Machines, "", "")
	if len(l[appui.GroupNeeds]) != 1 || len(l[appui.GroupQuiet]) != 1 || len(l[groupTerminals]) != 1 || l[appui.GroupQuiet][0].Name() != "reader" {
		t.Fatal(l)
	}
	click(t, r.tt, "console, Terminals")
	if top := r.a.top(); top == nil || top.Kind != routePane || top.Window != "shell" || top.Machine != "devbox" {
		t.Fatal(top)
	}
}
