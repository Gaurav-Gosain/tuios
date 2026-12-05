package tuie2e

import (
	"encoding/json"
	"fmt"
	"image/color"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/charmbracelet/x/ansi"
	"tuios.dev/shot"
	"tuios.dev/vt"
)

type rexBackend struct {
	t     *testing.T
	rex   string
	env   []string
	args  []string
	srv   *exec.Cmd
	log   *os.File
	state string
}

func newRexBackend(t *testing.T, base string, setup string) *rexBackend {
	t.Helper()
	rex, err := exec.LookPath("rex")
	if err != nil {
		t.Skip("rex is not on PATH")
	}
	dir := t.TempDir()
	bin := filepath.Join(dir, "bin")
	if err := os.MkdirAll(bin, 0o755); err != nil {
		t.Fatal(err)
	}
	stale := "#!/bin/sh\necho \"stale tuios on PATH ran: $*\" >&2\nexit 3\n"
	if err := os.WriteFile(filepath.Join(bin, "tuios"), []byte(stale), 0o755); err != nil {
		t.Fatal(err)
	}
	luaDir, err := filepath.Abs(filepath.Join("..", "..", "integrations", "rex"))
	if err != nil {
		t.Fatal(err)
	}
	cfg := filepath.Join(dir, "init.lua")
	script := "package.path = " + jsonString(luaDir+"/?.lua;") + " .. package.path\n" +
		"require(\"tuios\").setup{ bin = " + jsonString(tuiosBin) + setup + " }\n"
	if err := os.WriteFile(cfg, []byte(script), 0o600); err != nil {
		t.Fatal(err)
	}
	var env []string
	for _, kv := range cliEnv(base) {
		if strings.HasPrefix(kv, "REX_") || strings.HasPrefix(kv, "OSC7577_") {
			continue
		}
		if p, ok := strings.CutPrefix(kv, "PATH="); ok {
			kv = "PATH=" + bin + string(os.PathListSeparator) + p
		}
		env = append(env, kv)
	}
	_ = os.Chmod(xdgDir(base, "XDG_RUNTIME_DIR"), 0o700)
	state := filepath.Join(dir, "state")
	r := &rexBackend{t: t, rex: rex, env: env, state: state, args: []string{"server", "run", "--state-dir", state, "--config", cfg}}
	r.log, _ = os.Create(filepath.Join(dir, "server.log"))
	t.Cleanup(func() {
		r.stop()
		_ = r.log.Close()
		b, _ := os.ReadFile(filepath.Join(dir, "server.log"))
		saveText(t, "rex-server-log", string(b))
	})
	r.start()
	return r
}

func (r *rexBackend) start() {
	r.t.Helper()
	r.srv = exec.Command(r.rex, r.args...)
	r.srv.Env = r.env
	r.srv.Stdout, r.srv.Stderr = r.log, r.log
	if err := r.srv.Start(); err != nil {
		r.t.Fatalf("start a scratch Rex server: %v", err)
	}
	waitTextOf(r.t, "the scratch Rex server", uiTimeout*3, func() string {
		out, err := r.try("server", "status")
		if err != nil {
			return ""
		}
		return out
	}, func(s string) bool { return strings.Contains(s, "pid:") })
}

func (r *rexBackend) stop() {
	if r.srv == nil {
		return
	}
	_, _ = r.try("server", "stop")
	done := make(chan struct{})
	go func() { _ = r.srv.Wait(); close(done) }()
	select {
	case <-done:
	case <-time.After(10 * time.Second):
		_ = r.srv.Process.Kill()
		<-done
	}
	r.srv = nil
}

func (r *rexBackend) crash() {
	r.t.Helper()
	_ = r.srv.Process.Kill()
	_ = r.srv.Wait()
	r.srv = nil
}

func (r *rexBackend) try(args ...string) (string, error) {
	cmd := exec.Command(r.rex, append([]string{"--autostart=false"}, args...)...)
	cmd.Env = r.env
	out, err := cmd.CombinedOutput()
	return string(out), err
}

func (r *rexBackend) run(args ...string) string {
	r.t.Helper()
	out, err := r.try(args...)
	if err != nil {
		r.t.Fatalf("rex %s: %v\n%s", strings.Join(args, " "), err, out)
	}
	return out
}

func (r *rexBackend) jsonOf(v any, args ...string) {
	r.t.Helper()
	out := r.run(args...)
	if i := strings.Index(out, "{"); i < 0 || json.Unmarshal([]byte(out[i:]), v) != nil {
		r.t.Fatalf("rex %s gave no JSON: %s", strings.Join(args, " "), out)
	}
}

func (r *rexBackend) ownedPane(block string) string {
	var recs struct {
		Records []struct {
			Command []string `json:"command"`
			Trusted bool     `json:"trusted"`
		} `json:"records"`
	}
	out, err := r.try("block", "call", "-b", block, "program_resume_records")
	if err != nil || json.Unmarshal([]byte(out), &recs) != nil {
		return ""
	}
	for _, rec := range recs.Records {
		c := rec.Command
		if !rec.Trusted || len(c) < 7 || c[0] != tuiosBin || c[1] != "pane-view" || c[2] != "--own" || c[3] != "-s" || c[5] != "-w" {
			continue
		}
		if i := slices.Index(c, "--rex-bin"); i >= 0 && (i+1 >= len(c) || c[i+1] != tuiosBin) {
			continue
		}
		return c[6]
	}
	return ""
}

func (r *rexBackend) viewerPID(block string) int {
	r.t.Helper()
	pid := r.viewerOf(block)
	if pid == 0 {
		r.t.Fatalf("block %s runs no tuios process", block)
	}
	return pid
}

func (r *rexBackend) viewerOf(block string) int {
	type proc struct {
		PID  int    `json:"pid"`
		Name string `json:"name"`
	}
	var p struct {
		Child      *proc `json:"child"`
		Foreground *proc `json:"foreground"`
	}
	out, err := r.try("block", "call", "-b", block, "process")
	if i := strings.Index(out, "{"); err != nil || i < 0 || json.Unmarshal([]byte(out[i:]), &p) != nil {
		return 0
	}
	for _, c := range []*proc{p.Foreground, p.Child} {
		if c != nil && c.Name == "tuios" {
			return c.PID
		}
	}
	return 0
}

func (r *rexBackend) waitSaved() {
	r.t.Helper()
	since := time.Now()
	waitTextOf(r.t, "Rex to save the block", 2*time.Minute, func() string {
		saves, _ := filepath.Glob(filepath.Join(r.state, "terminal", "*", "*.snap"))
		for _, s := range saves {
			if fi, err := os.Stat(s); err == nil && fi.ModTime().After(since) {
				return "saved"
			}
		}
		return ""
	}, func(s string) bool { return s == "saved" })
}

func waitProcessGone(t *testing.T, what string, pid int) {
	t.Helper()
	waitTextOf(t, what, uiTimeout*3, func() string {
		if syscall.Kill(pid, 0) == nil {
			return "running"
		}
		return "gone"
	}, func(s string) bool { return s == "gone" })
}

func backendPanes(t *testing.T, base string) map[string]bool {
	t.Helper()
	out, _ := tuiosCLI(t, base, "list-windows", "-s", "rex", "--json")
	var list struct {
		Windows []struct {
			ID string `json:"window_id"`
		} `json:"windows"`
	}
	ids := map[string]bool{}
	if json.Unmarshal([]byte(out), &list) == nil {
		for _, w := range list.Windows {
			ids[w.ID] = true
		}
	}
	return ids
}

func historyFaults(text string, n int) []string {
	count := map[string]int{}
	for _, l := range strings.Split(text, "\n") {
		count[strings.TrimSpace(l)]++
	}
	var bad []string
	for i := 1; i <= n; i++ {
		if c := count[fmt.Sprintf("big-%d", i)]; c != 1 {
			bad = append(bad, fmt.Sprintf("big-%d x%d", i, c))
		}
	}
	return bad
}

func (r *rexBackend) saveRexFrame(name string, blocks ...string) {
	r.t.Helper()
	r.saveLabelledFrame(name, nil, blocks...)
}

func (r *rexBackend) saveLabelledFrame(name string, labels map[string]string, blocks ...string) {
	r.t.Helper()
	p := shot.XTermPalette()
	top := 0
	if labels != nil {
		top = 1
	}
	type pane struct {
		em         *vt.Emulator
		cols, rows int
	}
	var panes []pane
	width, height := 0, 0
	for _, b := range blocks {
		var size struct{ Columns, Rows int }
		r.jsonOf(&size, "block", "call", "-b", b, "size")
		var f struct {
			Content string `json:"content"`
		}
		r.jsonOf(&f, "block", "call", "-b", b, "format", `{"format":"vt"}`)
		em := vt.NewEmulator(size.Columns, size.Rows)
		_, _ = em.Write([]byte(f.Content))
		panes = append(panes, pane{em, size.Columns, size.Rows})
		width += size.Columns + 1
		height = max(height, size.Rows)
	}
	g := shot.NewGrid(max(width-1, 1), max(height+top, 1), p.FG, p.BG)
	x0 := 0
	for i, pn := range panes {
		if top > 0 {
			for x := range pn.cols {
				g.Cells[0][x0+x] = shot.Cell{Width: 1, FG: p.BG, BG: p.ANSI[4]}
			}
			for x, ch := range []rune(" " + labels[blocks[i]]) {
				if x < pn.cols {
					g.Cells[0][x0+x] = shot.Cell{Cluster: string(ch), Width: 1, FG: p.ANSI[15], BG: p.ANSI[4]}
				}
			}
		}
		for y := range pn.rows {
			for x := range pn.cols {
				c := pn.em.CellAt(x, y)
				if c == nil {
					continue
				}
				cell := shot.Cell{Cluster: c.Content, Width: uint8(max(min(c.Width, 2), 0)),
					FG: emColor(c.Style.Fg, p, p.FG), BG: emColor(c.Style.Bg, p, p.BG), BGDefault: c.Style.Bg == nil}
				if cell.Cluster == " " {
					cell.Cluster = ""
				}
				g.Cells[y+top][x0+x] = cell
			}
		}
		x0 += pn.cols
		if i < len(panes)-1 {
			for y := range height + top {
				g.Cells[y][x0] = shot.Cell{Cluster: "│", Width: 1, FG: p.ANSI[8], BG: p.BG, BGDefault: true}
			}
			x0++
		}
	}
	saveGridPNG(r.t, g, artifactDir(r.t), name)
}

func emColor(c color.Color, p *shot.Palette, def shot.Color) shot.Color {
	switch v := c.(type) {
	case nil:
		return def
	case ansi.BasicColor:
		return p.ANSI[int(v)%16]
	case ansi.IndexedColor:
		if v < 16 {
			return p.ANSI[v]
		}
		return shot.XTerm256(int(v))
	}
	cr, cg, cb, _ := c.RGBA()
	return shot.RGB(uint8(cr>>8), uint8(cg>>8), uint8(cb>>8))
}

// TestRexBackendBlocks: with setup{ backend = true }, a Rex split is a pane
// of a headless tuios session. Rex keeps the splits, tuios keeps the
// programs: a Rex stop or crash leaves each pane running, Rex brings each
// block back on the same pane with its history once, closing a block ends
// its pane, and tuios_detach_block keeps it.
//
// How it could pass wrongly, written down first:
//   - The split could run a plain shell that prints the marker itself: the
//     marker is typed into the tuios pane with tuios send-text, and the pane
//     must be new in the session rex.
//   - The history could come from Rex's own saved scrollback, not from tuios:
//     each restart must hold every line 1 to 3000 exactly once, and Rex
//     starts a restored terminal empty (no line is shown twice).
//   - The pane could survive a close because nothing ends it, and a crash
//     because the test looks too soon: the close must end the pane, and the
//     crash must keep it, both checked after the block is gone.
//   - The restored block could show another pane: its reported pane must be
//     the one it showed before.
//   - The restart could run another tuios than the one setup names, as a
//     bare "tuios" in the resume command does: the shell finds an older
//     install first. A stub tuios that fails sits first on PATH, and the
//     resume record must name the setup's tuios.
//
// NEGATIVE CONTROLS (e2e/tui/NEGATIVE_CONTROLS.md, "Rex backend blocks keep
// their panes"). With setup{} (no backend), tuios_split does not exist and
// Rex's own split makes no tuios pane: the last step checks that.
func TestRexBackendBlocks(t *testing.T) {
	requireReal(t, "it runs tuios pane-view in the blocks of a real Rex server")
	if _, err := exec.LookPath("rex"); err != nil {
		t.Skip("rex is not on PATH")
	}
	base := t.TempDir()
	killDaemon(t, base)
	if out, err := tuiosCLI(t, base, "start-server"); err != nil {
		t.Fatalf("start the daemon: %v\n%s", err, out)
	}
	rex := newRexBackend(t, base, ", backend = true")

	rex.run("new", "work")
	var split struct {
		Blocks []string `json:"block_ids"`
	}
	rex.jsonOf(&split, "do", "-s", "work", "tuios_split", "direction=right", "folder="+base)
	if len(split.Blocks) != 1 {
		t.Fatalf("ASSERTION: tuios_split made %d blocks, want 1", len(split.Blocks))
	}
	block := split.Blocks[0]
	var pane string
	waitTextOf(t, "the new block's pane in the session rex", uiTimeout*3, func() string {
		pane = rex.ownedPane(block)
		return pane
	}, func(s string) bool { return s != "" && backendPanes(t, base)[s] })

	paneText := func() string {
		out, _ := tuiosCLI(t, base, "capture-pane", "-s", "rex", "-w", pane, "--scrollback", "--lines", "0")
		return out
	}
	waitTextOf(t, "the shell prompt in the pane", uiTimeout*3, paneText, func(s string) bool { return strings.Contains(s, "$") })
	if out, err := tuiosCLI(t, base, "send-text", "-s", "rex", "-w", pane, "seq -f big-%g 1 3000\n"); err != nil {
		t.Fatalf("send-text: %v\n%s", err, out)
	}
	waitTextOf(t, "big-3000 in the Rex block", uiTimeout*3, func() string {
		out, _ := rex.try("capture", "-b", block)
		return out
	}, func(s string) bool { return strings.Contains(s, "\nbig-3000\n") })
	if bad := historyFaults(paneText(), 3000); len(bad) > 0 {
		t.Fatalf("the tuios pane does not hold each line once before the restart: %v", bad[:min(len(bad), 8)])
	}
	rex.saveRexFrame("rex-backend-before", block)

	restored := func(why string, viewer int) {
		t.Helper()
		waitProcessGone(t, "tuios pane-view to end after the "+why, viewer)
		if !backendPanes(t, base)[pane] {
			t.Fatalf("ASSERTION: a Rex %s ended the pane", why)
		}
		rex.start()
		var got string
		waitTextOf(t, "the block back on its pane after the "+why, uiTimeout*4, func() string {
			if rex.ownedPane(block) != pane {
				return ""
			}
			got, _ = rex.try("capture", "-b", block)
			return got
		}, func(s string) bool { return strings.Contains(s, "\nbig-3000\n") })
		saveText(t, "rex-after-"+why, got)
		if bad := historyFaults(got, 3000); len(bad) > 0 {
			t.Errorf("ASSERTION: after the %s, Rex does not hold each line once: %v\nthe end of the block:\n%s", why, bad[:min(len(bad), 8)], got[max(strings.Index(got, "big-2990"), 0):])
		}
	}
	rex.waitSaved()
	viewer := rex.viewerPID(block)
	rex.crash()
	restored("crash", viewer)
	viewer = rex.viewerPID(block)
	rex.stop()
	restored("stop", viewer)
	rex.saveRexFrame("rex-backend-after-stop", block)

	if out, err := tuiosCLI(t, base, "set-agent-state", "needs_input", "-s", "rex", "-w", pane, "-m", "Run make?"); err != nil {
		t.Fatalf("set-agent-state: %v\n%s", err, out)
	}
	waitTextOf(t, "the agent's question in the Inbox", uiTimeout*3, func() string {
		out, _ := tuiosCLI(t, base, "list-attention", "--json")
		return out
	}, func(s string) bool { return strings.Contains(s, pane) })
	waitTextOf(t, "the agent's state on the Rex block", uiTimeout*3, func() string {
		out, _ := rex.try("block", "call", "-b", block, "program_status")
		return out
	}, func(s string) bool { return strings.Contains(s, "blocked") || strings.Contains(s, "Run make?") })

	var second struct {
		Blocks []string `json:"block_ids"`
	}
	rex.jsonOf(&second, "do", "-b", block, "tuios_split", "direction=right")
	if len(second.Blocks) != 1 {
		t.Fatalf("ASSERTION: the second tuios_split made %d blocks", len(second.Blocks))
	}
	var other string
	waitTextOf(t, "the second block's pane", uiTimeout*3, func() string {
		other = rex.ownedPane(second.Blocks[0])
		return other
	}, func(s string) bool { return s != "" && s != pane && backendPanes(t, base)[s] })
	rex.saveRexFrame("rex-backend-two-splits", block, second.Blocks[0])

	if out, err := rex.try("do", "-b", block, "tuios_detach_block"); err != nil {
		proc, _ := rex.try("block", "call", "-b", block, "process")
		t.Fatalf("tuios_detach_block: %v\n%s\nprocess: %s", err, out, proc)
	}
	waitTextOf(t, "the detached block gone from Rex", uiTimeout*3, func() string {
		out, _ := rex.try("api", "call", "target.resolve", `{"kinds":["session"],"queries":["`+block+`"]}`)
		return out
	}, func(s string) bool { return strings.Contains(s, "not_found") })
	stayTrue(t, "the pane kept after tuios_detach_block", time.Second, func() (bool, string) {
		if backendPanes(t, base)[pane] {
			return true, "running"
		}
		return false, "tuios_detach_block ended the pane"
	})

	var sess struct {
		Results []struct {
			Target struct {
				Session string `json:"session_id"`
			} `json:"target"`
		} `json:"results"`
	}
	rex.jsonOf(&sess, "api", "call", "target.resolve", `{"kinds":["session"],"queries":["`+second.Blocks[0]+`"]}`)
	if len(sess.Results) != 1 {
		t.Fatalf("no session for the second block")
	}
	rex.run("api", "call", "block.close", `{"session_id":"`+sess.Results[0].Target.Session+`","block_id":"`+second.Blocks[0]+`"}`)
	waitTextOf(t, "the closed block's pane ended", uiTimeout*3, func() string {
		if backendPanes(t, base)[other] {
			return "running"
		}
		return "gone"
	}, func(s string) bool { return s == "gone" })

	rex.stop()
	plain := newRexBackend(t, base, "")
	plain.run("new", "plain")
	before := backendPanes(t, base)
	if out, err := plain.try("do", "-s", "plain", "tuios_split"); err == nil {
		t.Errorf("ASSERTION: without backend, tuios_split exists: %s", out)
	}
	plain.run("split", "-s", "plain")
	stayTrue(t, "no tuios pane for a plain Rex split", 2*time.Second, func() (bool, string) {
		after := backendPanes(t, base)
		return len(after) == len(before), fmt.Sprintf("without backend, a Rex split made a tuios pane: %d, then %d", len(before), len(after))
	})
}

// TestRexBackendShellExit: Ctrl+D in a backend block ends the shell, and
// then the pane ends in tuios and the Rex block closes. This holds for a new
// block, which runs pane-view alone, and for a block that Rex brought back
// after a restart, which runs pane-view as a job of the login shell.
//
// How it could pass wrongly, written down first:
//   - The pane could stay in the session with its program exited, and still
//     be listed: the pane id must be gone from list-windows.
//   - The block could close only because Rex closes a block whose program
//     exited: the second block is one that Rex brought back, where pane-view
//     runs under a shell that stays when pane-view exits.
//   - The restart could start a new pane, so Ctrl+D ends some other pane:
//     the restored block must report the same pane before the key.
//   - A non-zero exit could keep the block open: the first shell exits with
//     the status of false.
//
// NEGATIVE CONTROLS (e2e/tui/NEGATIVE_CONTROLS.md, "Ctrl+D ends a backend
// pane and its block").
func TestRexBackendShellExit(t *testing.T) {
	requireReal(t, "it runs tuios pane-view in the blocks of a real Rex server")
	if _, err := exec.LookPath("rex"); err != nil {
		t.Skip("rex is not on PATH")
	}
	base := t.TempDir()
	killDaemon(t, base)
	if out, err := tuiosCLI(t, base, "start-server"); err != nil {
		t.Fatalf("start the daemon: %v\n%s", err, out)
	}
	rex := newRexBackend(t, base, ", backend = true")
	rex.run("new", "work")

	open := func() (string, string) {
		t.Helper()
		var split struct {
			Blocks []string `json:"block_ids"`
		}
		rex.jsonOf(&split, "do", "-s", "work", "tuios_split", "direction=right", "folder="+base)
		if len(split.Blocks) != 1 {
			t.Fatalf("ASSERTION: tuios_split made %d blocks, want 1", len(split.Blocks))
		}
		var pane string
		waitTextOf(t, "the new block's pane", uiTimeout*3, func() string {
			pane = rex.ownedPane(split.Blocks[0])
			return pane
		}, func(s string) bool { return s != "" && backendPanes(t, base)[s] })
		waitTextOf(t, "the shell prompt in the block", uiTimeout*3, func() string {
			out, _ := rex.try("capture", "-b", split.Blocks[0])
			return out
		}, func(s string) bool { return strings.Contains(s, "$") })
		return split.Blocks[0], pane
	}
	gone := func(what, block, pane string) {
		t.Helper()
		waitTextOf(t, what+": the pane gone from the session rex", uiTimeout*3, func() string {
			if backendPanes(t, base)[pane] {
				return "listed"
			}
			return "gone"
		}, func(s string) bool { return s == "gone" })
		waitTextOf(t, what+": the block gone from Rex", uiTimeout*3, func() string {
			out, _ := rex.try("api", "call", "target.resolve", `{"kinds":["session"],"queries":["`+block+`"]}`)
			return out
		}, func(s string) bool { return strings.Contains(s, "not_found") })
	}

	first, firstPane := open()
	second, secondPane := open()
	rex.run("send", "-b", first, "false\n")
	waitTextOf(t, "false to run in the first block", uiTimeout*3, func() string {
		out, _ := rex.try("capture", "-b", first)
		return out
	}, func(s string) bool { return strings.Count(s, "$") >= 2 })
	rex.run("send-key", "-b", first, "ctrl+d")
	gone("Ctrl+D in a new block", first, firstPane)

	viewer := rex.viewerPID(second)
	rex.stop()
	waitProcessGone(t, "tuios pane-view to end after the stop", viewer)
	rex.start()
	type proc struct {
		PID  int    `json:"pid"`
		Name string `json:"name"`
	}
	var procs struct {
		Child      *proc `json:"child"`
		Foreground *proc `json:"foreground"`
	}
	waitTextOf(t, "the second block back on its pane", uiTimeout*4, func() string {
		if rex.ownedPane(second) != secondPane {
			return ""
		}
		out, err := rex.try("block", "call", "-b", second, "process")
		if err != nil || json.Unmarshal([]byte(out), &procs) != nil || procs.Foreground == nil || procs.Foreground.Name != "tuios" || procs.Foreground.PID == viewer {
			return ""
		}
		return "back"
	}, func(s string) bool { return s == "back" })
	if procs.Child == nil || procs.Child.Name == "tuios" {
		t.Logf("this Rex runs the restored pane-view with no shell above it, so the second check is the same as the first")
	}
	waitTextOf(t, "the restored block to show the prompt", uiTimeout*3, func() string {
		out, _ := rex.try("capture", "-b", second)
		return out
	}, func(s string) bool { return strings.Contains(s, "$") })
	rex.saveRexFrame("rex-shell-exit-restored", second)
	rex.run("send-key", "-b", second, "ctrl+d")
	gone("Ctrl+D in a block that Rex brought back", second, secondPane)
}

// TestRexBackendSync: tuios_sync opens each pane of the backend session that
// no Rex block shows, in a new tab, and a second run opens nothing. In a
// backend block, a tuios action that needs a client says so.
//
// How it could pass wrongly, written down first:
//   - Sync could open every pane, also the ones a block shows: a pane that a
//     block shows stays in one block, and the second run opens none.
//   - The new blocks could show other panes, or panes that do not belong to
//     them: each pane of the session must report a placed Rex block.
//   - The action error could be the old one, which says the block shows no
//     tuios session: the message must name the session rex.
//
// NEGATIVE CONTROLS (e2e/tui/NEGATIVE_CONTROLS.md, "Sync Rex with the backend
// session").
func TestRexBackendSync(t *testing.T) {
	requireReal(t, "it runs tuios pane-view in the blocks of a real Rex server")
	if _, err := exec.LookPath("rex"); err != nil {
		t.Skip("rex is not on PATH")
	}
	base := t.TempDir()
	killDaemon(t, base)
	if out, err := tuiosCLI(t, base, "start-server"); err != nil {
		t.Fatalf("start the daemon: %v\n%s", err, out)
	}
	rex := newRexBackend(t, base, ", backend = true")
	rex.run("new", "work")

	var split struct {
		Blocks []string `json:"block_ids"`
	}
	rex.jsonOf(&split, "do", "-s", "work", "tuios_split", "direction=right", "folder="+base)
	if len(split.Blocks) != 1 {
		t.Fatalf("ASSERTION: tuios_split made %d blocks, want 1", len(split.Blocks))
	}
	kept := split.Blocks[0]
	var keptPane string
	waitTextOf(t, "the pane of the split", uiTimeout*3, func() string {
		keptPane = rex.ownedPane(kept)
		return keptPane
	}, func(s string) bool { return s != "" && backendPanes(t, base)[s] })

	out, err := rex.try("do", "-b", kept, "tuios_prefix_inbox")
	if err == nil || !strings.Contains(out, "no tuios client shows the session rex") {
		t.Errorf("ASSERTION: a client action in a backend block does not say what it needs: %v\n%s", err, out)
	}

	var shown struct {
		Blocks []string `json:"block_ids"`
	}
	rex.jsonOf(&shown, "do", "-s", "work", "tuios_split", "direction=down", "folder="+base)
	if len(shown.Blocks) != 1 {
		t.Fatalf("ASSERTION: the second tuios_split made %d blocks, want 1", len(shown.Blocks))
	}
	var shownPane string
	waitTextOf(t, "the pane of the second split", uiTimeout*3, func() string {
		shownPane = rex.ownedPane(shown.Blocks[0])
		return shownPane
	}, func(s string) bool { return s != "" })
	rex.run("do", "-b", kept, "tuios_detach_block")
	waitTextOf(t, "the detached block gone", uiTimeout*3, func() string {
		out, _ := rex.try("api", "call", "target.resolve", `{"kinds":["session"],"queries":["`+kept+`"]}`)
		return out
	}, func(s string) bool { return strings.Contains(s, "not_found") })
	for range 2 {
		if out, err := tuiosCLI(t, base, "new-window", "-s", "rex"); err != nil {
			t.Fatalf("new-window: %v\n%s", err, out)
		}
	}

	type paneBlocks struct {
		Windows []struct {
			ID     string   `json:"window_id"`
			Blocks []string `json:"rex_blocks"`
		} `json:"windows"`
	}
	blocksOf := func() map[string][]string {
		out, _ := tuiosCLI(t, base, "list-windows", "-s", "rex", "--json")
		var l paneBlocks
		got := map[string][]string{}
		if i := strings.Index(out, "{"); i >= 0 && json.Unmarshal([]byte(out[i:]), &l) == nil {
			for _, w := range l.Windows {
				got[w.ID] = w.Blocks
			}
		}
		return got
	}
	if got := blocksOf(); len(got) != 4 || len(got[shownPane]) != 1 || len(got[keptPane]) != 0 {
		t.Fatalf("before the sync, want 4 panes and one block on %s only, got %v", shownPane, got)
	}

	var res struct {
		Opened  int      `json:"opened"`
		Windows []string `json:"window_ids"`
	}
	rex.jsonOf(&res, "do", "-s", "work", "tuios_sync", "close=true")
	if res.Opened != 3 || len(res.Windows) != 1 {
		t.Errorf("ASSERTION: tuios_sync opened %d panes in %d tabs, want 3 in 1", res.Opened, len(res.Windows))
	}
	var tabBlocks []string
	waitTextOf(t, "each pane of the session rex in one Rex block", uiTimeout*4, func() string {
		got := blocksOf()
		tabBlocks = tabBlocks[:0]
		for id, b := range got {
			if len(b) != 1 {
				return id + " has blocks " + strings.Join(b, ",")
			}
			if id != shownPane {
				tabBlocks = append(tabBlocks, b[0])
			}
		}
		return "ok"
	}, func(s string) bool { return s == "ok" })
	slices.Sort(tabBlocks)
	rex.saveRexFrame("rex-sync-tab", tabBlocks...)

	var again struct {
		Opened int `json:"opened"`
	}
	rex.jsonOf(&again, "do", "-s", "work", "tuios_sync", "close=true")
	if again.Opened != 0 {
		t.Errorf("ASSERTION: a second tuios_sync opened %d panes, want 0", again.Opened)
	}
}
