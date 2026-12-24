package app

import (
	"strings"
	"testing"

	"github.com/Gaurav-Gosain/tuios/internal/dockengine"
	"github.com/Gaurav-Gosain/tuios/internal/session"
)

const (
	hostileName = "EVIL\x1b]0;title\x07\x1b[2J\xc2\x9b"
	controls    = "\x07\xc2\x9b"
)

func sentFrom(t *testing.T, in, out any) {
	t.Helper()
	m, err := session.NewMessage(session.MsgPluginUI, in)
	if err != nil {
		t.Fatal(err)
	}
	if err := m.ParsePayload(out); err != nil {
		t.Fatal(err)
	}
}

// TestAFileNameDrawsNoControlCharacters: the name of a file stays raw on its
// way from the daemon, because the client opens the file with it. Each place
// that draws the name drops the control characters.
func TestAFileNameDrawsNoControlCharacters(t *testing.T) {
	var sent session.DirListingPayload
	sentFrom(t, &session.DirListingPayload{Dir: "/src/" + hostileName, Entries: []session.DirEntry{{Name: hostileName}}}, &sent)
	name, dir := sent.Entries[0].Name, sent.Dir
	if name != hostileName {
		t.Fatalf("the client cannot open the file by the name %q", name)
	}
	m := sidebarTestOS(t, 120, 40, "left")
	pal := m.overlayUI()
	picker := &pathPicker{windowID: m.Windows[0].ID, dir: dir, visible: true, loaded: true, entries: []fileEntry{{Name: name}}, matches: []int{0}, rowIdx: []int{0}}
	prompt := func(p filePromptState) string {
		m.filePrompt = p
		s, _, _ := m.renderFileDialog()
		return s
	}
	drawn := map[string]string{
		"a row of the sidebar":       m.sidebarFileRow(fileRowSpec{Kind: sidebarRowFileEntry, Name: name}, 60, pal, sidebarRowState{}),
		"a row of the tree":          m.sidebarFileTreeRow(fileRowSpec{Kind: sidebarRowFileEntry, Name: name, Tree: true}, 60, pal, sidebarRowState{}),
		"a row of the path picker":   m.pathPickerRow(picker, 0, 60, pal),
		"the title of the picker":    m.pathPickerTitle(picker, 60),
		"a row of the file search":   paletteRow(CommandPaletteItem{Name: name, Category: "Files"}, true, pal, 60, 0),
		"the question before delete": prompt(filePromptState{Kind: filePromptConfirm, Dir: dir, Paths: []string{dir + "/" + name}}),
		"the rename prompt":          prompt(filePromptState{Kind: filePromptRename, Dir: dir, Target: name}),
		"the prompt for a new file":  prompt(filePromptState{Kind: filePromptCreate, Dir: dir}),
	}
	for what, s := range drawn {
		if !strings.Contains(s, "EVIL") {
			t.Errorf("%s does not show the name: %q", what, s)
		}
		if strings.Contains(s, "\x1b]") || strings.Contains(s, "\x1b[2J") || strings.ContainsAny(s, controls) {
			t.Errorf("%s draws control characters: %q", what, s)
		}
	}
	for what, row := range map[string]func(fileRowSpec) string{
		"the sidebar": func(r fileRowSpec) string { return m.sidebarFileRow(r, 60, pal, sidebarRowState{}) },
		"the tree":    func(r fileRowSpec) string { return m.sidebarFileTreeRow(r, 60, pal, sidebarRowState{}) },
	} {
		if s := row(fileRowSpec{Kind: sidebarRowFileEntry, Name: controls}); strings.ContainsAny(s, controls) || !strings.Contains(s, "?") {
			t.Errorf("%s draws a name of control characters as %q", what, s)
		}
	}
}

// TestAPluginCellKeepsItsColor: a plugin can color its cell. The colors reach
// the dock, and no other sequence does.
func TestAPluginCellKeepsItsColor(t *testing.T) {
	const text = "\x1b[31mred\x1b[0m ok\x1b]0;title\x07\x1b[2J"
	var out session.PluginUIPayload
	sentFrom(t, &session.PluginUIPayload{Cells: []session.PluginCell{{Plugin: "p", ID: "c", Text: text}}}, &out)
	m := sidebarTestOS(t, 120, 40, "left")
	m.handlePluginUI(out)
	got := m.pluginCells[pluginCellName(out.Cells[0])].Text
	if got != dockengine.Sanitize(text) || !strings.HasPrefix(got, "\x1b[31mred\x1b[0m") {
		t.Errorf("the dock shows %q", got)
	}
	if strings.Contains(got, "\x1b]") || strings.Contains(got, "\x1b[2J") {
		t.Errorf("the dock shows more than colors: %q", got)
	}
}
