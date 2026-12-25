package phone

import (
	"encoding/json"
	"strings"
	"sync"
	"testing"

	"github.com/Gaurav-Gosain/tuios/internal/appui"
	"github.com/Gaurav-Gosain/tuios/internal/transcriptview"
)

// keptFiles are the files of the app on the device.
type keptFiles struct {
	mu    sync.Mutex
	files map[string][]byte
}

func (k *keptFiles) hooks() Hooks {
	k.files = map[string][]byte{}
	return Hooks{Keep: func(name string, data []byte) error {
		k.mu.Lock()
		defer k.mu.Unlock()
		k.files[name] = data
		return nil
	}, Kept: k.get}
}

func (k *keptFiles) get(name string) []byte {
	k.mu.Lock()
	defer k.mu.Unlock()
	return k.files[name]
}

// TestSavedTalkShowsAtOnce: a conversation that the device kept shows before
// its machine answers, and the answer takes its place without a gap.
func TestSavedTalkShowsAtOnce(t *testing.T) {
	disk := &keptFiles{}
	h := disk.hooks()
	first := newTalk(t, 3, 393, 852, h)
	first.a.start(TabHome, readerAt)
	first.until("the conversation", func() bool { return first.HasText(lineOf(3)) })
	first.until("the file", func() bool { return strings.Contains(string(disk.get(keptTalks)), lineOf(3)) })

	gate := make(chan struct{})
	r := newTalk(t, 5, 393, 852, h)
	r.a.B = &slowTalks{r.b, gate}
	r.a.start(TabHome, readerAt)
	r.settle()
	_, waits := r.AccessNamed("Loading the conversation")
	if !r.HasText(lineOf(3)) || r.HasText(lineOf(5)) || waits {
		t.Fatalf("the kept conversation does not show: %q", r.Texts())
	}
	close(gate)
	r.until("the new lines", func() bool { return r.HasText(lineOf(5)) })
	r.wantAll(5)
}

type slowTalks struct {
	*talkBack
	gate chan struct{}
}

func (b *slowTalks) Transcript(m, s, w, after, before string) (appui.Page, error) {
	<-b.gate
	return b.talkBack.Transcript(m, s, w, after, before)
}

// TestDraftsStayAfterARestart: a text that the person did not send is in the box
// again after the app starts again.
func TestDraftsStayAfterARestart(t *testing.T) {
	disk := &keptFiles{}
	h := disk.hooks()
	r := newTalk(t, 3, 393, 852, h)
	r.a.start(TabHome, readerAt)
	r.until("the conversation", func() bool { return r.HasText(lineOf(3)) })
	if err := r.Focus("Message reader"); err != nil {
		t.Fatal(err)
	}
	r.Type("not yet")
	r.settle()
	r.settle()
	again := newTalk(t, 3, 393, 852, h)
	again.a.start(TabHome, readerAt)
	again.until("the draft", func() bool { return again.a.draft(talkDraft+readerAt.key()).Peek() == "not yet" })
}

// TestSavedTalkLimitsAndRemoval: the device keeps the last 20 conversations in
// at most 2 MB, with nothing but the words of the person and the agent, and
// none of a machine that is not paired.
func TestSavedTalkLimitsAndRemoval(t *testing.T) {
	disk := &keptFiles{}
	a := New(&talkBack{}, disk.hooks(), Settings{})
	store := func(machine, win, text string) {
		a.talkUses++
		tr := &talk{r: Route{Machine: machine, Session: "web", Window: win}, used: a.talkUses}
		tr.conv.Take(appui.Page{Entries: []appui.Entry{
			{ID: "1", Role: "assistant", Kind: "text", Text: text, Target: "private"},
			{ID: "2", Role: "tool", Kind: "tool_result", Text: "private"},
			{ID: "3", Role: "user", Kind: "text", Text: "private", Image: &transcriptview.Image{}},
		}})
		a.saveTalk(tr)
	}
	for i := range 22 {
		store("devbox", itoa(i), "small")
	}
	if len(a.savedTalks) != maxSavedTalks || a.savedTalks[maxSavedTalks-1].Window != "2" {
		t.Fatal("wrong eviction order")
	}
	for i := range 4 {
		store("devbox", itoa(i), strings.Repeat("<&>", 36000))
	}
	store("other", "3", "keep this")
	data := disk.get(keptTalks)
	var saved []savedTalk
	if len(data) > maxSavedBytes || json.Unmarshal(data, &saved) != nil || strings.Contains(string(data), "private") || len(saved) != maxSavedTalks {
		t.Fatalf("the file has %d bytes and %d conversations", len(data), len(saved))
	}
	a.snap = Snapshot{Machines: []Machine{{Name: "other"}}}
	a.syncTalks()
	if strings.Contains(string(disk.get(keptTalks)), "devbox") || len(a.savedTalks) != 1 || a.savedTalks[0].Machine != "other" {
		t.Fatal("the app keeps the words of a machine that is not paired, or it deleted the wrong ones")
	}
}
