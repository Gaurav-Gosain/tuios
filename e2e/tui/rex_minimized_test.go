package tuie2e

import (
	"encoding/json"
	"os"
	"strings"
	"testing"

	"github.com/Gaurav-Gosain/tuitest"
)

func (r *rexLocalServer) rexLayer(session, label string, argv ...string) (layer, block string) {
	r.t.Helper()
	args, _ := json.Marshal(map[string]any{
		"session_id": session,
		"bounds":     []float64{0.1, 0.1, 0.5, 0.5},
		"layout": map[string]any{"block": map[string]any{
			"flavor": "com.superlogical.terminal.shell", "label": label,
			"options": map[string]any{"command": argv},
		}},
	})
	var res struct {
		LayerID  string   `json:"layer_id"`
		BlockIDs []string `json:"block_ids"`
	}
	if err := json.Unmarshal([]byte(r.run("api", "call", "session.new_layer", string(args))), &res); err != nil || len(res.BlockIDs) != 1 {
		r.t.Fatalf("session.new_layer gave no block: %v", err)
	}
	return res.LayerID, res.BlockIDs[0]
}

func (r *rexLocalServer) layerState(session, layer, state string) {
	r.t.Helper()
	b, _ := json.Marshal(map[string]string{"session_id": session, "layer_id": layer, "state": state})
	r.run("api", "call", "session.set_layer_state", string(b))
}

func (r *rexLocalServer) layerSeen(session, layer string) (state, focused string) {
	r.t.Helper()
	b, _ := json.Marshal(map[string]string{"session_id": session})
	var v struct {
		Active  string `json:"active_window_id"`
		Windows []struct {
			ID      string `json:"window_id"`
			Focused string `json:"focused_block_id"`
			Layers  []struct {
				ID    string `json:"layer_id"`
				State string `json:"state"`
			} `json:"layers"`
		} `json:"windows"`
	}
	_ = json.Unmarshal([]byte(r.run("api", "call", "session.view", string(b))), &v)
	for _, w := range v.Windows {
		if w.ID == v.Active {
			focused = w.Focused
		}
		for _, l := range w.Layers {
			if l.ID == layer {
				state = l.State
				if state == "" {
					state = "normal"
				}
			}
		}
	}
	return state, focused
}

// TestRexMinimized: a Rex block in a minimized layer, where Rex runs a
// command for an agent, shows in the rail with a quiet marker and its
// command, and in the agents view. Enter on it shows the layer in Rex again,
// focuses the block there, and opens it in a tuios pane.
//
// How it could pass wrongly, written down first:
//   - Every Rex block could get the marker: a tiled block and a floating
//     block that is not minimized sit beside it and must have neither the
//     marker nor an Inbox item.
//   - The command could be the label: the block's label is agentjob and its
//     program is ticker, a loop that prints a counter, and the row must
//     say ticker.
//   - The item could be drawn from a stale list: the layer is minimized after
//     the client attached, so only a live update opens it.
//   - Enter could only open a pane: Rex's own view must say the layer is
//     normal and the block has the focus.
//   - The item could stay after the block is shown: list-attention must drop
//     it, and open it again when the layer is minimized again.
//
// NEGATIVE CONTROL: with TUIOS_E2E_BIN pointed at a build without this
// change, the rail row has no marker and the first wait fails. With
// TUIOS_E2E_REX_LIST_OFF=1 the rail shows no Rex group and it fails too.
func TestRexMinimized(t *testing.T) {
	requireReal(t, "it runs a Rex server and a rex-attach process in a pane")
	base := t.TempDir()
	rex := startRexLocal(t, base)
	if os.Getenv("TUIOS_E2E_REX_LIST_OFF") == "1" {
		writeConfigIn(t, xdgDir(base, "XDG_CONFIG_HOME"), "[rex]\nlist = false\n")
	}
	term := startIn(t, base, startOpts{cols: 150, rows: 40, args: []string{"new", "work"}})
	waitBoot(t, term)
	if out, err := tuiosCLI(t, base, "run-command", "-s", "work", "Action", "prefix_toggle_sidebar"); err != nil {
		t.Fatalf("open the rail: %v\n%s", err, out)
	}

	var made struct {
		SessionID string `json:"session_id"`
		Windows   []struct {
			BlockIDs []string `json:"block_ids"`
		} `json:"initial_windows"`
	}
	if err := json.Unmarshal([]byte(rex.run("new", "--json")), &made); err != nil || len(made.Windows) == 0 || len(made.Windows[0].BlockIDs) == 0 {
		t.Fatalf("rex new gave no block: %v", err)
	}
	sess := made.SessionID
	rex.label(sess, made.Windows[0].BlockIDs[0], "plainblock")
	_, _ = rex.rexLayer(sess, "floatjob", "sleep", "601")
	layer, block := rex.rexLayer(sess, "agentjob", "bash", "-c", "exec -a ticker bash -c 'i=0; while :; do i=$((i+1)); echo tick-$i; sleep 1; done'")
	if err := term.WaitForText("floatjob", uiTimeout*3); err != nil {
		t.Fatalf("the rail does not list the floating block: %v\n%s", err, term.Snapshot())
	}
	rex.layerState(sess, layer, "minimized")

	marker := "–"
	rowOf := func(s tuitest.Screen, label string) string {
		if r := findRow(s, label); r >= 0 {
			return s.Line(r)
		}
		return ""
	}
	if err := term.WaitFor(func(s tuitest.Screen) bool {
		line := rowOf(s, "agentjob")
		return strings.Contains(line, marker) && strings.Contains(line, "ticker")
	}, uiTimeout*3); err != nil {
		pa, _ := json.Marshal(map[string]string{"session_id": sess, "block_id": block})
		proc := rex.run("api", "call", "com.superlogical.terminal.process", string(pa))
		lr, _ := tuiosCLI(t, base, "rex", "ls", "--json")
		t.Fatalf("ASSERTION: the rail row of the minimized block has no marker and command: %q: %v\nprocess: %s\nlist-rex: %s\n%s",
			rowOf(term.Screen(), "agentjob"), err, proc, lr, term.Snapshot())
	}
	for _, label := range []string{"plainblock", "floatjob"} {
		if line := rowOf(term.Screen(), label); line == "" || strings.Contains(line, marker) {
			t.Errorf("ASSERTION: the rail row of %s, which is not minimized, is %q", label, line)
		}
	}
	rexFrame(t, term, "rex-minimized-rail")

	attention := func() string {
		out, _ := tuiosCLI(t, base, "list-attention")
		return out
	}
	ls := waitTextOf(t, "the minimized block in the Inbox", uiTimeout*3, attention,
		func(s string) bool { return strings.Contains(s, "Minimized in Rex") && strings.Contains(s, "agentjob") })
	saveText(t, "rex-minimized-attention", ls)
	for _, label := range []string{"plainblock", "floatjob"} {
		if strings.Contains(ls, label) {
			t.Errorf("ASSERTION: the Inbox lists %s, which is not minimized:\n%s", label, ls)
		}
	}

	sendKeys(t, term, tuitest.Ctrl('b'), "i")
	if err := term.WaitForText("Minimized", uiTimeout*3); err != nil {
		t.Fatalf("ASSERTION: the agents view does not show the minimized block: %v\n%s", err, term.Snapshot())
	}
	for range 8 {
		if strings.Contains(ckCursorRow(term.Screen()), "agentjob") {
			break
		}
		sendKeys(t, term, "j")
	}
	if !strings.Contains(ckCursorRow(term.Screen()), "agentjob") {
		t.Fatalf("the cursor does not reach the row of agentjob:\n%s", term.Snapshot())
	}
	rexFrame(t, term, "rex-minimized-inbox")

	sendKeys(t, term, tuitest.Enter)
	waitTextOf(t, "the layer shown in Rex with the block focused", uiTimeout*3, func() string {
		state, focused := rex.layerSeen(sess, layer)
		return state + "," + boolWord(focused == block)
	}, func(s string) bool { return s == "normal,yes" })
	waitTextOf(t, "a tuios pane that shows the block", uiTimeout*3, func() string {
		_, pane, _ := rexDirBlock(rexDirList(t, base), block)
		return pane
	}, func(s string) bool { return s != "" })
	waitTextOf(t, "the Inbox item closed once the block is shown", uiTimeout*3, attention,
		func(s string) bool { return !strings.Contains(s, "agentjob") })
	if err := term.WaitFor(func(s tuitest.Screen) bool {
		line := rowOf(s, "agentjob")
		return line != "" && !strings.Contains(line, marker) && findRow(s, "tick-") >= 0
	}, uiTimeout*3); err != nil {
		t.Fatalf("ASSERTION: the rail row of the shown block keeps the minimized marker, or the pane shows no output: %q: %v\n%s",
			rowOf(term.Screen(), "agentjob"), err, term.Snapshot())
	}
	rexFrame(t, term, "rex-minimized-shown")

	rex.layerState(sess, layer, "minimized")
	waitTextOf(t, "the Inbox item open again after a new minimize", uiTimeout*3, attention,
		func(s string) bool { return strings.Contains(s, "agentjob") })
	alive(t, term, "after the minimized Rex block round trip")
}
