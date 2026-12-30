package phone_test

import (
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Gaurav-Gosain/mygo/v2/ui"

	"github.com/Gaurav-Gosain/tuios/cmd/tuios-mobile/phone"
	"github.com/Gaurav-Gosain/tuios/cmd/tuios-mobile/phonetest"
	dc "github.com/Gaurav-Gosain/tuios/internal/daemonclient"
	"github.com/Gaurav-Gosain/tuios/internal/review"
	"github.com/Gaurav-Gosain/tuios/internal/transcriptview"
)

type keptNote struct {
	review.Note
	Editing bool
}

type keptNotes struct {
	Base    string     `json:"base"`
	Sending string     `json:"sending,omitempty"`
	Notes   []keptNote `json:"notes"`
}

type reviewRig struct {
	*rig
	d    device
	disk map[string][]byte
	full bool
	repo *phonetest.Repo
}

func openReview(t *testing.T, d device, n int, files ...review.File) *reviewRig {
	t.Helper()
	b := phonetest.New()
	r := &reviewRig{d: d, disk: map[string][]byte{}, repo: b.AddChanges(files...)}
	r.rig = &rig{t: t, b: b}
	r.start()
	r.look(n)
	return r
}

func (r *reviewRig) start() {
	r.t.Helper()
	h := phone.Hooks{
		Kept: func(n string) []byte { return r.disk[n] },
		Keep: func(n string, data []byte) error {
			if r.full {
				return errors.New("no space left")
			}
			r.disk[n] = data
			return nil
		},
	}
	r.a = phone.New(r.b, h, phone.Settings{})
	r.a.Now = func() time.Time { return phonetest.Now }
	r.Tester = ui.NewTesterWith(r.a.View, r.d.w, r.d.h, ui.TesterOptions{Dark: true})
	r.t.Cleanup(r.Tester.Close)
	r.SetInsets(r.d.top, r.d.right, r.d.bottom, r.d.left)
	r.settle()
}

func reader() phone.Route {
	return phone.Route{Machine: "devbox", Session: "api", Window: "w6", Title: "rate-limits", Harness: "claude-code"}
}

func (r *reviewRig) look(n int) {
	r.t.Helper()
	to := reader()
	to.Kind = phone.RouteReview
	if n > 0 {
		to.Kind, to.N, to.Label = phone.RouteCheckpoint, n, "turn 4"
	}
	r.a.Open(to, false)
	r.settle()
	r.until("the changes load", func() bool { return !r.HasText("Loading") })
	r.settle()
}

func (r *reviewRig) line(path string, n int) string {
	r.t.Helper()
	name := fmt.Sprintf("Added line %d: %s", n, phonetest.AddedText(path, n))
	for range 80 {
		if b, ok := r.AccessNamed(name); ok && !b.Offscreen && b.Bounds.Y > 200 && b.Bounds.Y+b.Bounds.H < r.d.h-130 {
			return name
		}
		r.Scroll(ui.Point{X: r.d.w - 60, Y: r.d.h / 2}, 0, 40)
		r.Advance(frame)
	}
	r.t.Fatalf("line %d of %s does not show: %q", n, path, r.Texts())
	return ""
}

func (r *reviewRig) press(name string) {
	r.t.Helper()
	if err := r.Click(name); err != nil {
		r.t.Fatalf("%v: %q", err, r.Texts())
	}
	r.settle()
}

func (r *reviewRig) writeNote(path string, n int, text string) {
	r.t.Helper()
	r.press(r.line(path, n))
	r.press("Write note")
	r.Type(text)
	r.settle()
	r.press("Save note")
}

func (r *reviewRig) kept() []keptNote {
	r.t.Helper()
	var all map[string]keptNotes
	if data := r.disk["review-notes"]; data != nil {
		if err := json.Unmarshal(data, &all); err != nil {
			r.t.Fatal(err)
		}
	}
	var out []keptNote
	for _, n := range all {
		out = append(out, n.Notes...)
	}
	return out
}

func (r *reviewRig) arrived() []string {
	var out []string
	for _, c := range r.b.Calls() {
		if text, ok := strings.CutPrefix(c, "queue devbox api w6 "); ok {
			out = append(out, text)
		}
	}
	return out
}

func (r *reviewRig) restores() int {
	return len(slices.DeleteFunc(r.b.Calls(), func(c string) bool { return !strings.HasPrefix(c, "restore-checkpoint") }))
}

func twelve() []review.File {
	var out []review.File
	for i := 1; i <= 12; i++ {
		out = append(out, phonetest.Added(fmt.Sprintf("pkg/file%02d.go", i), 1, 40))
	}
	return out
}

// TestATabletReviewKeepsOneNote: a note on line 29 of file 12 names its file,
// side, line and text, stays when the person looks at file 1 and comes back,
// stays after a restart, and is not sent.
func TestATabletReviewKeepsOneNote(t *testing.T) {
	r := openReview(t, aTablet, 4, twelve()...)
	const path = "pkg/file12.go"
	r.press(path)
	r.writeNote(path, 29, "Give this a name.")
	check := func(when string) {
		t.Helper()
		got := r.kept()
		if len(got) != 1 {
			t.Fatalf("%s: %d notes, want 1", when, len(got))
		}
		if n := got[0]; n.Path != path || n.Side != review.SideNew || n.Line != 29 || n.Quote != phonetest.AddedText(path, 29) || n.Text != "Give this a name." {
			t.Fatalf("%s: the note is %+v", when, n)
		}
	}
	check("after Save")
	r.press("pkg/file01.go")
	r.hides("Give this a name.")
	r.press(path + ", 1 note")
	r.sees("Give this a name.")
	r.start()
	r.look(4)
	check("after a restart")
	r.press(path + ", 1 note")
	r.line(path, 30)
	r.sees("Give this a name.")
	r.sees("Send 1 note")
	if got := r.arrived(); len(got) != 0 {
		t.Fatalf("the app sent %q before the person pressed Send", got)
	}
}

// TestAPhoneReviewSendsTheNoteThatRemains: on a phone the person jumps to file
// 12, deletes one of two notes and sends. The agent gets the other note once,
// and nothing is restored.
func TestAPhoneReviewSendsTheNoteThatRemains(t *testing.T) {
	r := openReview(t, aPhone, 4, twelve()...)
	const path = "pkg/file12.go"
	r.press("Jump to file. This is pkg/file01.go")
	r.tap(path)
	r.sees("12 of 12")
	r.writeNote(path, 21, "Keep this one.")
	r.writeNote(path, 24, "Drop this one.")
	r.line(path, 26)
	r.press("Delete")
	if len(r.kept()) != 2 {
		t.Fatal("one press deletes a note")
	}
	r.sees("Delete this note?")
	r.press("Cancel")
	if len(r.kept()) != 2 {
		t.Fatal("Cancel deletes a note")
	}
	r.press("Delete")
	r.press("Delete")
	r.until("the note goes", func() bool { return len(r.kept()) == 1 })
	keep, drop := "Keep this one.", "Drop this one."
	if r.kept()[0].Text == drop {
		keep, drop = drop, keep
	}
	if len(r.arrived()) != 0 {
		t.Fatal("a note went to the agent before Send")
	}
	r.press("Send 1 note")
	r.until("the note reaches the agent", func() bool { return len(r.arrived()) > 0 })
	r.Advance(30 * time.Second)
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
	if len(r.kept()) != 0 {
		t.Error("the note stays after it was sent")
	}
	if r.restores() != 0 {
		t.Error("a review restored a checkpoint")
	}
}

// TestRestoreAsksFirst: Restore is not a part of a review. It asks, and Cancel
// restores nothing.
func TestRestoreAsksFirst(t *testing.T) {
	r := openReview(t, aPhone, 4, twelve()...)
	r.press("Restore this checkpoint")
	r.press("Cancel")
	if r.restores() != 0 {
		t.Fatal("Cancel restored the checkpoint")
	}
	r.press("Restore this checkpoint")
	r.press("Go back")
	r.until("Restore does something", func() bool { return r.restores() == 1 })
}

// TestCheckpointsShowTheirChanges: a checkpoint of the list shows what it
// changed, and only its own button goes back to it.
func TestCheckpointsShowTheirChanges(t *testing.T) {
	b := phonetest.New()
	b.AddChanges(twelve()...)
	r := open(t, aPhone, func(x *phonetest.Backend) { x.On = b.On })
	r.a.OpenAlert(phone.BuildInbox(r.b.Machines, "").Working[0])
	r.settle()
	r.tap("Conversation menu")
	r.tap("Checkpoints")
	r.shows("Read the token code")
	r.tap(r.starts("Read the token code").Name)
	r.shows("Checkpoint 1")
	r.shows("1 of 12")
	if r.did("restore-checkpoint") {
		t.Error("a look at a checkpoint restores it")
	}
}

// TestAnEditOpensAtItsLines: an edit in the conversation opens the changes at
// the hunk with its lines, also when its path is absolute.
func TestAnEditOpensAtItsLines(t *testing.T) {
	const path = "pkg/file02.go"
	two := phonetest.Added(path, 1, 60)
	two.Hunks = append(two.Hunks, phonetest.Added(path, 200, 210).Hunks...)
	r := openReview(t, aPhone, 0, phonetest.Added("pkg/file01.go", 1, 5), two)
	r.back()
	edit := func(name, text string) {
		r.a.OpenChange(reader(), &transcriptview.Diff{File: name, Hunks: []transcriptview.Hunk{{Lines: []transcriptview.DiffLine{{Op: "+", Text: text}}}}}, name)
		r.settle()
	}
	edit("/home/me/src/"+path, phonetest.AddedText(path, 205))
	r.until("the edit opens at line 205", func() bool {
		n, ok := r.AccessNamed("Added line 205: " + phonetest.AddedText(path, 205))
		return ok && !n.Offscreen && n.Bounds.Y > 120 && n.Bounds.Y < 760
	})
	r.back()
	edit("/home/me/src/"+path, "a line that is gone")
	r.shows("The lines of this edit changed later. This is the file now.")
	r.back()
	edit("/home/me/src/pkg/other.go", "x")
	r.shows("other.go has no changes now.")
	if n := len(r.repo.Asked()); n < 4 {
		t.Errorf("the app shows old changes for a new edit: %d reads", n)
	}
}

// TestAnUnfinishedNoteSurvives: a disk that is full, a sheet that closes and a
// restart lose no text of a note, and a note that is not saved is not sent.
func TestAnUnfinishedNoteSurvives(t *testing.T) {
	r := openReview(t, aPhone, 0, twelve()...)
	const path = "pkg/file01.go"
	r.writeNote(path, 3, "First.")
	r.press(r.line(path, 9))
	r.press("Write note")
	r.Type("Half a thou")
	r.settle()
	r.full = true
	r.press("Save note")
	if !r.named("Save note") {
		t.Fatal("the app closes the note although the device cannot save it")
	}
	r.full = false
	r.Type("ght")
	r.settle()
	r.back()
	if r.named("Save note") {
		t.Fatal("Back does not close the note")
	}
	r.sees("Not saved")
	r.start()
	r.look(0)
	r.line(path, 10)
	r.sees("Half a thought")
	r.press("Send 1 note")
	r.until("the note reaches the agent", func() bool { return len(r.arrived()) == 1 })
	if got := r.arrived()[0]; strings.Contains(got, "Half a") || !strings.Contains(got, "First.") {
		t.Fatalf("the agent got %q", got)
	}
	if left := r.kept(); len(left) != 1 || !left[0].Editing {
		t.Fatalf("the unfinished note is gone: %+v", left)
	}
	r.press("Go on writing")
	r.Type(".")
	r.settle()
	r.press("Save note")
	if left := r.kept(); len(left) != 1 || left[0].Text != "Half a thought." || left[0].Editing {
		t.Fatalf("the note is %+v", left)
	}
	r.press("Edit")
	r.Type(" More")
	r.settle()
	r.press("Discard")
	r.sees("Discard your changes?")
	r.press("Discard")
	r.until("the note keeps its old words", func() bool {
		left := r.kept()
		return len(left) == 1 && left[0].Text == "Half a thought." && !left[0].Editing
	})
}

// TestAnEmptyNoteLeavesNothing: a touch on a line and Cancel make no note.
func TestAnEmptyNoteLeavesNothing(t *testing.T) {
	r := openReview(t, aPhone, 0, twelve()...)
	r.press(r.line("pkg/file01.go", 9))
	r.press("Write note")
	r.press("Cancel")
	if left := r.kept(); len(left) != 0 {
		t.Fatalf("the app keeps %+v", left)
	}
	r.hides("Not saved")
}

// TestALargeFileIsReadByItself: a file that the whole diff left out is read
// again when the person opens it.
func TestALargeFileIsReadByItself(t *testing.T) {
	big := review.File{Path: "pkg/big.go", Status: "M", Added: 3, Truncated: true}
	r := openReview(t, aTablet, 0, phonetest.Added("pkg/file01.go", 1, 5), big)
	if n := len(r.repo.Asked()); n != 1 {
		t.Fatalf("%d reads before the person opens the large file, want 1", n)
	}
	r.press("pkg/big.go")
	r.until("the large file shows", func() bool { return r.named("Added line 2: " + phonetest.AddedText("pkg/big.go", 2)) })
	if asked := r.repo.Asked(); len(asked) != 2 || !slices.Equal(asked[1], []string{"pkg/big.go"}) {
		t.Fatalf("the app asked for %q", asked)
	}
}

// TestARefreshMovesANote: a note follows its line when the file changes. When
// the line is gone, the note stays and says so, also without its file.
func TestARefreshMovesANote(t *testing.T) {
	const path = "pkg/file01.go"
	r := openReview(t, aPhone, 0, phonetest.Added(path, 1, 12))
	r.writeNote(path, 5, "Look here.")
	moved := phonetest.Added(path, 1, 12)
	for i := range moved.Hunks[0].Lines {
		moved.Hunks[0].Lines[i].New += 7
	}
	r.repo.Set(moved)
	r.press("Refresh")
	r.shows("Note on line 12")
	r.repo.Set(phonetest.Added(path, 40, 45))
	r.press("Refresh")
	r.shows("This line changed after you wrote the note. The line was:")
	r.sees("Look here.")
	r.repo.Set(phonetest.Added("pkg/other.go", 1, 3))
	r.press("Refresh")
	r.shows("2 of 2")
	r.sees("Look here.")
	r.press("Previous file")
	r.hides("Look here.")
}

// TestARefreshKeepsThePlace: lines that show up above the ones the person reads
// do not move them.
func TestARefreshKeepsThePlace(t *testing.T) {
	const path = "pkg/file01.go"
	r := openReview(t, aPhone, 0, phonetest.Added(path, 10, 90))
	name := r.line(path, 60)
	r.settle()
	was := r.box(name)
	r.repo.Set(phonetest.Added(path, 1, 90))
	r.press("Refresh")
	r.until("the refresh loads", func() bool { return len(r.repo.Asked()) == 2 })
	r.settle()
	if now := r.box(name); now.Y < was.Y-1 || now.Y > was.Y+1 {
		t.Fatalf("the refresh moves the line from %v to %v", was.Y, now.Y)
	}
}

// TestALookAtAnotherFileKeepsThePlace: each file is where the person left it.
func TestALookAtAnotherFileKeepsThePlace(t *testing.T) {
	r := openReview(t, aPhone, 0, twelve()...)
	name := r.line("pkg/file01.go", 38)
	r.settle()
	was := r.box(name)
	r.press("Next file")
	r.press("Previous file")
	if now := r.box(name); now.Y < was.Y-1 || now.Y > was.Y+1 {
		t.Fatalf("the line is at %v, want %v", now.Y, was.Y)
	}
}

// TestTheNoteStaysOverTheKeyboard: with the keyboard up the text and Save note
// are on the screen, on each size and with large text.
func TestTheNoteStaysOverTheKeyboard(t *testing.T) {
	const path = "pkg/file01.go"
	for _, w := range []struct {
		device
		keyboard float32
	}{{aPhone, 336}, {device{name: "small", w: 360, h: 640}, 300}, {device{name: "land", w: 874, h: 402}, 200}, {aTablet, 460}} {
		for _, scale := range []float32{1, 1.3, 1.8} {
			t.Run(fmt.Sprint(w.name, scale), func(t *testing.T) {
				r := openReview(t, w.device, 0, phonetest.Added(path, 1, 40))
				r.SetPreferences(ui.Preferences{TextScale: scale})
				r.settle()
				r.press("Added line 1: " + phonetest.AddedText(path, 1))
				r.press("Write note")
				r.Type("Give it")
				r.SetInsets(24, 0, w.keyboard, 0)
				r.settle()
				r.Type(" a name")
				r.settle()
				r.over(w.h-w.keyboard, "Note", "Save note")
				long := strings.Repeat(" that says what it is for", 20)
				r.Type(long)
				r.settle()
				r.over(w.h-w.keyboard, "Note", "Save note")
				r.press("Save note")
				if got := r.kept(); len(got) != 1 || got[0].Text != "Give it a name"+long {
					t.Fatalf("the app keeps %+v", got)
				}
			})
		}
	}
}

func TestSaveNoteClearsTheKeyboardAfterTextGrows(t *testing.T) {
	const path = "internal/auth/token.go"
	r := openReview(t, aPhone, 0, phonetest.Added(path, 38, 45))
	r.press(r.line(path, 40))
	r.press("Write note")
	r.Type(strings.Repeat("Keep this line. ", 12))
	r.SetInsets(aPhone.top, 0, 336, 0)
	r.settle()
	r.sees(path)
	r.SetPreferences(ui.Preferences{TextScale: 2})
	r.settle()
	r.over(aPhone.h-336, "Note", "Discard", "Save note")
}

// TestACrashWhileSendingSendsOnce: when the app stops after it kept the message
// and before it removed the notes, the notes do not come back.
func TestACrashWhileSendingSendsOnce(t *testing.T) {
	r := openReview(t, aPhone, 0, twelve()...)
	r.writeNote("pkg/file01.go", 3, "Only once.")
	var all map[string]keptNotes
	if err := json.Unmarshal(r.disk["review-notes"], &all); err != nil {
		t.Fatal(err)
	}
	for k, n := range all {
		n.Sending = "phone-1"
		all[k] = n
	}
	notes, _ := json.Marshal(all)
	out, _ := json.Marshal([]phone.Unsent{{ID: "phone-1", Machine: "devbox", Session: "api", Window: "w6", Title: "rate-limits", Harness: "claude-code", Text: "Only once.", State: "waits"}})
	r.disk["review-notes"], r.disk["unsent"] = notes, out
	r.start()
	r.until("the message goes", func() bool { return len(r.arrived()) == 1 })
	r.look(0)
	r.hides("Send 1 note")
	r.disk["review-notes"], r.disk["unsent"] = notes, nil
	r.start()
	r.look(0)
	r.sees("Send 1 note")
}

// TestANoteShowsItsLineAndMoves: the sheet shows the line and the ones beside
// it, and the note moves to another line with its words.
func TestANoteShowsItsLineAndMoves(t *testing.T) {
	const path = "main.go"
	f := phonetest.Added(path, 1, 8)
	f.Hunks[0].Lines[2] = review.Line{Op: review.OpDelete, Old: 2, Text: "removed"}
	r := openReview(t, aPhone, 0, f)
	r.press(r.line(path, 4))
	r.press("Write note")
	r.Type("Keep this.")
	r.settle()
	r.sees("Note on line 4")
	r.press("Move the note up")
	r.sees("Note on removed line 2")
	r.press("Move the note down")
	r.sees("Note on line 4")
	r.press("Move the note up")
	r.press("Save note")
	if got := r.kept(); len(got) != 1 || got[0].Text != "Keep this." || got[0].Side != review.SideOld || got[0].Line != 2 || got[0].Quote != "removed" {
		t.Fatalf("saved %+v", got)
	}
}

// TestAReviewSaysWhyItIsEmpty: a page without changes says why, and what to do.
func TestAReviewSaysWhyItIsEmpty(t *testing.T) {
	r := openReview(t, aPhone, 0)
	r.sees("No changes.")
	for code, want := range map[string]string{"not_repo": "This pane is not in a git repository.", "window_not_found": "rate-limits is closed.", dc.ErrVerbUnknownVerb: "devbox runs an older tuios."} {
		r.repo.Fail(&dc.VerbCallError{Code: code})
		r.press("Refresh")
		r.shows(want)
		r.repo.Set(twelve()...)
		r.press("Try again")
		r.shows("1 of 12")
		r.repo.Set()
		r.press("Refresh")
		r.shows("No changes.")
	}
	r.repo.Fail(errors.New("the link broke"))
	r.press("Refresh")
	r.repo.Set(twelve()...)
	r.Advance(6 * time.Second)
	r.shows("1 of 12")
	r.b.Change(func() {
		r.b.Machines[0].Rights = phone.Rights{May: map[string]bool{"write": false}}
	})
	r.a.Redraw()
	r.settle()
	r.sees("devbox does not let this device read changes.")
}

// TestNotesFollowARenamedMachine: the notes stay when the machine has another
// name.
func TestNotesFollowARenamedMachine(t *testing.T) {
	move := phone.RenamedKey("devbox", "desk")
	if got := move("devbox\x00api\x00w6\x000"); got != "desk\x00api\x00w6\x000" {
		t.Errorf("the notes are at %q", got)
	}
}

func TestReviewShowsTheSelectedFile(t *testing.T) {
	for _, d := range []device{aSmallPhone, aPhone, aTablet} {
		t.Run(d.name, func(t *testing.T) {
			r := openReview(t, d, 0, twelve()...)
			if d == aSmallPhone {
				r.SetPreferences(ui.Preferences{TextScale: 2})
				r.settle()
			}
			r.press("Next file")
			if d != aTablet {
				r.sees("2 of 12")
				r.press("Files")
			}
			first, ok := r.AccessByRole(ui.RoleButton, "pkg/file01.go")
			second, found := r.AccessByRole(ui.RoleButton, "pkg/file02.go")
			if !ok || !found || first.Selected || !second.Selected || second.Bounds.H < 44 {
				t.Errorf("First file selected %v. Second file selected %v at %v.", first.Selected, second.Selected, second.Bounds)
			}
		})
	}
}

func TestReviewKeepsTheCodeLineHeight(t *testing.T) {
	for _, d := range []device{aSmallPhone, aPhone, aTablet} {
		r := openReview(t, d, 0, phonetest.Added("a", 1, 30))
		for _, scale := range []float32{1, 2} {
			r.SetPreferences(ui.Preferences{TextScale: scale})
			r.settle()
			top := r.box("Added line 1: text 1 of a")
			next := r.box("Added line 2: text 2 of a")
			want := 20*scale + 2
			if top.H != want || next.H != want || next.Y != top.Y+top.H {
				t.Errorf("%s at %g, first two lines at %v and %v. Each needs %g points.", d.name, scale, top, next, want)
			}
			code, ok := r.Find("text 1 of a")
			if !ok || code.H != want || code.Center().Y != top.Center().Y {
				t.Errorf("%s at %g, code %v needs height %g centered in %v", d.name, scale, code, want, top)
			}
		}
	}
}
