package files

import (
	"fmt"
	"strings"
	"testing"

	s "github.com/Gaurav-Gosain/mygo/v2/style"
	"github.com/Gaurav-Gosain/mygo/v2/ui"

	"github.com/Gaurav-Gosain/tuios/cmd/guios2/theme"
	"github.com/Gaurav-Gosain/tuios/internal/guios/git"
	"github.com/Gaurav-Gosain/tuios/internal/guios/proto"
)

func TestInlineEditorSyntaxTabsUndoUnsavedDiscardAndConflict(t *testing.T) {
	orig := "package tiles\n\nfunc Expire(ttl int) bool {\n\treturn ttl > 0\n}\n"
	diskData := []byte(orig)
	localFS := &memFS{
		entries: map[string][]proto.FSEntry{
			"/rillmap": {
				{Name: "cache.go"},
				{Name: "other.go"},
			},
		},
		files: map[string][]byte{
			"/rillmap/cache.go": diskData,
			"/rillmap/other.go": []byte("package tiles\n"),
		},
	}

	var savedCalls int
	sc := NewScreen(ScreenOptions{
		LocalName: "This Mac",
		OnOpenInPane: func(_, _ string) error {
			return nil
		},
		OnSaveFile: func(_, path, baseHash, content string, force bool) (string, string, error) {
			cur := localFS.files[path]
			curHash := git.Hash(cur)
			if !force && baseHash != "" && curHash != baseHash {
				return "", string(cur), ErrFileChanged
			}
			savedCalls++
			localFS.files[path] = []byte(content)
			return git.Hash([]byte(content)), "", nil
		},
	})
	sc.Machines.Set([]MachineSource{{Host: "", Label: "This Mac", Root: "/rillmap", FS: localFS}})

	tt := ui.NewTesterWith(func() {
		theme.Apply()
		ui.Current().Root().Style(s.Background(theme.Base), s.TextColor(theme.Text))
		sc.View()
	}, 1180, 820, ui.TesterOptions{Dark: true})
	t.Cleanup(tt.Close)

	sc.OpenFile("/rillmap/cache.go")
	waitScreen(t, tt, func() bool { return tt.HasText("func Expire(ttl int) bool {") })

	ranges := syntaxTextRanges("cache.go", orig)
	if len(ranges) < 4 {
		t.Fatalf("expected syntax ranges for Go source, got %d", len(ranges))
	}

	if err := tt.Click("Edit file"); err != nil {
		t.Fatalf("click Edit file: %v", err)
	}
	tt.Frame()
	if !sc.Editing.Peek() {
		t.Fatal("expected inline editor to be active")
	}
	if !strings.Contains(sc.EditText.Peek(), "\treturn ttl > 0") {
		t.Fatalf("expected literal tab preserved in editor buffer, got %q", sc.EditText.Peek())
	}
	if !tt.HasText("1") || !tt.HasText("4") {
		t.Fatalf("expected line numbers in gutter, texts: %q", tt.Texts())
	}
	origSize := formatBytes(len(orig))
	if !tt.HasText(origSize) {
		t.Fatalf("expected original size %q beside filename, texts: %q", origSize, tt.Texts())
	}
	if tt.HasText("Unsaved") {
		t.Fatal("did not expect Unsaved badge before edits")
	}

	edited := orig + "\nfunc Warm() int {\n\treturn 42\n}\n"
	sc.SetEditText(edited)
	tt.Frame()
	if !sc.IsDirty() || !tt.HasText("Unsaved") {
		t.Fatalf("expected Unsaved badge after edit, texts: %q", tt.Texts())
	}
	editedSize := formatBytes(len(edited))
	if !tt.HasText(editedSize) {
		t.Fatalf("expected live updated size %q beside filename, texts: %q", editedSize, tt.Texts())
	}
	if !sc.CanUndo() {
		t.Fatal("expected CanUndo true after edit")
	}

	if err := tt.Focus("Files and folders"); err != nil {
		t.Fatal(err)
	}
	tt.Key(0, ui.KeyHome)
	tt.Frame()
	tt.Key(0, ui.KeySpace)
	tt.Frame()
	if !sc.IsDirty() || sc.EditText.Peek() != edited || !sc.CanUndo() {
		t.Fatal("reopening the selected file lost the draft or undo history")
	}

	if err := tt.Click("Undo edit"); err != nil {
		t.Fatalf("click Undo edit: %v", err)
	}
	tt.Frame()
	if sc.EditText.Peek() != orig {
		t.Fatalf("expected Undo to restore original text, got %q", sc.EditText.Peek())
	}
	if tt.HasText("Unsaved") {
		t.Fatal("expected Unsaved badge cleared after undoing back to original")
	}

	sc.SetEditText(edited)
	tt.Frame()

	if err := tt.Click("Cancel edit"); err != nil {
		t.Fatalf("click Cancel edit: %v", err)
	}
	tt.Frame()
	if !tt.HasText("You have unsaved changes in cache.go.") {
		t.Fatalf("expected discard confirmation prompt, texts: %q", tt.Texts())
	}
	if err := tt.Click("Keep editing"); err != nil {
		t.Fatalf("click Keep editing: %v", err)
	}
	tt.Frame()
	if !sc.Editing.Peek() || sc.EditText.Peek() != edited {
		t.Fatal("expected Keep editing to keep buffer open")
	}

	sc.OpenFile("/rillmap/other.go")
	tt.Frame()
	if !tt.HasText("You have unsaved changes in cache.go.") {
		t.Fatalf("expected opening another file while dirty to prompt, texts: %q", tt.Texts())
	}
	if err := tt.Click("Keep editing"); err != nil {
		t.Fatalf("click Keep editing second time: %v", err)
	}
	tt.Frame()

	external := "package tiles\n\nfunc Expire(ttl int) bool {\n\treturn ttl >= 60\n}\n"
	localFS.files["/rillmap/cache.go"] = []byte(external)

	if err := tt.Click("Save file"); err != nil {
		t.Fatalf("click Save file: %v", err)
	}
	waitScreen(t, tt, func() bool { return tt.HasText("cache.go changed on disk since you opened it.") })
	if !tt.HasText("Keep mine") || !tt.HasText("Take theirs") || !tt.HasText("Show both") {
		t.Fatalf("expected all three conflict actions, texts: %q", tt.Texts())
	}

	if err := tt.Click("Show both"); err != nil {
		t.Fatalf("click Show both: %v", err)
	}
	tt.Frame()
	if !tt.HasText("Your version") || !tt.HasText("On disk") {
		t.Fatalf("expected side-by-side comparison panels, texts: %q", tt.Texts())
	}

	if err := tt.Click("Take theirs"); err != nil {
		t.Fatalf("click Take theirs: %v", err)
	}
	tt.Frame()
	if sc.EditText.Peek() != external {
		t.Fatalf("expected Take theirs to load disk content, got %q", sc.EditText.Peek())
	}
	if sc.IsDirty() {
		t.Fatal("expected Take theirs to clear dirty state")
	}

	sc.SetEditText(edited)
	localFS.files["/rillmap/cache.go"] = []byte(external + "// concurrent write\n")
	tt.Frame()
	if err := tt.Click("Save file"); err != nil {
		t.Fatalf("click Save file for Keep mine: %v", err)
	}
	waitScreen(t, tt, func() bool { return tt.HasText("Keep mine") })
	if err := tt.Click("Keep mine"); err != nil {
		t.Fatalf("click Keep mine: %v", err)
	}
	waitScreen(t, tt, func() bool { return !sc.Editing.Peek() && savedCalls == 1 })
	if got := string(localFS.files["/rillmap/cache.go"]); got != edited {
		t.Fatalf("expected Keep mine to overwrite disk file, got %q", got)
	}

	sc.StartEdit()
	sc.SetEditText(edited + "// temp\n")
	tt.Frame()
	sc.OpenFile("/rillmap/other.go")
	tt.Frame()
	if err := tt.Click("Discard changes"); err != nil {
		t.Fatalf("click Discard changes: %v", err)
	}
	waitScreen(t, tt, func() bool { return !sc.Editing.Peek() && sc.Selected.Peek() == "/rillmap/other.go" })
}

func TestInlineEditorTabKeyInsertsLiteralTab(t *testing.T) {
	localFS := &memFS{
		entries: map[string][]proto.FSEntry{"/rillmap": {{Name: "tab.go"}}},
		files:   map[string][]byte{"/rillmap/tab.go": []byte("package p\n")},
	}
	sc := NewScreen(ScreenOptions{
		LocalName: "This Mac",
		OnSaveFile: func(_, _, _, content string, _ bool) (string, string, error) {
			return git.Hash([]byte(content)), "", nil
		},
	})
	sc.Machines.Set([]MachineSource{{Host: "", Label: "This Mac", Root: "/rillmap", FS: localFS}})
	tt := ui.NewTesterWith(func() {
		theme.Apply()
		ui.Current().Root().Style(s.Background(theme.Base), s.TextColor(theme.Text))
		sc.View()
	}, 1180, 820, ui.TesterOptions{Dark: true})
	t.Cleanup(tt.Close)

	sc.OpenFile("/rillmap/tab.go")
	waitScreen(t, tt, func() bool { return tt.HasText("package p") })
	sc.StartEdit()
	tt.Frame()
	if err := tt.Click("Inline file editor"); err != nil {
		t.Fatalf("focus inline editor: %v", err)
	}
	tt.Key(0, ui.KeyTab)
	tt.Frame()
	if !strings.Contains(sc.EditText.Peek(), "\t") {
		t.Fatalf("expected Tab key to insert literal tab, got %q", sc.EditText.Peek())
	}
	_ = fmt.Sprintf("%d", len(sc.EditText.Peek()))
}

func TestConflictDiffShowsChangedLinesAndScrollsRest(t *testing.T) {
	mine := "line1\nline2\nline3\nline4\nconst TTL = 30\nline6\nline7\nline8\nline9\nline10\nfunc Warm() {}\n"
	disk := "line1\nline2\nline3\nline4\nconst TTL = 60\nline6\nline7\nline8\nline9\nline10\n// on disk\n"
	pairs, diffCount := buildConflictPairs(mine, disk, false)
	if diffCount != 4 {
		t.Fatalf("expected 4 changed lines (2 removed + 2 added), got %d", diffCount)
	}
	hasTTL, hasWarm, hasSep := false, false, false
	for _, p := range pairs {
		if p.sep != "" {
			hasSep = true
		}
		if strings.Contains(p.mineText, "TTL = 30") && strings.Contains(p.diskText, "TTL = 60") {
			hasTTL = true
		}
		if strings.Contains(p.mineText, "func Warm()") && strings.Contains(p.diskText, "// on disk") {
			hasWarm = true
		}
	}
	if !hasTTL || !hasWarm || !hasSep {
		t.Fatalf("expected both differing hunks and unchanged separator, got hasTTL=%v hasWarm=%v hasSep=%v", hasTTL, hasWarm, hasSep)
	}
	allPairs, _ := buildConflictPairs(mine, disk, true)
	if len(allPairs) != 11 {
		t.Fatalf("expected all 11 paired lines in showAll mode, got %d", len(allPairs))
	}
}
