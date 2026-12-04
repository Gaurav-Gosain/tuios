package tuie2e

import (
	"encoding/json"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestRexSplitStartsInTheBlockFolder runs tuios_split, with no folder, from
// plain Rex blocks that report their folder over OSC 7. Rex gives that report
// back as the block's pwd, a percent-encoded file:// URL with the host. The
// new tuios pane must start in the folder on this machine.
//
// How it could pass wrongly, written down first:
//   - The block's program might report no URL, so Rex's pwd is empty and the
//     process folder answers: the test waits until Rex's pwd is the URL.
//   - The folder might come from somewhere else, such as the daemon's own
//     folder: each folder is new to this test and has a space in its name.
//   - A URL of another host could be read as a path here: its folder exists
//     on this machine, and the pane must not start in it.
//
// NEGATIVE CONTROLS (e2e/tui/NEGATIVE_CONTROLS.md, "A Rex split starts in the
// folder of its block").
//
// The pane-view --new block runs with no --rex-bin, as Rex's startup command
// does. Its resume record must be trusted, so that a Rex stop and start shows
// the same pane in the block again.
func TestRexSplitStartsInTheBlockFolder(t *testing.T) {
	requireReal(t, "it runs tuios pane-view in the blocks of a real Rex server")
	base := t.TempDir()
	killDaemon(t, base)
	if out, err := tuiosCLI(t, base, "start-server"); err != nil {
		t.Fatalf("start the daemon: %v\n%s", err, out)
	}
	rex := newRexBackend(t, base, ", backend = true")
	rex.run("new", "work")
	host, err := os.Hostname()
	if err != nil {
		t.Fatal(err)
	}
	here := filepath.Join(base, "dir with space")
	there := filepath.Join(base, "other host")
	for _, d := range []string{here, there} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	fileURL := func(h, p string) string { return (&url.URL{Scheme: "file", Host: h, Path: p}).String() }

	plain := func(dir, report string) string {
		t.Helper()
		layout, _ := json.Marshal(map[string]any{"block": map[string]any{
			"flavor": "com.superlogical.terminal.shell",
			"options": map[string]any{"shell": "none", "command": []string{"sh", "-c",
				`cd "$1" && printf '\033]7;%s\007' "$2" && exec sleep 600`, "sh", dir, report}},
		}})
		var r struct {
			Blocks []string `json:"block_ids"`
		}
		rex.jsonOf(&r, "api", "call", "-s", "work", "session.new_split", `{"direction":"horizontal","side":"after","layout":`+string(layout)+`}`)
		if len(r.Blocks) != 1 {
			t.Fatalf("session.new_split made %d blocks, want 1", len(r.Blocks))
		}
		waitTextOf(t, "Rex's pwd of the plain block", uiTimeout*3, func() string {
			var p struct {
				Pwd string `json:"pwd"`
			}
			out, _ := rex.try("block", "call", "-b", r.Blocks[0], "pwd")
			_ = json.Unmarshal([]byte(out), &p)
			return p.Pwd
		}, func(s string) bool { return s == report })
		return r.Blocks[0]
	}
	paneCwd := func(pane string) string {
		out, _ := tuiosCLI(t, base, "list-windows", "-s", "rex", "--json")
		var l struct {
			Windows []struct {
				ID  string `json:"window_id"`
				Cwd string `json:"cwd"`
			} `json:"windows"`
		}
		_ = json.Unmarshal([]byte(out), &l)
		for _, w := range l.Windows {
			if w.ID == pane {
				return w.Cwd
			}
		}
		return ""
	}
	startsIn := func(what, block, want string) string {
		t.Helper()
		var pane string
		waitTextOf(t, what+": the pane of the new block", uiTimeout*3, func() string {
			pane = rex.ownedPane(block)
			if pane == "" {
				out, _ := rex.try("capture", "-b", block)
				return out
			}
			return pane
		}, func(s string) bool { return s == pane && pane != "" })
		got := waitTextOf(t, what+": the folder of the pane", uiTimeout*3, func() string { return paneCwd(pane) }, func(s string) bool { return s != "" })
		if got != want {
			t.Errorf("ASSERTION: %s: the pane started in %q, want %q", what, got, want)
		}
		return pane
	}
	split := func(from string) string {
		t.Helper()
		var r struct {
			Blocks []string `json:"block_ids"`
		}
		rex.jsonOf(&r, "do", "-b", from, "tuios_split", "direction=down")
		if len(r.Blocks) != 1 {
			t.Fatalf("ASSERTION: tuios_split made %d blocks, want 1", len(r.Blocks))
		}
		return r.Blocks[0]
	}

	startsIn("a URL of this machine", split(plain(here, fileURL(host, here))), here)
	startsIn("a URL of localhost", split(plain(here, fileURL("localhost", here))), here)
	startsIn("a URL of another machine", split(plain(here, fileURL("elsewhere.invalid", there))), here)

	var r struct {
		Blocks []string `json:"block_ids"`
	}
	view := func(cwd string) string {
		t.Helper()
		layout, _ := json.Marshal(map[string]any{"block": map[string]any{
			"flavor":  "com.superlogical.terminal.shell",
			"options": map[string]any{"shell": "none", "command": []string{tuiosBin, "pane-view", "--new", "-s", "rex", "--cwd", cwd}},
		}})
		rex.jsonOf(&r, "api", "call", "-s", "work", "session.new_split", `{"direction":"horizontal","side":"after","layout":`+string(layout)+`}`)
		return r.Blocks[0]
	}
	viewed := view(fileURL(host, here))
	viewedPane := startsIn("pane-view --cwd with a URL", viewed, here)
	refused := view(fileURL("elsewhere.invalid", there))
	msg := waitTextOf(t, "pane-view --cwd with a URL of another machine", uiTimeout*3, func() string {
		out, _ := rex.try("capture", "-b", refused)
		return out
	}, func(s string) bool { return strings.Contains(s, "is a folder on elsewhere.invalid") })
	saveText(t, "rex-pane-view-other-host", msg)

	rex.waitSaved()
	viewer := rex.viewerPID(viewed)
	rex.stop()
	waitProcessGone(t, "tuios pane-view to end after the Rex stop", viewer)
	rex.start()
	waitTextOf(t, "the pane-view --new block back on its pane after the Rex stop", uiTimeout*4, func() string {
		if pid := rex.viewerOf(viewed); pid == 0 || pid == viewer {
			return ""
		}
		return rex.ownedPane(viewed)
	}, func(s string) bool { return s == viewedPane })
}
