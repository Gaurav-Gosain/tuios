package tuie2e

import (
	"encoding/json"
	"os/exec"
	"slices"
	"strings"
	"testing"
)

// TestRexPrefixKeys: setup{ keys = "prefix" } puts every key of tuios's
// prefix map in Rex's tuios key mode, and each key runs the same tuios
// action. In a block that shows a tuios pane, the keys that Rex has its own
// form of run in Rex: a split opens a new block with a new tuios pane, and
// paste_buffer pastes a tuios paste buffer. tuios_paste_buffer pastes into
// any Rex block.
//
// How it could pass wrongly, written down first:
//   - The mode could hold a few keys only: every action of the prefix map, as
//     tuios keybinds list --json gives it, must be bound in the mode.
//   - Rex could refuse a key that the stub accepts: the keys load in a real
//     Rex server, and tuios_check must report no prefix_note.
//   - A key could run in the wrong place: split_vertical in a plain Rex shell
//     must open nothing, and the same key in a tuios block must open a new
//     block with a new pane.
//   - A paste could show text the test typed itself: the buffer holds a sum
//     that only the shell works out.
//   - The plain Rex shell must keep the focus in its own session: the backend
//     block is split in another session, since tuios_split focuses it.
//
// NEGATIVE CONTROL: with keys = "suggested", no key of the mode runs
// tuios_key. With M.native.split_vertical removed, tuios_key in the backend
// block fails with "no tuios client shows the session rex", and no pane is
// added.
func TestRexPrefixKeys(t *testing.T) {
	requireReal(t, "it loads the keys in a real Rex server and runs them in its blocks")
	if _, err := exec.LookPath("rex"); err != nil {
		t.Skip("rex is not on PATH")
	}
	base := t.TempDir()
	killDaemon(t, base)
	if out, err := tuiosCLI(t, base, "start-server"); err != nil {
		t.Fatalf("start the daemon: %v\n%s", err, out)
	}

	out, err := tuiosCLI(t, base, "keybinds", "list", "--json")
	var rows []struct {
		Scope  string   `json:"scope"`
		Chord  string   `json:"chord"`
		Action string   `json:"action"`
		Keys   []string `json:"keys"`
	}
	if err != nil || json.Unmarshal([]byte(out), &rows) != nil {
		t.Fatalf("keybinds list --json: %v\n%s", err, out)
	}
	want := map[string]bool{}
	opens := map[string]bool{}
	for _, r := range rows {
		if strings.HasPrefix(r.Scope, "prefix.") && strings.HasPrefix(r.Chord, "ctrl+b ") {
			opens[r.Action] = false
			for _, o := range rows {
				if o.Scope == "prefix" && len(o.Keys) > 0 && o.Keys[0] == r.Chord {
					opens[o.Action] = true
				}
			}
		}
	}
	for _, r := range rows {
		in := r.Scope == "prefix" || (strings.HasPrefix(r.Scope, "prefix.") && strings.HasPrefix(r.Chord, "ctrl+b "))
		if in && r.Action != "" && r.Action != "prefix_cancel" && r.Action != "prefix_exit_mode" && !opens[r.Action] {
			want[r.Action] = true
		}
	}
	if len(want) < 100 {
		t.Fatalf("tuios lists %d prefix actions, so the list was not read", len(want))
	}

	keymap := func(r *rexBackend) map[string]string {
		got := map[string]string{}
		km := r.run("keymap")
		for l := range strings.SplitSeq(km, "\n") {
			f := strings.Fields(l)
			if len(f) < 3 || !strings.HasPrefix(f[0], "tuios/") {
				continue
			}
			i := slices.Index(f, "tuios_key")
			if i > 0 && i+1 < len(f) {
				var args struct {
					Action string `json:"action"`
				}
				if json.Unmarshal([]byte(f[i+1]), &args) == nil {
					got[strings.Join(f[:i], " ")] = args.Action
				}
			}
		}
		return got
	}

	t.Run("suggested keys hold no prefix map", func(t *testing.T) {
		r := newRexBackend(t, base, ", keys = \"suggested\"")
		if got := keymap(r); len(got) != 0 {
			t.Errorf("ASSERTION: keys = suggested bound tuios_key: %v", got)
		}
	})

	rex := newRexBackend(t, base, ", backend = true, keys = \"prefix\"")
	bound := keymap(rex)
	saveText(t, "rex-keymap", rex.run("keymap"))
	actions := map[string]bool{}
	for _, a := range bound {
		actions[a] = true
	}
	for a := range want {
		if !actions[a] {
			t.Errorf("ASSERTION: the tuios mode does not bind the prefix action %s", a)
		}
	}
	for key, action := range map[string]string{
		"tuios/c": "new_window", "tuios/shift+3": "choose_buffer", "tuios/[": "prefix_selection",
		"tuios/z": "prefix_fullscreen", "tuios/t x": "close_window", "tuios/w 2": "workspace_prefix_switch_2",
	} {
		if bound[key] != action {
			t.Errorf("ASSERTION: %s runs %q, want %s", key, bound[key], action)
		}
	}
	if _, ok := bound["tuios/t"]; ok {
		t.Errorf("ASSERTION: tuios/t is bound, so it hides the sequences of the window map")
	}

	rex.run("new", "plain")
	var check struct {
		PrefixKeys int    `json:"prefix_keys"`
		PrefixNote string `json:"prefix_note"`
	}
	rex.jsonOf(&check, "do", "-s", "plain", "tuios_check")
	if check.PrefixNote != "" || check.PrefixKeys != len(bound) {
		t.Errorf("ASSERTION: tuios_check says %d prefix keys (Rex shows %d), note %q", check.PrefixKeys, len(bound), check.PrefixNote)
	}

	var split struct {
		Blocks []string `json:"block_ids"`
	}
	rex.run("new", "work")
	rex.jsonOf(&split, "do", "-s", "work", "tuios_split", "direction=right", "folder="+base)
	if len(split.Blocks) != 1 {
		t.Fatalf("tuios_split made %d blocks, want 1", len(split.Blocks))
	}
	block := split.Blocks[0]
	var pane string
	waitTextOf(t, "the backend block's pane", uiTimeout*3, func() string {
		pane = rex.ownedPane(block)
		return pane
	}, func(s string) bool { return s != "" && backendPanes(t, base)[s] })
	paneText := func() string {
		out, _ := tuiosCLI(t, base, "capture-pane", "-s", "rex", "-w", pane)
		return out
	}
	waitTextOf(t, "the shell prompt in the pane", uiTimeout*3, paneText, func(s string) bool { return strings.Contains(s, "$") })

	t.Run("a split key in a plain Rex shell opens nothing", func(t *testing.T) {
		before := len(backendPanes(t, base))
		out, err := rex.try("do", "-s", "plain", "tuios_key", "action=split_vertical")
		saveText(t, "plain-split", out)
		if err == nil {
			t.Errorf("ASSERTION: split_vertical ran in a plain Rex shell: %s", out)
		}
		if got := len(backendPanes(t, base)); got != before {
			t.Errorf("ASSERTION: split_vertical in a plain Rex shell made a pane: %d, then %d", before, got)
		}
	})

	t.Run("a split key in a tuios block opens a block with a new pane", func(t *testing.T) {
		before := backendPanes(t, base)
		var res struct {
			Blocks []string `json:"block_ids"`
		}
		rex.jsonOf(&res, "do", "-b", block, "tuios_key", "action=split_vertical")
		if len(res.Blocks) != 1 {
			t.Fatalf("ASSERTION: split_vertical made %d blocks, want 1", len(res.Blocks))
		}
		waitTextOf(t, "a new pane behind the new block", uiTimeout*3, func() string {
			return rex.ownedPane(res.Blocks[0])
		}, func(s string) bool { return s != "" && !before[s] && backendPanes(t, base)[s] })
	})

	t.Run("a key with a Rex app action names it", func(t *testing.T) {
		out, err := rex.try("do", "-b", block, "tuios_key", "action=prefix_fullscreen")
		saveText(t, "fullscreen", out)
		if err == nil || !strings.Contains(out, "pane.zoom") {
			t.Errorf("ASSERTION: prefix_fullscreen in a tuios block did not go to pane.zoom: %v\n%s", err, out)
		}
		out, _ = rex.try("do", "-s", "plain", "tuios_key", "action=prefix_fullscreen")
		if strings.Contains(out, "pane.zoom") {
			t.Errorf("ASSERTION: prefix_fullscreen in a plain Rex shell went to pane.zoom: %s", out)
		}
	})

	t.Run("paste buffers", func(t *testing.T) {
		for _, args := range [][]string{{"set-buffer", "echo PASTE-$((6*7))\n"}, {"set-buffer", "-b", "rexpaste", "echo NAMED-$((5*5))\n"}} {
			if out, err := tuiosCLI(t, base, args...); err != nil {
				t.Fatalf("%s: %v\n%s", strings.Join(args, " "), err, out)
			}
		}
		if out, err := rex.try("do", "-b", block, "tuios_paste_buffer", "buffer=nobuffer"); err == nil {
			t.Errorf("ASSERTION: a buffer that does not exist pasted: %s", out)
		}
		rex.run("do", "-b", block, "tuios_key", "action=paste_buffer")
		waitTextOf(t, "the pasted command in the tuios pane", uiTimeout*3, paneText, func(s string) bool { return strings.Contains(s, "echo PASTE-$((6*7))") })
		if out, err := tuiosCLI(t, base, "send-text", "-s", "rex", "-w", pane, "\r"); err != nil {
			t.Fatalf("send-text: %v\n%s", err, out)
		}
		waitTextOf(t, "the pasted command run in the tuios pane", uiTimeout*3, paneText, func(s string) bool { return strings.Contains(s, "PASTE-42") })
		rex.saveRexFrame("rex-paste-tuios-block", block)

		rex.run("do", "-s", "plain", "tuios_paste_buffer", "buffer=rexpaste")
		waitTextOf(t, "the pasted command in the plain Rex shell", uiTimeout*3, func() string {
			out, _ := rex.try("capture", "-s", "plain")
			return out
		}, func(s string) bool { return strings.Contains(s, "echo NAMED-$((5*5))") })
	})
}
