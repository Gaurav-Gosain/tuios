package phone

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Gaurav-Gosain/mygo/ui"
	"github.com/Gaurav-Gosain/tuios/internal/appui"
	dc "github.com/Gaurav-Gosain/tuios/internal/daemonclient"
	"github.com/Gaurav-Gosain/tuios/internal/transcriptview"
)

func TestCommentMessage(t *testing.T) {
	notes := []replyComment{{"The **map**\r\n\r\nis ready.", "Wait."}, {"At noon.", "Use local time."}}
	const want = "> The **map**\n> \n> is ready.\n\nWait.\n\n> At noon.\n\nUse local time."
	if got := commentMessage(notes, ""); got != want {
		t.Fatalf("comments alone: %q", got)
	}
	if got := commentMessage(notes, "Thanks."); got != want+"\n\nThanks." {
		t.Fatalf("with text: %q", got)
	}
}

func TestCommentSelection(t *testing.T) {
	r := safeApp(t, 390, 844)
	d := r.openReader(t)
	*d = "Also check this."
	frames(r.tt)
	rect, ok := r.tt.Find(lineOf(2))
	if !ok {
		t.Fatal("missing line")
	}
	x, y := rect.X+12, rect.Y+rect.H/2
	r.tt.FingerDown(x, y)
	r.pass(610 * time.Millisecond)
	r.tt.FingerUp(x, y)
	frames(r.tt)
	click(t, r.tt, "Comment")
	if !r.tt.HasText("Line") {
		t.Fatalf("wrong quote: %q", r.tt.Texts())
	}
	r.tt.Type("Keep this")
	frames(r.tt)
	click(t, r.tt, "Save")
	if *d != "Also check this." {
		t.Fatalf("draft changed to %q", *d)
	}
	click(t, r.tt, "Edit comment 1")
	r.tt.Type(" line")
	frames(r.tt)
	click(t, r.tt, "Save")
	click(t, r.tt, "Send")
	until(t, r.tt, "queued message", r.b.read(func() bool { return r.b.sends == 1 }))
	r.b.mu.Lock()
	defer r.b.mu.Unlock()
	if got := r.b.queued[0]; got != "> Line\n\nKeep this line\n\nAlso check this." {
		t.Fatalf("sent %q", got)
	}
}

func TestCommentTouchHandlesAndCopy(t *testing.T) {
	r := safeApp(t, 390, 844)
	r.openReader(t)
	var copied string
	r.a.Hooks.Copy = func(text string) { copied = text }
	rect, _ := r.tt.Find(lineOf(2))
	x, y := rect.X+12, rect.Y+rect.H/2
	r.tt.FingerDown(x, y)
	r.pass(610 * time.Millisecond)
	r.tt.FingerUp(x, y)
	frames(r.tt)
	end, ok := r.tt.Find("Selection end")
	if !ok {
		t.Fatalf("missing handle: %q", r.tt.Texts())
	}
	x, y = end.X+22, end.Y+22
	r.tt.FingerDown(x, y)
	r.tt.FingerMove(x+90, y)
	r.tt.FingerUp(x+90, y)
	frames(r.tt)
	click(t, r.tt, "Copy")
	if copied != lineOf(2) || r.a.comment != nil || r.tt.HasText("Comment") {
		t.Fatalf("copied %q, screen %q", copied, r.tt.Texts())
	}
}

func TestCommentsRestartAndSend(t *testing.T) {
	r := safeApp(t, 390, 844)
	r.openReader(t)
	one := *r.a.top()
	two := one
	two.Session = "other"
	notes := []replyComment{{"One.", "First"}, {"Two.", "Second"}, {"Three.", "Third"}}
	if !r.a.saveComments(one, notes) || !r.a.saveComments(two, notes[:1]) {
		t.Fatal("store failed")
	}
	r.start()
	r.openReader(t)
	click(t, r.tt, "Remove comment 2")
	r.start()
	d := r.openReader(t)
	if !slices.Equal(r.a.mediaFor(one).comments, []replyComment{notes[0], notes[2]}) || !slices.Equal(r.a.mediaFor(two).comments, notes[:1]) {
		t.Fatal("restart mixed or lost comments")
	}
	r.disk.mu.Lock()
	r.disk.full = true
	r.disk.mu.Unlock()
	click(t, r.tt, "Send")
	if len(r.a.mediaFor(one).comments) != 2 || len(r.a.out.all()) != 0 {
		t.Fatal("failed send lost the chips")
	}
	r.disk.mu.Lock()
	r.disk.full = false
	r.disk.mu.Unlock()
	r.b.mu.Lock()
	r.b.dropAck = true
	r.b.err = &dc.VerbCallError{Code: "queue_full"}
	r.b.mu.Unlock()
	r.write(t, d, "Try again")
	until(t, r.tt, "refusal", func() bool {
		return *d == "Try again" && len(r.a.mediaFor(one).comments) == 2 && r.tt.HasText("Not sent. Too many messages wait for this agent.")
	})
	*d = ""
	frames(r.tt)
	click(t, r.tt, "Send")
	until(t, r.tt, "confirmation", func() bool { return len(r.a.out.all()) == 0 && len(r.a.mediaFor(one).comments) == 0 })
	r.start()
	if len(r.a.mediaFor(one).comments) != 0 || len(r.a.mediaFor(two).comments) != 1 {
		t.Fatal("sent chips returned or other chips disappeared")
	}
	r.b.mu.Lock()
	defer r.b.mu.Unlock()
	if want := "> One.\n\nFirst\n\n> Three.\n\nThird"; len(r.b.queued) != 2 || r.b.queued[0] != want+"\n\nTry again" || r.b.queued[1] != want {
		t.Fatalf("queued %q", r.b.queued)
	}
}

type delayedTalks struct {
	*safeBackend
	gates map[string]chan struct{}
}

func (b *delayedTalks) Transcript(_, _, win, after, before string) (appui.Page, error) {
	<-b.gates[win]
	return appui.Page{Entries: []appui.Entry{{ID: "1", Kind: "text", Role: "assistant", Text: "Saved " + win}, {ID: "2", Kind: "text", Role: "assistant", Text: "New " + win}}}, nil
}

func TestSavedTalkSwitch(t *testing.T) {
	r := safeApp(t, 390, 844)
	b := &delayedTalks{r.b, map[string]chan struct{}{"w1": make(chan struct{}), "w2": make(chan struct{})}}
	route := func(win string) Route {
		return Route{Kind: routeTalk, Machine: "devbox", Session: "web", Window: win, Title: win, Harness: "codex"}
	}
	for _, win := range []string{"w1", "w2"} {
		tr := &talk{r: route(win)}
		tr.conv.Take(appui.Page{Entries: []appui.Entry{{ID: "1", Kind: "text", Role: "assistant", Text: "Saved " + win}}})
		r.a.saveTalk(tr)
	}
	hooks := r.disk.hooks()
	keep := hooks.Keep
	firstFrame := true
	hooks.Keep = func(name string, data []byte) error {
		if name == keptTalks && firstFrame {
			t.Error("opening a saved conversation waited for a disk write")
		}
		return keep(name, data)
	}
	a := New(b, hooks, Settings{})
	a.SetTab(TabAgents)
	a.Open(route("w1"), true)
	// Tester.Frame drains subsequent redraws too. Observe the first build.
	tt := ui.NewTester(func(c *ui.Context) {
		a.View(c)
		firstFrame = false
	}, 390, 844)
	check := func(want, wrong string) {
		t.Helper()
		tt.Frame()
		if !tt.HasText("Saved "+want) || tt.HasText("Saved "+wrong) || tt.HasText("New "+wrong) {
			t.Fatalf("wrong conversation: %q", tt.Texts())
		}
	}
	check("w1", "w2")
	if !tt.HasText("Connecting · devbox") {
		t.Fatalf("header: %q", tt.Texts())
	}
	a.Open(route("w2"), true)
	check("w2", "w1")
	before, _ := tt.Find("Saved w2")
	close(b.gates["w1"])
	for range 500 {
		check("w2", "w1")
		if !a.talks[route("w1").key()].busy {
			break
		}
		time.Sleep(time.Millisecond)
	}
	if a.talks[route("w1").key()].busy {
		t.Fatal("first read never finished")
	}
	close(b.gates["w2"])
	until(t, tt, "live conversation", func() bool { return tt.HasText("New w2") })
	wantAt(t, tt, "refresh moved the saved line", "Saved w2", before.Y)
	check("w2", "w1")
	if tt.HasText("Connecting · devbox") {
		t.Fatal("still connecting")
	}
}

func TestSavedTalkLimitsAndRemoval(t *testing.T) {
	r := safeApp(t, 390, 844)
	store := func(machine, win, text string) {
		tr := &talk{r: Route{Machine: machine, Session: "web", Window: win}}
		tr.conv.Take(appui.Page{Entries: []appui.Entry{
			{ID: "1", Role: "assistant", Kind: "text", Text: text, Target: "private"},
			{ID: "2", Role: "tool", Kind: "tool_result", Text: "private"},
			{ID: "3", Role: "user", Kind: "text", Text: "private", Image: &transcriptview.Image{}},
		}})
		r.a.saveTalk(tr)
	}
	for i := range 22 {
		store("devbox", itoa(i), "small")
	}
	if len(r.a.savedTalks) != 20 || r.a.savedTalks[19].Window != "2" {
		t.Fatal("wrong eviction order")
	}
	for i := range 4 {
		store("devbox", itoa(i), strings.Repeat("<&>", 36000))
	}
	store("other", "3", "keep this")
	data := r.disk.files[keptTalks]
	var saved []savedTalk
	if len(data) > 2_000_000 || json.Unmarshal(data, &saved) != nil || strings.Contains(string(data), "private") || len(saved) != 20 {
		t.Fatalf("invalid cache: %d bytes", len(data))
	}
	r.a.snap = Snapshot{Machines: []Machine{{Name: "other"}}}
	r.a.syncTalks()
	if strings.Contains(string(r.disk.files[keptTalks]), "devbox") || len(r.a.savedTalks) != 1 || r.a.savedTalks[0].Machine != "other" {
		t.Fatal("unpaired machine survived or wrong conversation deleted")
	}
}
