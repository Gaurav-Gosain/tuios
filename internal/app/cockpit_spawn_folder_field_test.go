package app

import (
	"strings"
	"testing"

	"github.com/Gaurav-Gosain/tuios/internal/composer"
	"github.com/charmbracelet/x/ansi"
)

// The focused Folder field of the New agent sheet is one row. A path wider
// than the field must show its end, where the cursor is, whatever its
// length: the row once showed only the last wrapped piece of the path, so
// the folder's name was on screen for some lengths and gone for others.
func TestSpawnFocusedFolderFieldShowsTheEndOfALongPath(t *testing.T) {
	m := &OS{}
	l := m.cockpitLook()
	tone := spawnTones(l)
	tail := "/001/other"
	for extra := range 60 {
		path := "/tmp/tuios-e2e-run-" + strings.Repeat("7", extra) + "/TestNewAgentSheetStartsInAChosenFolder" + tail
		ed := composer.New(composer.Options{MaxRows: 1, SingleLine: true})
		ed.SetText(path)
		s := &spawnSheet{field: spFolder, folderEd: ed}
		var c *ckCanvas
		c = c.reset(spawnFolderFieldMax, 1, l.canvas)
		m.spawnInput(c, l, tone, s, spFolder, ed, 0, 0, spawnFolderFieldMax, "The pane's folder", "", true, true, 0)
		row := ansi.Strip(strings.SplitN(c.render(), "\n", 2)[0])
		if !strings.Contains(row, "AChosenFolder"+tail) {
			t.Fatalf("a path of %d characters in the focused field draws %q, want its end %q on screen", len(path), row, "AChosenFolder"+tail)
		}
	}
}
