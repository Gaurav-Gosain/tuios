package tuie2e

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"
	"unicode/utf8"
)

// TestRexRailViewParity runs tuios rail-view in a block of a real Rex server
// beside a tuios client, with the same config, and a second scratch daemon
// as the host build. The rail-view shows every section the tuios rail
// shows, and each row acts in Rex:
//
//   - A session of another machine opens its pane in a block that runs
//     pane-view through the host link, and a second click focuses it.
//   - A session of this machine opens its panes in a new tab, and a second
//     click opens no block.
//   - The files section lists the folder of the focused block, and a click
//     on a file opens it in the editor in a new block.
//   - Enter on the session under the cursor shows it, as a click does.
//
// How it could pass wrongly, written down first:
//   - The remote block could show a local pane: the far pane holds a marker
//     typed into it on the host only, and the block must show it.
//   - The second click could open a block that Rex then closes: the count of
//     placed blocks must stay the same for a while after the click.
//   - The files section could list the folder rail-view started in: the
//     focused block starts in a folder of its own, with a file only it has.
//   - The editor block could be any new block: it must show the text of the
//     file.
//
// NEGATIVE CONTROLS (e2e/tui/NEGATIVE_CONTROLS.md, "The Rex rail is the tuios
// rail"): without the host groups in the rail-view tree there is no row
// build; with the files section left out there is no file to click; without
// the pane-view scan of the blocks the second click on far opens a second
// block.
func TestRexRailViewParity(t *testing.T) {
	requireReal(t, "it runs tuios rail-view in a block of a real Rex server")
	base, far := t.TempDir(), t.TempDir()
	killDaemon(t, base)
	killDaemon(t, far)
	if out, err := tuiosCLI(t, far, "new", "far", "--detach"); err != nil {
		t.Fatalf("new far on the host: %v\n%s", err, out)
	}

	ssh := filepath.Join(t.TempDir(), "fake-ssh")
	script := "#!/bin/sh\n" +
		"while [ $# -gt 0 ]; do\n" +
		"  case \"$1\" in\n" +
		"    -o) shift 2 ;;\n" +
		"    --) shift; break ;;\n" +
		"    -*) shift ;;\n" +
		"    *) break ;;\n" +
		"  esac\n" +
		"done\n" +
		"shift\n"
	for _, key := range xdgKeys {
		script += "export " + key + "=" + xdgDir(far, key) + "\n"
	}
	script += "exec /bin/sh -c \"$*\"\n"
	if err := os.WriteFile(ssh, []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("TUIOS_SSH", ssh)
	pinPreV080Looks(t, base)
	cfg := filepath.Join(xdgDir(base, "XDG_CONFIG_HOME"), "tuios", "config.toml")
	old, _ := os.ReadFile(cfg)
	if i := strings.Index(string(old), "[appearance.sidebar]"); i >= 0 {
		if j := strings.Index(string(old)[i:], "enabled = false"); j >= 0 {
			old = []byte(string(old)[:i+j] + "enabled = true" + string(old)[i+j+len("enabled = false"):])
		}
	}
	hosts := "\n[hosts.build]\naddr = \"someone@buildbox\"\ncommand = \"" + tuiosBin + "\"\nconnect_timeout = 5\n"
	if err := os.WriteFile(cfg, append(old, hosts...), 0o600); err != nil {
		t.Fatal(err)
	}
	if out, err := tuiosCLI(t, base, "start-server"); err != nil {
		t.Fatalf("start the daemon: %v\n%s", err, out)
	}
	if out, err := tuiosCLI(t, base, "new", "side", "--detach"); err != nil {
		t.Fatalf("new side: %v\n%s", err, out)
	}

	home := filepath.Join(base, "work")
	if err := os.MkdirAll(home, 0o755); err != nil {
		t.Fatal(err)
	}
	note := "rail-note-" + strconv.Itoa(6*7)
	if err := os.WriteFile(filepath.Join(home, "rail-note.txt"), []byte(note+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Setenv("EDITOR", "tail -f")
	rex := newRexBackend(t, base, ", backend = true")
	rex.run("new", "work")

	var split struct {
		Blocks []string `json:"block_ids"`
	}
	rex.jsonOf(&split, "do", "-s", "work", "tuios_split", "direction=right", "folder="+home)
	if len(split.Blocks) != 1 {
		t.Fatalf("ASSERTION: tuios_split made %d blocks, want 1", len(split.Blocks))
	}
	main := split.Blocks[0]
	var sess struct {
		Results []struct {
			Target struct {
				Session string `json:"session_id"`
			} `json:"target"`
		} `json:"results"`
	}
	rex.jsonOf(&sess, "api", "call", "target.resolve", `{"kinds":["session"],"queries":["`+main+`"]}`)
	if len(sess.Results) == 0 {
		t.Fatalf("rex could not resolve the session of the split")
	}
	sid := sess.Results[0].Target.Session

	var tui struct {
		Blocks []string `json:"block_ids"`
	}
	rex.jsonOf(&tui, "run", "-s", "work", "--json", "--focus=false", "--shell=none", "--", tuiosBin, "attach", "side")
	var rv struct {
		Blocks []string `json:"block_ids"`
	}
	rex.jsonOf(&rv, "do", "-b", main, "tuios_rail_view", "ratio=0.4")
	if len(rv.Blocks) != 1 {
		t.Fatalf("ASSERTION: tuios_rail_view made %d blocks, want 1", len(rv.Blocks))
	}
	rail := rv.Blocks[0]
	rex.run("focus", main)

	capture := func(b string) string {
		out, _ := rex.try("capture", "-b", b)
		return out
	}
	railText := func() string { return capture(rail) }
	headers := []string{"sessions", "terminals", "files"}
	hasHeaders := func(s string) bool {
		for _, h := range headers {
			if !strings.Contains(s, " "+h) {
				return false
			}
		}
		return true
	}
	got := waitTextOf(t, "the rail-view shows the sections, the host build and the folder of the focused block", uiTimeout*3, railText, func(s string) bool {
		return hasHeaders(s) && strings.Contains(s, "build") && strings.Contains(s, "far") && strings.Contains(s, "rail-note.txt")
	})
	tuiText := waitTextOf(t, "the tuios client shows its rail", uiTimeout*3, func() string { return capture(tui.Blocks[0]) }, hasHeaders)
	saveText(t, "rex-rail-parity-rail", got)
	saveText(t, "rex-rail-parity-tui", tuiText)
	rex.saveRexFrame("rex-rail-parity", rail, tui.Blocks[0])

	at := func(label string) (int, int, bool) {
		for y, line := range strings.Split(strings.TrimRight(railText(), "\n"), "\n") {
			for x := 0; x+len(label) <= len(line); x++ {
				if line[x:x+len(label)] != label || (x > 0 && line[x-1] != ' ') || (x+len(label) < len(line) && line[x+len(label)] != ' ') {
					continue
				}
				return utf8.RuneCountInString(line[:x]), y, true
			}
		}
		return 0, 0, false
	}
	click := func(label string) {
		t.Helper()
		x, y, ok := at(label)
		if !ok {
			t.Fatalf("no row %q in the rail:\n%s", label, railText())
		}
		for _, action := range []string{"press", "release"} {
			rex.run("api", "call", "block.event", `{"session_id":"`+sid+`","block_id":"`+rail+`","event":{"type":"mouse","payload":{"action":"`+action+`","button":"left","x":`+strconv.Itoa(x)+`,"y":`+strconv.Itoa(y)+`}}}`)
		}
	}
	type blk struct {
		ID    string `json:"block_id"`
		Place string `json:"placement"`
	}
	placed := func() []string {
		var ids []string
		var list struct {
			Sessions []struct {
				ID string `json:"session_id"`
			} `json:"sessions"`
		}
		rex.jsonOf(&list, "api", "call", "session.list", "{}")
		for _, s := range list.Sessions {
			var l struct {
				Blocks []blk `json:"blocks"`
			}
			rex.jsonOf(&l, "api", "call", "session.list_blocks", `{"session_id":"`+s.ID+`"}`)
			for _, b := range l.Blocks {
				if b.Place == "placed" {
					ids = append(ids, b.ID)
				}
			}
		}
		return ids
	}
	focused := func() string {
		var v struct {
			Active  string `json:"active_window_id"`
			Windows []struct {
				ID      string `json:"window_id"`
				Focused string `json:"focused_block_id"`
			} `json:"windows"`
		}
		rex.jsonOf(&v, "api", "call", "session.view", `{"session_id":"`+sid+`"}`)
		for _, w := range v.Windows {
			if w.ID == v.Active {
				return w.Focused
			}
		}
		return ""
	}
	newBlock := func(known []string, what string, has func(string) bool) string {
		t.Helper()
		var found string
		waitTextOf(t, what, uiTimeout*3, func() string {
			for _, b := range placed() {
				if !slices.Contains(known, b) && has(capture(b)) {
					found = b
				}
			}
			return railText()
		}, func(string) bool { return found != "" })
		return found
	}
	noNewBlock := func(known []string, what string) {
		t.Helper()
		stayTrue(t, what, 2*time.Second, func() (bool, string) {
			now := placed()
			return len(now) == len(known), strconv.Itoa(len(now)-len(known)) + " new blocks\n" + railText()
		})
	}

	rex.run("focus", tui.Blocks[0])
	waitTextOf(t, "the focus on the tuios client", uiTimeout*3, focused, func(s string) bool { return s == tui.Blocks[0] })
	known := placed()
	rex.run("send-key", "-b", rail, "enter")
	waitTextOf(t, "enter on the session rex under the cursor focuses the block that shows its pane", uiTimeout*3, focused, func(s string) bool { return s == main })
	noNewBlock(known, "enter on a shown session opens no block")

	farMark := "far-" + strconv.Itoa(6*7)
	if out, err := tuiosCLI(t, far, "send-text", "-s", "far", "echo "+farMark+"\n"); err != nil {
		t.Fatalf("send-text on the host: %v\n%s", err, out)
	}
	known = placed()
	click("far")
	farBlock := newBlock(known, "a click on far shows the pane of the host in a new block", func(s string) bool { return strings.Contains(s, farMark) })
	var proc struct {
		Child struct {
			PID int `json:"pid"`
		} `json:"child"`
	}
	rex.jsonOf(&proc, "block", "call", "-b", farBlock, "process")
	if argv, _ := os.ReadFile("/proc/" + strconv.Itoa(proc.Child.PID) + "/cmdline"); !strings.Contains(string(argv), "build:far") {
		t.Errorf("ASSERTION: the block of far does not run pane-view -s build:far: %q", argv)
	}
	rex.run("focus", main)
	known = placed()
	click("far")
	waitTextOf(t, "a second click on far focuses its block", uiTimeout*3, func() string {
		var v struct {
			Windows []struct {
				Focused string `json:"focused_block_id"`
			} `json:"windows"`
		}
		_ = json.Unmarshal([]byte(func() string { o, _ := rex.try("api", "call", "session.view", `{"session_id":"`+sid+`"}`); return o }()), &v)
		for _, w := range v.Windows {
			if w.Focused == farBlock {
				return farBlock
			}
		}
		return ""
	}, func(s string) bool { return s == farBlock })
	noNewBlock(known, "the second click on far opens no block")

	sideMark := "side-" + strconv.Itoa(6*7)
	if out, err := tuiosCLI(t, base, "send-text", "-s", "side", "echo "+sideMark+"\n"); err != nil {
		t.Fatalf("send-text side: %v\n%s", err, out)
	}
	rex.run("focus", main)
	known = placed()
	click("side")
	newBlock(known, "a click on side shows its pane in a new block", func(s string) bool { return strings.Contains(s, sideMark) })
	rex.run("focus", main)
	known = placed()
	click("side")
	noNewBlock(known, "the second click on side opens no block")

	rex.run("focus", main)
	waitTextOf(t, "the files section lists the folder of the focused block", uiTimeout*3, railText, func(s string) bool { return strings.Contains(s, "rail-note.txt") })
	known = placed()
	click("rail-note.txt")
	editor := newBlock(known, "a click on rail-note.txt opens it in the editor in a new block", func(s string) bool { return strings.Contains(s, note) })
	rex.saveRexFrame("rex-rail-parity-file", rail, editor)

}
