//go:build mygo0

package phone

import (
	"encoding/json"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Gaurav-Gosain/tuios/internal/review"
	"github.com/Gaurav-Gosain/tuios/internal/transcriptview"
)

type repo struct {
	mu    sync.Mutex
	files []review.File
	calls []string
	asked [][]string
}

func (r *repo) call(verb string, params map[string]any, out any) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.calls = append(r.calls, verb)
	paths, _ := params["paths"].([]string)
	r.asked = append(r.asked, paths)
	files := r.files
	if len(paths) > 0 {
		files = nil
		for _, f := range r.files {
			if f.Path == paths[0] {
				f.Hunks, f.Truncated = added(f.Path, 1, 3).Hunks, false
				files = append(files, f)
			}
		}
	}
	base := "main"
	if verb == "checkpoint-diff" {
		base = "checkpoint 3"
	}
	data, err := json.Marshal(map[string]any{"base": base, "files": files})
	if err != nil {
		return err
	}
	return json.Unmarshal(data, out)
}

func (r *repo) set(files ...review.File) {
	r.mu.Lock()
	r.files = files
	r.mu.Unlock()
}

func (r *repo) said(verb string) int {
	r.mu.Lock()
	defer r.mu.Unlock()
	n := 0
	for _, c := range r.calls {
		if c == verb {
			n++
		}
	}
	return n
}

func textOf(path string, n int) string {
	if n == 20 {
		return strings.Repeat("a long line that wraps ", 8) + path
	}
	return fmt.Sprintf("text %d of %s", n, path)
}

func added(path string, from, to int) review.File {
	f := review.File{Path: path, Status: "M", Added: to - from + 1}
	h := review.Hunk{Header: fmt.Sprintf("@@ -%d,0 +%d,%d @@", from, from, to-from+1), OldStart: from, NewStart: from, NewLines: to - from + 1}
	for n := from; n <= to; n++ {
		h.Lines = append(h.Lines, review.Line{Op: review.OpAdd, New: n, Text: textOf(path, n)})
	}
	f.Hunks = []review.Hunk{h}
	return f
}

func twelve() []review.File {
	var out []review.File
	for i := 1; i <= 12; i++ {
		out = append(out, added(fmt.Sprintf("pkg/file%02d.go", i), 1, 40))
	}
	return out
}

func reviewApp(t *testing.T, w, h int, files ...review.File) (*safeRig, *repo) {
	t.Helper()
	r := safeApp(t, w, h)
	g := &repo{files: files}
	r.b.changes = g.call
	return r, g
}

func (r *safeRig) openReview(t *testing.T, n int) {
	t.Helper()
	route := Route{Kind: routeReview, Machine: "devbox", Session: "web", Window: "w1", Title: "reader", Harness: "claude-code"}
	if n > 0 {
		route.Kind, route.N, route.Label = routeCheckpoint, n, "turn 4"
	}
	r.a.OpenAgent("devbox", "web", "w1")
	r.a.Open(route, false)
	until(t, r.tt, "the changes do not load", func() bool { return r.a.reviewOf(route).loaded && !r.a.reviewOf(route).busy })
	frames(r.tt)
}

func (r *safeRig) line(t *testing.T, path string, n int) string {
	t.Helper()
	name := fmt.Sprintf("Added line %d: %s", n, textOf(path, n))
	for range 80 {
		if b, ok := r.tt.Access(name); ok && b.Bounds.Y > 160 && b.Bounds.Y+b.Bounds.H < float32(r.h)-90 {
			return name
		}
		r.tt.Scroll(float32(r.w)-60, 300, 0, 40)
		r.tt.Frame()
	}
	t.Fatalf("line %d of %s does not show: %q", n, path, r.tt.Texts())
	return ""
}

func (r *safeRig) note(t *testing.T, path string, n int, text string) {
	t.Helper()
	click(t, r.tt, r.line(t, path, n))
	r.tt.Type(text)
	frames(r.tt)
	click(t, r.tt, "Save note")
}

func (r *safeRig) kept(t *testing.T) []reviewNote {
	t.Helper()
	var all map[string]reviewNotes
	r.disk.mu.Lock()
	defer r.disk.mu.Unlock()
	if data := r.disk.files[keptReviews]; data != nil {
		if err := json.Unmarshal(data, &all); err != nil {
			t.Fatal(err)
		}
	}
	var out []reviewNote
	for _, n := range all {
		out = append(out, n.Notes...)
	}
	return out
}

func (r *safeRig) arrived() []string {
	r.b.mu.Lock()
	defer r.b.mu.Unlock()
	return append([]string(nil), r.b.queued...)
}

// TestATabletReviewKeepsOneNote: a note on line 29 of file 12 names its file,
// side, line and text, stays when the person looks at file 1 and comes back,
// stays after a restart, and is not sent.
func TestATabletReviewKeepsOneNote(t *testing.T) {
	r, _ := reviewApp(t, 1280, 800, twelve()...)
	r.openReview(t, 4)
	click(t, r.tt, "pkg/file12.go")
	r.note(t, "pkg/file12.go", 29, "Give this a name.")
	check := func(when string) {
		t.Helper()
		got := r.kept(t)
		if len(got) != 1 {
			t.Fatalf("%s: %d notes, want 1", when, len(got))
		}
		n := got[0]
		if n.Path != "pkg/file12.go" || n.Side != review.SideNew || n.Line != 29 || n.Quote != textOf(n.Path, 29) || n.Text != "Give this a name." {
			t.Fatalf("%s: the note is %+v", when, n)
		}
	}
	check("after Save")
	click(t, r.tt, "pkg/file01.go")
	if r.tt.HasText("Give this a name.") {
		t.Fatal("file 1 shows the note of file 12")
	}
	click(t, r.tt, "pkg/file12.go")
	if !r.tt.HasText("Give this a name.") {
		t.Fatalf("the note is gone after a look at file 1: %q", r.tt.Texts())
	}
	r.start()
	r.openReview(t, 4)
	check("after a restart")
	click(t, r.tt, "pkg/file12.go")
	r.line(t, "pkg/file12.go", 30)
	if !r.tt.HasText("Give this a name.") || !r.tt.HasText("Send 1 note") {
		t.Fatalf("the note does not show after a restart: %q", r.tt.Texts())
	}
	if got := r.arrived(); len(got) != 0 {
		t.Fatalf("the app sent %q before the person pressed Send", got)
	}
}

// TestAPhoneReviewSendsTheNoteThatRemains: on a phone the person jumps to file
// 12, turns the phone on a line that wraps, deletes one of two notes and
// sends. The agent gets the other note once, and nothing is restored.
func TestAPhoneReviewSendsTheNoteThatRemains(t *testing.T) {
	r, g := reviewApp(t, 390, 844, twelve()...)
	r.openReview(t, 4)
	click(t, r.tt, "Jump to file. This is pkg/file01.go")
	for range 20 {
		if r.tt.Click("pkg/file12.go") == nil {
			break
		}
		r.tt.Scroll(200, 500, 0, 60)
		r.tt.Frame()
	}
	frames(r.tt)
	path := "pkg/file12.go"
	name := r.line(t, path, 20)
	v := r.a.reviewOf(*r.a.top()).view(path)
	first, _ := v.list.Visible()
	top := v.rows[first].reviewRowKey
	for _, size := range [][2]int{{844, 390}, {390, 844}} {
		r.tt.SetSize(size[0], size[1])
		frames(r.tt)
		if first, _ = v.list.Visible(); v.rows[first].reviewRowKey != top {
			t.Fatalf("at %v the top line is %+v, want %+v", size, v.rows[first].reviewRowKey, top)
		}
		numbers := 0
		for _, s := range r.tt.Texts() {
			if s == "20" {
				numbers++
			}
		}
		if _, ok := r.tt.Access(name); ok && numbers != 1 {
			t.Fatalf("at %v the line that wraps has %d numbers, want 1", size, numbers)
		}
	}
	r.note(t, path, 21, "Keep this one.")
	r.note(t, path, 24, "Drop this one.")
	r.line(t, path, 26)
	click(t, r.tt, "Delete")
	if len(r.kept(t)) != 2 {
		t.Fatal("one press deletes a note")
	}
	click(t, r.tt, "Press again to delete")
	left := r.kept(t)
	if len(left) != 1 {
		t.Fatalf("%d notes are left, want 1", len(left))
	}
	keep, drop := "Keep this one.", "Drop this one."
	if left[0].Text == drop {
		keep, drop = drop, keep
	}
	if len(r.arrived()) != 0 {
		t.Fatal("a note went to the agent before Send")
	}
	r.b.dropAck = true
	click(t, r.tt, "Send 1 note")
	until(t, r.tt, "the note does not reach the agent", func() bool { return len(r.arrived()) > 0 })
	for range 6 {
		r.pass(sendAgain)
	}
	got := r.arrived()
	if len(got) != 1 {
		t.Fatalf("the agent got %d messages, want 1: %q", len(got), got)
	}
	for _, want := range []string{keep, path + ":", "vs checkpoint 3, lines as in checkpoint 4", "from the person"} {
		if !strings.Contains(got[0], want) {
			t.Errorf("the message has no %q:\n%s", want, got[0])
		}
	}
	if strings.Contains(got[0], drop) {
		t.Errorf("the message has the deleted note:\n%s", got[0])
	}
	if len(r.kept(t)) != 0 {
		t.Error("the note stays after it was sent")
	}
	if g.said("restore-checkpoint") != 0 {
		t.Error("a review restored a checkpoint")
	}
}

// TestRestoreAsksFirst: Restore is not a part of a review. It asks, and
// Cancel restores nothing.
func TestRestoreAsksFirst(t *testing.T) {
	r, g := reviewApp(t, 390, 844, twelve()...)
	r.openReview(t, 4)
	click(t, r.tt, "Restore this checkpoint")
	click(t, r.tt, "Cancel")
	if g.said("restore-checkpoint") != 0 {
		t.Fatal("Cancel restored the checkpoint")
	}
	click(t, r.tt, "Restore this checkpoint")
	click(t, r.tt, "Restore")
	until(t, r.tt, "Restore does nothing", func() bool { return g.said("restore-checkpoint") == 1 })
}

// TestAnEditOpensAtItsLines: an edit in the conversation opens the changes at
// the hunk with its lines, also when its path is absolute.
func TestAnEditOpensAtItsLines(t *testing.T) {
	two := added("pkg/file02.go", 1, 60)
	two.Hunks = append(two.Hunks, added("pkg/file02.go", 200, 210).Hunks...)
	r, g := reviewApp(t, 390, 844, added("pkg/file01.go", 1, 5), two)
	r.openReader(t)
	edit := func(name, text string) {
		r.a.openChange(Route{Kind: routeTalk, Machine: "devbox", Session: "web", Window: "w1", Title: "reader"},
			&transcriptview.Diff{File: name, Hunks: []transcriptview.Hunk{{Lines: []transcriptview.DiffLine{{Op: "+", Text: text}}}}}, name)
		frames(r.tt)
	}
	edit("/home/me/src/pkg/file02.go", textOf("pkg/file02.go", 205))
	want := "Added line 205: " + textOf("pkg/file02.go", 205)
	until(t, r.tt, "the edit does not open at line 205", func() bool {
		n, ok := r.tt.Access(want)
		return ok && n.Bounds.Y > 120 && n.Bounds.Y < 760
	})
	r.a.Back()
	frames(r.tt)
	edit("/home/me/src/pkg/file02.go", "a line that is gone")
	until(t, r.tt, "the app does not say that the lines changed", func() bool { return r.tt.HasText("The lines of this edit changed later. This is the file now.") })
	r.a.Back()
	frames(r.tt)
	edit("/home/me/src/pkg/other.go", "x")
	until(t, r.tt, "the app does not say that the file has no changes", func() bool { return r.tt.HasText("other.go has no changes now.") })
	if g.said("review-diff") < 3 {
		t.Error("the app shows old changes for a new edit")
	}
}

// TestAnUnfinishedNoteSurvives: a disk that is full and a restart lose no text
// of a note, and a note that is not saved is not sent.
func TestAnUnfinishedNoteSurvives(t *testing.T) {
	r, _ := reviewApp(t, 390, 844, twelve()...)
	r.openReview(t, 0)
	path := "pkg/file01.go"
	r.note(t, path, 3, "First.")
	click(t, r.tt, r.line(t, path, 9))
	r.tt.Type("Half a thou")
	frames(r.tt)
	r.disk.mu.Lock()
	r.disk.full = true
	r.disk.mu.Unlock()
	click(t, r.tt, "Save note")
	if !r.tt.HasText("Save note") {
		t.Fatal("the app closes the note although the device cannot save it")
	}
	r.disk.mu.Lock()
	r.disk.full = false
	r.disk.mu.Unlock()
	r.tt.Type("ght")
	r.pass(2 * time.Second)
	r.start()
	r.openReview(t, 0)
	r.line(t, path, 10)
	half := ""
	for _, n := range r.kept(t) {
		half += *r.a.draft(draftNote + n.ID)
	}
	if half != "Half a thought" || !r.tt.HasText("Discard") {
		t.Fatalf("after the restart the unfinished note is %q: %q", half, r.tt.Texts())
	}
	click(t, r.tt, "Send 1 note")
	until(t, r.tt, "the note does not reach the agent", func() bool { return len(r.arrived()) == 1 })
	if got := r.arrived()[0]; strings.Contains(got, "Half a") || !strings.Contains(got, "First.") {
		t.Fatalf("the agent got %q", got)
	}
	if left := r.kept(t); len(left) != 1 || !left[0].Editing {
		t.Fatalf("the unfinished note is gone: %+v", left)
	}
	click(t, r.tt, "Discard")
	if len(r.kept(t)) != 1 {
		t.Fatal("one press discards the text")
	}
	click(t, r.tt, "Press again to discard")
	if len(r.kept(t)) != 0 {
		t.Fatal("the note stays after Discard")
	}
}

// TestALargeFileIsReadByItself: a file that the whole diff left out is read
// again when the person opens it.
func TestALargeFileIsReadByItself(t *testing.T) {
	big := review.File{Path: "pkg/big.go", Status: "M", Added: 3, Truncated: true}
	r, g := reviewApp(t, 1280, 800, added("pkg/file01.go", 1, 5), big)
	r.openReview(t, 0)
	if g.said("review-diff") != 1 {
		t.Fatal("the app reads a large file before the person opens it")
	}
	click(t, r.tt, "pkg/big.go")
	until(t, r.tt, "the large file does not show", func() bool {
		_, ok := r.tt.Access("Added line 2: " + textOf("pkg/big.go", 2))
		return ok
	})
	g.mu.Lock()
	defer g.mu.Unlock()
	if last := g.asked[len(g.asked)-1]; len(g.asked) != 2 || len(last) != 1 || last[0] != "pkg/big.go" {
		t.Fatalf("the app asked for %q", g.asked)
	}
}

// TestARefreshMovesANote: a note follows its line when the file changes. When
// the line is gone, the note stays and says so.
func TestARefreshMovesANote(t *testing.T) {
	path := "pkg/file01.go"
	r, g := reviewApp(t, 390, 844, added(path, 1, 12))
	r.openReview(t, 0)
	r.note(t, path, 5, "Look here.")
	moved := added(path, 1, 12)
	for i := range moved.Hunks[0].Lines {
		moved.Hunks[0].Lines[i].New += 7
	}
	g.set(moved)
	click(t, r.tt, "Refresh")
	until(t, r.tt, "the note does not follow its line", func() bool { return r.tt.HasText("Note on line 12") })
	g.set(added(path, 40, 45))
	click(t, r.tt, "Refresh")
	until(t, r.tt, "the note does not say that its line changed", func() bool {
		return r.tt.HasText("This line changed after you wrote the note. The line was:") && r.tt.HasText("Look here.")
	})
	g.set(added("pkg/other.go", 1, 3))
	click(t, r.tt, "Refresh")
	click(t, r.tt, "Next file")
	until(t, r.tt, "the note is gone with its file", func() bool { return r.tt.HasText("Look here.") })
}

// TestARefreshKeepsThePlace: lines that show up above the ones the person
// reads do not move them.
func TestARefreshKeepsThePlace(t *testing.T) {
	path := "pkg/file01.go"
	r, g := reviewApp(t, 390, 844, added(path, 10, 60))
	r.openReview(t, 0)
	r.line(t, path, 35)
	r.tt.Scroll(330, 300, 0, 300)
	frames(r.tt)
	v := r.a.reviewOf(*r.a.top()).view(path)
	first, _ := v.list.Visible()
	top := v.rows[first].reviewRowKey
	if top.kind != rowLine {
		t.Fatalf("the test does not start on a line: %+v", top)
	}
	g.set(added(path, 1, 60))
	click(t, r.tt, "Refresh")
	until(t, r.tt, "the refresh does not load", func() bool { return len(v.rows) > 55 })
	frames(r.tt)
	if first, _ = v.list.Visible(); v.rows[first].reviewRowKey != top {
		t.Fatalf("the refresh moves the person from %+v to %+v", top, v.rows[first].reviewRowKey)
	}
}

// TestAPhoneOnItsSideCanSaveANote: with the keyboard up in landscape, the text
// and Save note are on the screen, and the text keeps the focus.
func TestAPhoneOnItsSideCanSaveANote(t *testing.T) {
	path := "pkg/file01.go"
	r, _ := reviewApp(t, 844, 390, added(path, 1, 40))
	r.openReview(t, 0)
	click(t, r.tt, r.line(t, path, 9))
	r.tt.Type("On its")
	r.tt.SetInsets(24, 0, 210, 0)
	frames(r.tt)
	r.tt.Type(" side")
	frames(r.tt)
	for _, name := range []string{"Note", "Save note"} {
		n, ok := r.tt.Access(name)
		if !ok || n.Bounds.Y < 24 || n.Bounds.Y+n.Bounds.H > 180 {
			t.Fatalf("%s is not over the keyboard: %+v", name, n.Bounds)
		}
	}
	click(t, r.tt, "Save note")
	if got := r.kept(t); len(got) != 1 || got[0].Text != "On its side" {
		t.Fatalf("the app keeps %+v", got)
	}
}

// TestACrashWhileSendingSendsOnce: when the app stops after it kept the
// message and before it removed the notes, the notes do not come back.
func TestACrashWhileSendingSendsOnce(t *testing.T) {
	r, _ := reviewApp(t, 390, 844, twelve()...)
	r.openReview(t, 0)
	r.note(t, "pkg/file01.go", 3, "Only once.")
	var all map[string]reviewNotes
	if err := json.Unmarshal(r.disk.files[keptReviews], &all); err != nil {
		t.Fatal(err)
	}
	for k, n := range all {
		n.Sending = "phone-1"
		all[k] = n
	}
	notes, _ := json.Marshal(all)
	out, _ := json.Marshal([]Unsent{{ID: "phone-1", Machine: "devbox", Session: "web", Window: "w1", Title: "reader", Harness: "claude-code", Text: "Only once.", State: sendWaits}})
	r.disk.files[keptReviews], r.disk.files[keptUnsent] = notes, out
	r.start()
	until(t, r.tt, "the message does not go", func() bool { return len(r.arrived()) == 1 })
	r.openReview(t, 0)
	if r.tt.HasText("Send 1 note") {
		t.Fatal("the app offers to send the note again")
	}
	r.disk.files[keptReviews], r.disk.files[keptUnsent] = notes, nil
	r.start()
	r.openReview(t, 0)
	if !r.tt.HasText("Send 1 note") {
		t.Fatal("a note that was not sent is gone")
	}
}

func TestNoteShowsItsNeighboursAndMovesTheDraft(t *testing.T) {
	const path = "main.go"
	f := added(path, 1, 8)
	f.Hunks[0].Lines[2] = review.Line{Op: review.OpDelete, Old: 2, Text: "removed"}
	r, _ := reviewApp(t, 390, 844, f)
	r.openReview(t, 0)
	click(t, r.tt, r.line(t, path, 4))
	r.tt.Type("Keep this.")
	r.tt.SetInsets(24, 0, 300, 0)
	frames(r.tt)
	for _, text := range []string{"removed", textOf(path, 4), textOf(path, 5)} {
		if strings.Count(strings.Join(r.tt.Texts(), "\n"), text) < 2 {
			t.Fatalf("missing context for %q in %q", text, r.tt.Texts())
		}
	}
	click(t, r.tt, "Move the note up")
	if !r.tt.HasText("Note on removed line 2") {
		t.Fatal(r.tt.Texts())
	}
	click(t, r.tt, "Move the note down")
	click(t, r.tt, "Move the note up")
	click(t, r.tt, "Save note")
	if got := r.kept(t); len(got) != 1 || got[0].Text != "Keep this." || got[0].Side != review.SideOld || got[0].Line != 2 || got[0].Quote != "removed" {
		t.Fatalf("saved %+v", got)
	}
}

func TestMoveNoteKeepsSaveAboveKeyboard(t *testing.T) {
	f := added("forecast.go", 1, 6)
	f.Hunks[0].Lines[3].Text = "    return \"Summer forecast for region 40\""
	r, _ := reviewApp(t, 390, 844, f)
	r.openReview(t, 0)
	click(t, r.tt, r.line(t, f.Path, 3))
	r.tt.Type("Check the season.")
	r.tt.SetInsets(24, 0, 300, 0)
	frames(r.tt)
	click(t, r.tt, "Move the note down")
	frames(r.tt)
	for _, label := range []string{"Move the note up", "Note", "Save note"} {
		n, ok := r.tt.Access(label)
		if !ok || n.Bounds.Y+n.Bounds.H > 544 || n.Bounds.Y < 24 {
			t.Fatalf("%s is under the keyboard: %+v", label, n.Bounds)
		}
	}
}
