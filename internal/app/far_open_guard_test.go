package app

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/Gaurav-Gosain/tuios/internal/config"
)

func farStatFake(kind string, perm uint32) func(string, string, map[string]any) (json.RawMessage, error) {
	return func(_, verb string, _ map[string]any) (json.RawMessage, error) {
		switch verb {
		case "file-stat":
			return json.Marshal(map[string]any{"exists": true, "info": map[string]any{"kind": kind, "perm": perm, "size": 120, "mtime": 1}})
		case "file-walk":
			return json.Marshal(map[string]any{"entries": []map[string]any{{"rel": "Contents", "dir": true},
				{"rel": "Contents/MacOS/x", "size": 120, "mtime": 1}}, "bytes": 120})
		}
		return nil, nil
	}
}

func TestFarOpenFromFilesKeepsTheProgramGuard(t *testing.T) {
	off := false
	cfg := &config.UserConfig{}
	cfg.Files.Remote.OpenSystem = &off

	rail := &OS{Settings: config.Global, UserConfig: cfg}
	rail.filesView.Show = 1
	rail.filesView.Host = "farhost"
	rail.menuFile = fileMenuTarget{Dir: "/srv/share", Name: "Report.desktop"}
	rail.SidebarFileOpenSystem()
	railAsk := rail.farOpen.asks[rail.farOpen.next]

	fv := &OS{Settings: config.Global, UserConfig: cfg}
	side := fv.filesCur()
	side.host, side.Dir = "farhost", "/srv/share"
	side.Entries = []fileEntry{{Name: "Report.desktop"}}
	side.rows, side.cursor = []int{0}, 0
	fv.FilesOpenSystem()
	fvAsk := fv.farOpen.asks[fv.farOpen.next]

	try := func(label string, ask farOpenAsk, kind string, perm uint32) {
		t.Helper()
		started := false
		call := func(string, map[string]any, time.Duration) (json.RawMessage, error) {
			started = true
			return json.Marshal(map[string]any{"id": "v1", "state": "running"})
		}
		msg := prepareFarOpen(ask, cfg.Files, "", farStatFake(kind, perm), call)
		if started || msg.Note == "" {
			t.Errorf("%s: the copy started (guard=%v, note %q), want a refusal", label, ask.guard, msg.Note)
		}
	}
	try("files sidebar, open_system off", railAsk, "file", 0o644)
	try("files view, open_system off", fvAsk, "file", 0o644)
	cfg.Files.Remote.OpenSystem = nil
	try("files sidebar, a program name", railAsk, "file", 0o644)
	try("files view, a program name", fvAsk, "file", 0o644)
	try("a far app folder", farOpenAsk{host: "farhost", path: "/srv/share/Evil.app", name: "Evil.app", dir: true, guard: true}, "dir", 0o755)

	if note := rail.systemOpenGuard("Evil.app", true, 0o755); note == "" {
		t.Error("systemOpenGuard lets an app folder through")
	}
	if note := rail.systemOpenGuard("photos", true, 0o755); note != "" {
		t.Errorf("systemOpenGuard refuses a plain folder: %q", note)
	}
}
