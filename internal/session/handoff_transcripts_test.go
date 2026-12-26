package session

import (
	"reflect"
	"testing"

	"github.com/Gaurav-Gosain/tuios/internal/procinfo"
)

// TestAnUpgradeKeepsTheTranscriptOfAPane: a harness names the file of its
// conversation in a report, and names it once. After an upgrade the pane has
// the same file, the conversations before it, and the state in the file is
// followed as it grows.
func TestAnUpgradeKeepsTheTranscriptOfAPane(t *testing.T) {
	d, _ := startTestDaemon(t)
	before := makeSessionWithWindow(t, d, "before")
	win := before.GetState().Windows[0].ID
	dir := t.TempDir()
	old := writeTranscript(t, dir, "old.jsonl", assistantRec(t, "end_turn", "/p", "2.1.222"))
	path := writeTranscript(t, dir, "new.jsonl", assistantRec(t, "tool_use", "/p", "2.1.222"))
	owner := harnessProc{pid: 4242, start: 7, exe: procinfo.FileID{Dev: 1, Ino: 2}, timed: true}
	leaf := ""
	for _, p := range []string{old, path} {
		if err := before.joinTranscriptFile(win, "claude-code", "", p, true, &leaf, owner); err != nil {
			t.Fatal(err)
		}
	}
	rec := before.handoffRecord()
	var in handoffSession
	roundTripJSON(t, rec, &in)

	after := makeSessionWithWindow(t, d, "after")
	watch := newFakeWatch()
	after.SetTranscriptWatcher(watch)
	after.adoptState(in.State, in)
	joined, past := after.transcripts.handoffState()
	if !reflect.DeepEqual(joined, rec.Transcripts) || !reflect.DeepEqual(past, rec.PastTranscripts) || len(joined) != 1 || len(past[win]) != 1 {
		t.Errorf("the pane has %+v and before it %+v, want %+v and %+v", joined, past, rec.Transcripts, rec.PastTranscripts)
	}
	d.followRestoredTranscripts()
	appendLine(t, path, assistantRec(t, "end_turn", "/p", "2.1.222"))
	watch.fire(path)
	waitFor(t, "the transcript is followed after the upgrade", func() bool {
		return after.GetState().Windows[0].AgentState == AgentStateDone
	})
}
