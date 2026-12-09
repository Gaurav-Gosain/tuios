package tuie2e

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Gaurav-Gosain/tuitest"
)

// A copy that tuios makes of a far file, to open it with an app here, is
// read-only. A change to it would stay on this machine, and a person who
// edits it would think the far file changed. These tests open far paths from
// the palette action open_path_here and from the path menu, and read the
// mode of each copy on disk.
//
// How this could pass wrongly, written down first:
//   - The palette row could open the plain hints, which copy the text. The
//     test checks the opener record, not the labels alone.
//   - The labels could cover text that is not a path, and the label typed
//     could pick the wrong path. The opener record names the copy of the one
//     far file the label was on.
//   - A copy that is used again could keep the mode of an old copy, so the
//     second open checks the mode again after the record changed.
//   - The UI could open a read-only copy and not say so. The notes are read
//     on the screen.
//   - The switch could change the words and leave the mode alone. With
//     files.remote.read_only off, the copy is writable and the words do not
//     say read-only.
//
// NEGATIVE CONTROLS (e2e/tui/NEGATIVE_CONTROLS.md, "a read-only copy of a far
// file"):
//   - with the openedcopy.SetReadOnly call removed from farOpenCopyEnded, the
//     test fails at "the copy from the palette action is read-only".
//   - with the openHere branch removed from HintsPress, the label copies the
//     path and the test fails at "the type question".
//   - with askOpenType answering nil in place of TakeSidebarCmd, a type that
//     needs no question waits for the next gesture, and
//     TestFarPathCopyWritableWithTheSwitchOff fails at "no copy of".

func farCopyWritable(t *testing.T, p string) bool {
	t.Helper()
	info, err := os.Stat(p)
	if err != nil {
		t.Fatalf("stat the copy %s: %v", p, err)
	}
	return info.Mode().Perm()&0o222 != 0
}

func runPaletteAction(t *testing.T, term *tuitest.Terminal, action string) {
	t.Helper()
	if err := term.SendKeys(legacyCtrlP); err != nil {
		t.Fatalf("open palette: %v", err)
	}
	waitPaletteOpen(t, term, "before "+action)
	if err := term.Type("#" + action); err != nil {
		t.Fatalf("type the token query: %v", err)
	}
	if err := term.WaitForText(action, uiTimeout); err != nil {
		t.Fatalf("the palette found no %s row: %v\n%s", action, err, term.Snapshot())
	}
	if err := term.SendKeys(tuitest.Enter); err != nil {
		t.Fatalf("run %s: %v", action, err)
	}
	waitPaletteClosed(t, term, "after "+action)
}

func openPathHere(t *testing.T, term *tuitest.Terminal, name string) {
	t.Helper()
	col, row := mustFind(t, term, "~/proj/"+name)
	runPaletteAction(t, term, "open_path_here")
	label := waitHintLabel(t, term, col, row, "~/proj/"+name)
	if err := term.SendKeys(label); err != nil {
		t.Fatalf("type label %q: %v", label, err)
	}
}

// TestFarPathOpensAReadOnlyCopy is the case the feature is for: a far shell
// prints a path, the person runs open_path_here from the palette, types the
// label on the path, and an app here opens a read-only copy. The frames
// far-path-open-here-labels, far-path-open-here-ask, far-path-open-here-done
// and far-path-read-only-menu are the artifacts.
func TestFarPathOpensAReadOnlyCopy(t *testing.T) {
	r := newFarPathRig(t, "", "")
	term := r.attach(t)
	notes := filepath.Join(r.farHome, "proj", "notes.md")
	pic := filepath.Join(r.farHome, "proj", "pic.png")

	col, row := mustFind(t, term, "~/proj/notes.md")
	pcol, prow := mustFind(t, term, "PRINTED")
	runPaletteAction(t, term, "open_path_here")
	waitText(t, term, "the note of the action", "read-only copy")
	label := waitHintLabel(t, term, col, row, "~/proj/notes.md")
	saveCockpitFrames(t, term, "far-path-open-here-labels")
	if l := hintLabelAt(term.Screen(), pcol, prow); l != "" {
		t.Fatalf("ASSERTION: open_path_here labelled text that is not a path: %q\n%s", l, term.Snapshot())
	}
	if err := term.SendKeys(label); err != nil {
		t.Fatalf("type label %q: %v", label, err)
	}
	waitText(t, term, "the type question", "Open a read-only copy of notes.md with the system app?")
	saveCockpitFrames(t, term, "far-path-open-here-ask")
	takeOffer(t, term, "Open a read-only copy of notes.md with the system app?")
	notesCopy := waitFarCopy(t, r.base, notes, "notes.md")
	want := []string{systemOpener + " " + notesCopy}
	waitOpenRecord(t, term, r.record, want, "ASSERTION: the palette action opened the far file")
	waitText(t, term, "the note that says read-only", "Opened a read-only copy of notes.md")
	saveCockpitFrames(t, term, "far-path-open-here-done")
	sameCopyBytes(t, notesCopy, notes, "the copy the palette action opened")
	if farCopyWritable(t, notesCopy) {
		t.Fatalf("ASSERTION: the copy from the palette action is read-only: %s is writable", notesCopy)
	}

	if err := os.WriteFile(notes, []byte("# far notes\n\nChanged on build.\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	future := time.Now().Add(time.Minute)
	_ = os.Chtimes(notes, future, future)
	openPathHere(t, term, "notes.md")
	want = append(want, systemOpener+" "+notesCopy)
	waitOpenRecord(t, term, r.record, want, "the second open of the far file")
	sameCopyBytes(t, notesCopy, notes, "the new copy of the changed far file")
	if farCopyWritable(t, notesCopy) {
		t.Fatalf("ASSERTION: the new copy of a changed far file is writable: %s", notesCopy)
	}

	col, row = farPathAt(t, term, "pic.png")
	mouseClick(t, term, col, row, tuitest.MouseRight, 0)
	waitText(t, term, "the read-only row of the path menu", "Copy path", "Open a read-only copy here")
	if strings.Contains(term.Screen().Text(), "Open with system app") {
		t.Fatalf("ASSERTION: the path menu of a far path shows both open rows:\n%s", term.Snapshot())
	}
	saveCockpitFrames(t, term, "far-path-read-only-menu")
	c, rr := mustFind(t, term, "Open a read-only copy here")
	mouseClick(t, term, c+1, rr, tuitest.MouseLeft, 0)
	takeOffer(t, term, "Open a read-only copy of pic.png with the system app?")
	picCopy := waitFarCopy(t, r.base, pic, "pic.png")
	want = append(want, systemOpener+" "+picCopy)
	waitOpenRecord(t, term, r.record, want, "ASSERTION: the path menu opened the far picture")
	if farCopyWritable(t, picCopy) {
		t.Fatalf("ASSERTION: the copy from the path menu is read-only: %s is writable", picCopy)
	}

	if out, err := tuiosCLIEnv(t, r.base, r.env, "transfers", "clear-opened"); err != nil {
		t.Fatalf("ASSERTION: tuios transfers clear-opened removes read-only copies: %v\n%s", err, out)
	}
	if _, err := os.Stat(notesCopy); err == nil {
		t.Fatalf("ASSERTION: clear-opened left the read-only copy %s", notesCopy)
	}
	alive(t, term, "after the read-only copies")
}

// TestFarPathCopyWritableWithTheSwitchOff turns files.remote.read_only off.
// The copy is then writable, as it was before, and no text says read-only.
func TestFarPathCopyWritableWithTheSwitchOff(t *testing.T) {
	r := newFarPathRig(t, "", "[files.remote]\nread_only = false\nopen_types = [\".md\"]\n")
	term := r.attach(t)
	notes := filepath.Join(r.farHome, "proj", "notes.md")

	farPathMenu(t, term, "notes.md", "Open with system app")
	notesCopy := waitFarCopy(t, r.base, notes, "notes.md")
	waitOpenRecord(t, term, r.record, []string{systemOpener + " " + notesCopy}, "the system app with read_only off")
	if !farCopyWritable(t, notesCopy) {
		t.Fatalf("ASSERTION: with read_only off the copy %s is read-only", notesCopy)
	}
	waitText(t, term, "the note of a writable copy", "Opened a copy of notes.md")
	if strings.Contains(term.Screen().Text(), "read-only") {
		t.Fatalf("ASSERTION: the UI says read-only with read_only off:\n%s", term.Snapshot())
	}
	saveCockpitFrames(t, term, "far-path-writable-copy")
	alive(t, term, "with read_only off")
}
