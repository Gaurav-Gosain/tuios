package phone

import (
	"context"
	"slices"
	"testing"
	"time"

	"github.com/Gaurav-Gosain/tuios/cmd/tuios-mobile/voiceui"
	"github.com/Gaurav-Gosain/tuios/internal/appui"
	dc "github.com/Gaurav-Gosain/tuios/internal/daemonclient"
	"github.com/Gaurav-Gosain/tuios/internal/transcriptview"
	"github.com/Gaurav-Gosain/tuios/voice"
)

func TestDictationReview(t *testing.T) {
	loaded := make(chan struct{})
	h := Hooks{Dictate: func() (string, error) { t.Error("Unexpected device speech"); return "", nil }, Speech: &Speech{
		ProjectNames: func(machine, dir string) []string { close(loaded); return []string{"main.go"} },
		Open:         func(string) (voice.Stream, error) { return testSpeech{}, nil },
		Listen: func(ctx context.Context, _ voice.Stream, update func(voiceui.Frame)) (voice.Text, error) {
			<-loaded
			update(voiceui.Frame{Stage: voiceui.Listening})
			<-ctx.Done()
			return voice.Text{Settled: "OpenMain.go and check the go routine."}, nil
		},
	}}
	r := newTalk(t, 1, 1024, 844, h)
	r.a.setSettings(func(s *Settings) { s.VoicePack = true; s.SendVoice = true })
	r.a.start(TabHome, readerAt)
	r.until("conversation", func() bool { return r.HasText(lineOf(1)) })
	d := r.a.draft(talkDraft + readerAt.key())
	d.Set("Please help.")
	r.settle()
	box, ok := r.Find("Speak")
	if !ok {
		t.Fatal("No microphone")
	}
	r.FingerDown(box.Center())
	r.until("listening", func() bool {
		run := r.a.speech.active
		return run != nil && run.value.Peek().Stage == voiceui.Listening
	})
	r.Advance(450 * time.Millisecond)
	r.FingerUp(box.Center())
	r.until("review", func() bool { return r.a.speech.reviewOpen.Peek() })
	r.settle()
	if d.Peek() != "Please help. Open main.go and check the goroutine." {
		t.Fatal(d.Peek())
	}
	r.tap("Open main.go · Restore “OpenMain.go”")
	r.settle()
	if d.Peek() != "Please help. OpenMain.go and check the goroutine." {
		t.Fatal(d.Peek())
	}
	r.tap("goroutine · Restore “go routine”")
	r.settle()
	if d.Peek() != "Please help. OpenMain.go and check the go routine." {
		t.Fatal(d.Peek())
	}
	r.tap("Done")
	r.settle()
	if r.a.speech.reviewOpen.Peek() || d.Peek() == "" {
		t.Fatal("The draft must stay open for editing.")
	}
}

func TestDictationNames(t *testing.T) {
	r := Route{Machine: "one", Session: "project", Window: "w"}
	a := App{snap: Snapshot{Machines: []Machine{
		{Name: "two", State: appui.State{Agents: []dc.Agent{{Name: "elsewhere"}}}},
		{Name: "one", State: appui.State{Agents: []dc.Agent{{Name: "editor", Window: "w", Session: "project", Cwd: "/repo"}}, Sessions: []dc.SessionRow{{Name: "build-team"}}}},
	}}}
	diff := &transcriptview.Diff{File: "cmd/server.go", Hunks: []transcriptview.Hunk{{Lines: []transcriptview.DiffLine{
		{Op: "+", Text: "func LoadServer(userID int) {"},
		{Op: "-", Text: "func OldServer() {"},
	}}}}
	names, dir := a.localNames(&talk{r: r, conv: appui.Conversation{Entries: []appui.Entry{{Diff: diff}}}})
	for _, want := range []string{"project", "editor", "build-team", "server.go", "LoadServer", "userID"} {
		if !slices.Contains(names, want) {
			t.Errorf("missing %s in %v", want, names)
		}
	}
	if dir != "/repo" || slices.Contains(names, "elsewhere") || slices.Contains(names, "OldServer") {
		t.Errorf("unexpected scope %q %v", dir, names)
	}
}
