package session

import (
	"fmt"
	"math/rand/v2"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/Gaurav-Gosain/tuios/internal/harness"
	"github.com/Gaurav-Gosain/tuios/internal/transcriptview"
)

type editsTranscript struct {
	t       *testing.T
	path    string
	n       int
	pending []string
	half    string
}

func (e *editsTranscript) append(s string) {
	e.t.Helper()
	f, err := os.OpenFile(e.path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		e.t.Fatal(err)
	}
	if _, err := f.WriteString(s); err != nil {
		e.t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		e.t.Fatal(err)
	}
}

func (e *editsTranscript) record(kind, content, more string) string {
	e.n++
	return fmt.Sprintf(`{"type":%q,"uuid":"u%d","timestamp":"2026-12-01T%02d:%02d:%02d.000Z","message":{"id":"m%d","role":%q,"content":[%s]}%s}`+"\n",
		kind, e.n, 1+e.n/3600, e.n/60%60, e.n%60, e.n, kind, content, more)
}

func (e *editsTranscript) call(tool, input string) string {
	id := fmt.Sprintf("t%d", e.n)
	e.pending = append(e.pending, id)
	return e.record("assistant", fmt.Sprintf(`{"type":"tool_use","id":%q,"name":%q,"input":%s}`, id, tool, input), "")
}

func (e *editsTranscript) result(i int) string {
	id := e.pending[i]
	e.pending = slices.Delete(e.pending, i, i+1)
	return e.record("user", fmt.Sprintf(`{"type":"tool_result","tool_use_id":%q,"content":"ok"}`, id),
		fmt.Sprintf(`,"toolUseResult":{"filePath":"/w/f%s.go","structuredPatch":[{"oldStart":1,"oldLines":1,"newStart":1,"newLines":2,"lines":[" same","+from %s"]}]}`, id, id))
}

func (e *editsTranscript) next(r *rand.Rand) string {
	file := fmt.Sprintf("/w/ft%d.go", e.n)
	switch k := r.IntN(10); {
	case k < 4 && len(e.pending) > 0:
		return e.result(r.IntN(len(e.pending)))
	case k < 5:
		return e.call("Write", fmt.Sprintf(`{"file_path":%q,"content":"same\nfrom %d"}`, file, e.n))
	case k < 6:
		return e.call("Edit", fmt.Sprintf(`{"file_path":%q,"old_string":"a","new_string":"b%d"}`, file, e.n))
	case k < 7:
		return e.call("Bash", `{"command":"make"}`)
	case k < 8:
		return e.call("Read", fmt.Sprintf(`{"file_path":%q}`, file))
	}
	return e.record("assistant", `{"type":"text","text":"words"}`, "")
}

func editsSince(edits []reviewEdit, from int64) []reviewEdit {
	var out []reviewEdit
	for _, e := range edits {
		if e.at >= from {
			out = append(out, e)
		}
	}
	slices.SortStableFunc(out, func(a, b reviewEdit) int { return int(a.at - b.at) })
	return out
}

// TestReviewEditsGrowLikeAFullRead: what the daemon keeps while a transcript
// grows is what a read of the whole file finds, with calls that wait for their
// results, results in another order, half written lines, and a new file at the
// same path.
func TestReviewEditsGrowLikeAFullRead(t *testing.T) {
	d, sess := newTestDaemonSession(t)
	t.Cleanup(func() { _ = d.transcriptWatcher.Close() })
	r := rand.New(rand.NewPCG(1, 2))
	tr := &editsTranscript{t: t, path: filepath.Join(t.TempDir(), "t.jsonl")}
	tr.append(tr.next(r))
	if err := sess.JoinAgentTranscript("pane", "claude-code", tr.path, true); err != nil {
		t.Fatal(err)
	}
	opts := transcriptview.Options{Limit: transcriptview.MaxLimit, Format: harness.ReaderJSONL}
	var grown, most int
	for step := range 600 {
		if tr.half != "" {
			tr.append(tr.half)
			tr.half = ""
		}
		for range r.IntN(4) {
			tr.append(tr.next(r))
		}
		if r.IntN(5) == 0 {
			line := tr.next(r)
			at := 1 + r.IntN(len(line)-1)
			tr.append(line[:at])
			tr.half = line[at:]
		}
		if step%200 == 199 {
			if err := os.Remove(tr.path); err != nil {
				t.Fatal(err)
			}
			tr.pending, tr.half = nil, ""
			for range 5 {
				tr.append(tr.next(r))
			}
		}
		var from int64
		if r.IntN(2) == 0 {
			from = 1796086800000 + r.Int64N(int64(tr.n+1))*1000
		}
		before := d.reviewEditCache.files[tr.path]
		got, ok := d.editsOf(sess, "pane", from)
		if !ok {
			t.Fatal("the pane has no transcript")
		}
		if before.next != "" && before.settled > 0 && len(got) > before.settled && reflect.DeepEqual(got[:before.settled], before.edits[:before.settled]) {
			grown++
		}
		full, err := readReviewEdits(tr.path, opts, 0)
		if err != nil {
			t.Fatal(err)
		}
		want := editsSince(full.edits, from)
		most = max(most, len(want))
		if got := editsSince(got, from); len(got) != len(want) || len(want) > 0 && !reflect.DeepEqual(got, want) {
			t.Fatalf("step %d from %d: %d edits, a full read has %d\n%+v\n%+v", step, from, len(got), len(want), got, want)
		}
	}
	if grown < 100 || most < 50 {
		t.Fatalf("the test grew %d times to %d edits, which proves little", grown, most)
	}
}

// TestReviewEditsReadATranscriptOnce: a question about the time before the
// transcript began does not read it again, and new records cost only
// themselves, also when they fill more than one page.
func TestReviewEditsReadATranscriptOnce(t *testing.T) {
	d, sess := newTestDaemonSession(t)
	t.Cleanup(func() { _ = d.transcriptWatcher.Close() })
	tr := &editsTranscript{t: t, path: filepath.Join(t.TempDir(), "t.jsonl")}
	var b strings.Builder
	add := func(n int) {
		for range n {
			b.WriteString(tr.call("Edit", fmt.Sprintf(`{"file_path":"/w/ft%d.go","old_string":"a","new_string":%q}`, tr.n, strings.Repeat("line\n", 50))))
			b.WriteString(tr.result(0))
		}
		tr.append(b.String())
		b.Reset()
	}
	add(1200)
	if err := sess.JoinAgentTranscript("pane", "claude-code", tr.path, true); err != nil {
		t.Fatal(err)
	}
	cost := func(from int64, want int) uint64 {
		t.Helper()
		var before, after runtime.MemStats
		runtime.ReadMemStats(&before)
		edits, ok := d.editsOf(sess, "pane", from)
		runtime.ReadMemStats(&after)
		if !ok || len(edits) != want {
			t.Fatalf("%d edits, %v, want %d", len(edits), ok, want)
		}
		return after.TotalAlloc - before.TotalAlloc
	}
	first := cost(0, 1200)
	if again := cost(0, 1200); again > first/100 {
		t.Fatalf("a second question took %d bytes of memory, the first %d", again, first)
	}
	add(1)
	if grown := cost(0, 1201); grown > first/20 {
		t.Fatalf("one new edit took %d bytes of memory, the first read %d", grown, first)
	}
	add(800)
	cost(0, 2001)
}

// TestReviewEditsGrowInACodexRollout: a Codex patch of two files is one edit
// until its result comes, and two after that.
func TestReviewEditsGrowInACodexRollout(t *testing.T) {
	d, sess := newTestDaemonSession(t)
	t.Cleanup(func() { _ = d.transcriptWatcher.Close() })
	tr := &editsTranscript{t: t, path: filepath.Join(t.TempDir(), "rollout.jsonl")}
	tr.append(`{"timestamp":"2026-12-01T01:00:00.000Z","type":"session_meta","payload":{"id":"s","cwd":"/w"}}` + "\n")
	if err := sess.JoinAgentTranscriptAs("pane", "codex", transcriptview.FormatCodex, tr.path, true); err != nil {
		t.Fatal(err)
	}
	opts := transcriptview.Options{Limit: transcriptview.MaxLimit, Format: transcriptview.FormatCodex}
	for i := range 300 {
		at := fmt.Sprintf("2026-12-01T01:%02d:%02d.000Z", i/60, i%60)
		tr.append(fmt.Sprintf(`{"timestamp":%q,"type":"response_item","payload":{"type":"custom_tool_call","call_id":"c%d","name":"apply_patch","input":"*** Begin Patch\n*** Update File: a.go\n@@\n-old\n+new %d\n*** Add File: b%d.go\n+two %d\n*** End Patch\n"}}`+"\n", at, i, i, i, i))
		if i >= 3 {
			tr.append(fmt.Sprintf(`{"timestamp":%q,"type":"response_item","payload":{"type":"custom_tool_call_output","call_id":"c%d","output":"ok"}}`+"\n", at, i-3))
		}
		got, ok := d.editsOf(sess, "pane", 0)
		full, err := readReviewEdits(tr.path, opts, 0)
		if err != nil || !ok {
			t.Fatal(ok, err)
		}
		if !reflect.DeepEqual(got, full.edits) {
			t.Fatalf("after %d patches there are %d edits, a full read has %d", i+1, len(got), len(full.edits))
		}
	}
	if d.reviewEditCache.files[tr.path].settled != 2*297 {
		t.Fatalf("%d edits are settled, want %d", d.reviewEditCache.files[tr.path].settled, 2*297)
	}
}
