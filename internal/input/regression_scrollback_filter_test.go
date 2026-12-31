package input

import (
	"testing"

	"github.com/Gaurav-Gosain/tuios/internal/app"
	"github.com/Gaurav-Gosain/tuios/internal/scrollback"
)

func TestEmptyScrollbackSearchRestoresAllCommands(t *testing.T) {
	b := scrollback.NewBrowser([]scrollback.CommandBlock{{Command: "abc"}, {Command: "xyz"}})
	o := &app.OS{ShowScrollbackBrowser: true, ScrollbackBrowser: b}
	for _, k := range []string{"/", "a", "enter"} {
		HandleScrollbackBrowserKey(multiKey(k), o)
	}
	if len(b.FilteredIdx) != 1 {
		t.Fatal("Expected one match.")
	}
	HandleScrollbackBrowserKey(multiKey("/"), o)
	HandleScrollbackBrowserKey(multiKey("enter"), o)
	if len(b.FilteredIdx) != 2 || b.Search.String() != "" {
		t.Fatal("The empty search did not restore both commands.")
	}
}
