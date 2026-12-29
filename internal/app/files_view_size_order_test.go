package app

import (
	"encoding/json"
	"slices"
	"testing"
	"time"

	"github.com/Gaurav-Gosain/tuios/internal/config"
	"github.com/Gaurav-Gosain/tuios/internal/session"
)

func TestFilesMarkedMoveSurvivesSizeOrderChange(t *testing.T) {
	m := &OS{Settings: config.Global}
	m.explorer.open = true
	s := m.newFilesSide("red")
	m.filesTabCur().sides[0] = s
	list := fileListing{Dir: "/in", Entries: []fileEntry{{Name: "alpha"}, {Name: "beta"}, {Name: "delta"}}}
	show := func(a, b int64) {
		m.HandleFilesList(filesListMsg{id: s.id, gen: s.gen, l: list, infos: []session.FileInfo{{Size: a}, {Size: b}, {Size: 1}}})
	}
	var got []string
	m.transfers.call = func(verb string, p map[string]any, _ time.Duration) (json.RawMessage, error) {
		if verb != "file-rename" || p["host"] != "red" {
			t.Fatalf("unexpected request %s %v", verb, p)
		}
		got = append(got, p["from"].(string)+" to "+p["to"].(string))
		return nil, nil
	}
	show(30, 20)
	m.FilesAction(config.ActionFilesSort)
	m.FilesAction(config.ActionFilesMark)
	m.FilesAction(config.ActionFilesMark)
	m.FilesAction(config.ActionFilesMove)
	m.FilesPromptType("/ou")
	show(10, 20)
	if names := filesNames(filesTargets(s)); !slices.Equal(names, []string{"beta", "alpha"}) {
		t.Fatal(names)
	}
	m.FilesPromptType("t")
	if cmd := m.FilesPromptSubmit(); cmd != nil {
		cmd()
	}
	t.Logf("after size refresh: %v", got)
	slices.Sort(got)
	if !slices.Equal(got, []string{"/in/alpha to /out/alpha", "/in/beta to /out/beta"}) {
		t.Fatalf("expected both original moves, got %v", got)
	}
}
