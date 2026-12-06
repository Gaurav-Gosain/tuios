package tuie2e

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/Gaurav-Gosain/tuios/internal/testutil"
)

type rexFleetView struct {
	Windows []struct {
		WindowID string `json:"window_id"`
		Label    string `json:"label"`
		Layers   []struct {
			Kind   string `json:"kind"`
			Blocks []struct {
				BlockID string `json:"block_id"`
				Label   string `json:"label"`
			} `json:"blocks"`
		} `json:"layers"`
	} `json:"windows"`
}

func (r *rexBackend) fleetView(session string) rexFleetView {
	r.t.Helper()
	var v rexFleetView
	r.jsonOf(&v, "api", "call", "-s", session, "session.view")
	return v
}

func (v rexFleetView) tabNamed(label string) int {
	for i, w := range v.Windows {
		if w.Label == label {
			return i
		}
	}
	return -1
}

func (v rexFleetView) labels(tab int, kind string) map[string]string {
	out := map[string]string{}
	for _, l := range v.Windows[tab].Layers {
		if l.Kind == kind {
			for _, b := range l.Blocks {
				out[b.BlockID] = b.Label
			}
		}
	}
	return out
}

func (v rexFleetView) pipBlocks() []string {
	var out []string
	for _, w := range v.Windows {
		for _, l := range w.Layers {
			for _, b := range l.Blocks {
				if l.Kind == "floating" && b.Label == "tuios pip" {
					out = append(out, b.BlockID)
				}
			}
		}
	}
	return out
}

func (r *rexBackend) fleetDo(v any, session, action string, args ...string) {
	r.t.Helper()
	out := r.run(append([]string{"do", "-s", session, action}, args...)...)
	saveText(r.t, action+"-"+strconv.Itoa(len(args)), out)
	if i := strings.Index(out, "{"); i < 0 || json.Unmarshal([]byte(out[i:]), v) != nil {
		r.t.Fatalf("%s gave no JSON: %s", action, out)
	}
}

func (r *rexBackend) fleetRefused(session, action string, args ...string) string {
	r.t.Helper()
	out, err := r.try(append([]string{"do", "-s", session, action}, args...)...)
	if err == nil {
		r.t.Fatalf("ASSERTION: %s %v did not fail:\n%s", action, args, out)
	}
	return out
}

func (r *rexBackend) waitBlockShows(block, want string) string {
	r.t.Helper()
	var got string
	waitTextOf(r.t, want+" in Rex block "+block, uiTimeout*4, func() string {
		got, _ = r.try("capture", "-b", block)
		return got
	}, func(s string) bool { return strings.Contains(s, want) })
	return got
}

type fleetPane struct {
	ID   string `json:"window_id"`
	Name string `json:"display_name"`
	Cwd  string `json:"cwd"`
}

func fleetPanes(t *testing.T, base, session string) []fleetPane {
	t.Helper()
	var list struct {
		Windows []fleetPane `json:"windows"`
	}
	out, err := tuiosCLI(t, base, "list-windows", "-s", session, "--json")
	if err != nil || json.Unmarshal([]byte(out), &list) != nil {
		t.Fatalf("list-windows -s %s: %v\n%s", session, err, out)
	}
	return list.Windows
}

// TestRexFleetOpensAHostSession: tuios_host_open opens a session of a linked
// host as a Rex tab, with one block for each of its panes. Each block runs
// tuios pane-view through this machine's daemon and its link to the host.
//
// How it could pass wrongly, written down first:
//   - A block could show a pane of this machine: the markers are printed in
//     the panes on the host, and this machine has no pane that prints them.
//   - The tab could show one pane twice: each block must show its own
//     marker, and the two markers must both be there.
//   - A refusal could still open a tab: after each refusal the Rex session
//     must have the tabs it had before.
//
// NEGATIVE CONTROL: with host_open passing the first pane id to every block,
// both blocks show HOST-PANE-42 and the test fails. With the status check
// removed from host_open, the stopped host still gets a tab and the test
// fails on the tab count.
func TestRexFleetOpensAHostSession(t *testing.T) {
	requireReal(t, "it runs tuios pane-view through a host link in a real Rex server")
	if _, err := exec.LookPath("rex"); err != nil {
		t.Skip("rex is not on PATH")
	}
	base := t.TempDir()
	remote := remoteMachine(t)
	if out, err := tuiosCLI(t, remote, "new", "far", "--detach"); err != nil {
		t.Fatalf("new far on the host: %v\n%s", err, out)
	}
	if out, err := tuiosCLI(t, remote, "new-window", "logs", "-s", "far", "--no-focus"); err != nil {
		t.Fatalf("new-window logs on the host: %v\n%s", err, out)
	}
	panes := fleetPanes(t, remote, "far")
	if len(panes) != 2 {
		t.Fatalf("the host session has %d panes, want 2", len(panes))
	}
	markers := map[string]string{panes[0].ID: "HOST-PANE-42", panes[1].ID: "HOST-LOGS-7"}
	cmds := map[string]string{panes[0].ID: "echo HOST-PANE-$((6*7))\n", panes[1].ID: "echo HOST-LOGS-$((3+4))\n"}
	for id, cmd := range cmds {
		if out, err := tuiosCLI(t, remote, "send-text", "-s", "far", "-w", id, cmd); err != nil {
			t.Fatalf("send-text on the host: %v\n%s", err, out)
		}
		waitForCapture(t, remote, nil, []string{"-s", "far", "-w", id}, markers[id])
	}
	env := hubWithBuild(t, base, remote)
	rex := newRexBackend(t, base, "")
	rex.run("new", "fleet")
	tabs := len(rex.fleetView("fleet").Windows)

	var opened struct {
		Host    string   `json:"host"`
		Windows []string `json:"window_ids"`
		Blocks  []string `json:"block_ids"`
	}
	rex.fleetDo(&opened, "fleet", "tuios_host_open", "session=build:far")
	if opened.Host != "build" || len(opened.Windows) != 1 || len(opened.Blocks) != 2 {
		t.Fatalf("ASSERTION: tuios_host_open opened %d tabs and %d blocks on %q, want 1 tab and 2 blocks on build", len(opened.Windows), len(opened.Blocks), opened.Host)
	}
	view := rex.fleetView("fleet")
	tab := view.tabNamed("build:far")
	if tab < 0 {
		t.Fatalf("ASSERTION: no Rex tab has the label build:far: %+v", view.Windows)
	}
	var seen []string
	for _, b := range opened.Blocks {
		got := rex.waitBlockShows(b, "HOST-")
		for _, m := range markers {
			if strings.Contains(got, m) {
				seen = append(seen, m)
			}
		}
	}
	slices.Sort(seen)
	if strings.Join(seen, " ") != "HOST-LOGS-7 HOST-PANE-42" {
		t.Fatalf("ASSERTION: the blocks show %v, want each host pane once", seen)
	}
	rex.saveLabelledFrame("rex-fleet-host-tab", view.labels(tab, "tiled"), opened.Blocks...)
	if here, _ := tuiosCLI(t, base, "list-windows", "--all", "--json"); strings.Contains(here, panes[0].ID) {
		t.Fatalf("ASSERTION: this machine lists the host's pane as its own:\n%s", here)
	}

	out := rex.fleetRefused("fleet", "tuios_host_open", "host=nosuch", "session=far")
	if !strings.Contains(out, "no host named nosuch") {
		t.Errorf("ASSERTION: an unknown host is not named in the refusal:\n%s", out)
	}
	if err := os.WriteFile(filepath.Join(base, "fake-ssh-remote"), []byte("#!/bin/sh\necho \"ssh: connect to host buildbox: Connection refused\" >&2\nexit 255\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	proxies := farProxies(remote)
	if len(proxies) == 0 {
		t.Fatal("found no link process to cut")
	}
	for _, pid := range proxies {
		if p, err := os.FindProcess(pid); err == nil {
			_ = p.Kill()
		}
	}
	waitTextOf(t, "the link to build to leave up", uiTimeout*6, func() string {
		out, _ := tuiosCLIEnv(t, base, env, "hosts", "--json")
		return out
	}, func(s string) bool {
		var list struct {
			Hosts []struct {
				Host   string `json:"host"`
				Status string `json:"status"`
			} `json:"hosts"`
		}
		if json.Unmarshal([]byte(s), &list) != nil {
			return false
		}
		for _, h := range list.Hosts {
			if h.Host == "build" {
				return h.Status != "up"
			}
		}
		return false
	})
	out = rex.fleetRefused("fleet", "tuios_host_open", "session=build:far")
	saveText(t, "rex-fleet-host-down", out)
	if !strings.Contains(out, "The link to build is not up") || !strings.Contains(out, "Nothing was opened") {
		t.Errorf("ASSERTION: a host that is down is not named in the refusal:\n%s", out)
	}
	if n := len(rex.fleetView("fleet").Windows); n != tabs+1 {
		t.Fatalf("ASSERTION: the refusals changed the tab count: %d tabs, want %d", n, tabs+1)
	}
}

// TestRexFleetFansIntoATab: tuios_fan runs tuios fan in a repository and
// opens one Rex tab with a block for each agent. Each block shows its own
// agent's pane, in its own worktree, and has the branch as its label.
//
// How it could pass wrongly, written down first:
//   - The blocks could all show one agent: each must show the worktree
//     folder of its own session, and the folders must differ.
//   - A label could belong to another block: the label of each block must be
//     the branch that tuios fan gave the session that block shows.
//   - A refused fan could still start agents or open a tab: after count=0
//     and after a folder outside a repository, tuios has no new session and
//     Rex no new tab.
//
// NEGATIVE CONTROL: with fan labelling every block with the first branch,
// two blocks show a worktree that is not their label's, and the test fails.
func TestRexFleetFansIntoATab(t *testing.T) {
	requireReal(t, "it starts agents with tuios fan and shows them in a real Rex server")
	if _, err := exec.LookPath("rex"); err != nil {
		t.Skip("rex is not on PATH")
	}
	base := t.TempDir()
	killDaemon(t, base)
	if out, err := tuiosCLI(t, base, "start-server"); err != nil {
		t.Fatalf("start the daemon: %v\n%s", err, out)
	}
	repo := testutil.GitRepo(t)
	agent := filepath.Join(base, "standin")
	if err := os.WriteFile(agent, []byte("#!/bin/sh\necho \"STANDIN in $(basename \"$PWD\")\"\nexec sleep 600\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	sessions := func() int {
		out, _ := tuiosCLI(t, base, "ls", "--json")
		return strings.Count(out, "\"name\"")
	}
	rex := newRexBackend(t, base, "")
	rex.run("new", "fleet")
	before, tabs := sessions(), len(rex.fleetView("fleet").Windows)

	out := rex.fleetRefused("fleet", "tuios_fan", "count=0", "prompt=add a retry", "agent="+agent, "folder="+repo)
	if !strings.Contains(out, "count is a whole number from 1 to 8") {
		t.Errorf("ASSERTION: count=0 is not refused with the range:\n%s", out)
	}
	out = rex.fleetRefused("fleet", "tuios_fan", "count=2", "prompt=add a retry", "agent="+agent, "folder="+base)
	saveText(t, "rex-fleet-fan-no-repo", out)
	if sessions() != before || len(rex.fleetView("fleet").Windows) != tabs {
		t.Fatalf("ASSERTION: a refused fan started a session or opened a tab")
	}

	var fanned struct {
		Group    string   `json:"group"`
		Sessions []string `json:"sessions"`
		Window   string   `json:"window_id"`
		Blocks   []string `json:"block_ids"`
	}
	rex.fleetDo(&fanned, "fleet", "tuios_fan", "count=3", "prompt=add a retry", "agent="+agent, "folder="+repo)
	if len(fanned.Sessions) != 3 || len(fanned.Blocks) != 3 || fanned.Group == "" {
		t.Fatalf("ASSERTION: tuios_fan gave %d sessions and %d blocks in group %q, want 3 and 3", len(fanned.Sessions), len(fanned.Blocks), fanned.Group)
	}
	var listed []struct {
		Branch string `json:"branch"`
		Path   string `json:"path"`
	}
	if out, err := tuiosCLI(t, base, "worktree", "ls", "--group", fanned.Group, "--json"); err != nil || json.Unmarshal([]byte(out), &listed) != nil {
		t.Fatalf("worktree ls --group: %v\n%s", err, out)
	}
	pathOf := map[string]string{}
	for _, s := range listed {
		pathOf[s.Branch] = s.Path
	}
	view := rex.fleetView("fleet")
	tab := view.tabNamed(fanned.Group)
	if tab < 0 {
		t.Fatalf("ASSERTION: no Rex tab has the fan's group %q as its label: %+v", fanned.Group, view.Windows)
	}
	labels := view.labels(tab, "tiled")
	folders := map[string]bool{}
	for _, b := range fanned.Blocks {
		got := rex.waitBlockShows(b, "STANDIN in ")
		line := got[strings.Index(got, "STANDIN in ")+len("STANDIN in "):]
		folder := strings.TrimSpace(strings.SplitN(line, "\n", 2)[0])
		folders[folder] = true
		if p := pathOf[labels[b]]; p == "" || filepath.Base(p) != folder {
			t.Errorf("ASSERTION: block %s has the label %q, whose worktree is %q, and shows %q", b, labels[b], p, folder)
		}
	}
	if len(folders) != 3 {
		t.Fatalf("ASSERTION: the blocks show %d worktrees, want 3: %v", len(folders), folders)
	}
	rex.saveLabelledFrame("rex-fleet-fan-tab", labels, fanned.Blocks...)
}

// TestRexFleetLayoutAndPiP: tuios_layout_load opens a saved tuios layout as
// a Rex tab of new tuios panes, each in its folder and with its name, and
// tuios_pip shows a tuios pane in a floating layer that a second view
// replaces and off closes.
//
// How it could pass wrongly, written down first:
//   - The layout could reuse the saved panes: the new panes must be in the
//     session fleet, which had no pane before.
//   - A name could land on the wrong pane: each new pane's folder must be
//     the folder the saved pane of that name had.
//   - A second view could stack on the first: Rex must hold one view.
//   - A refused call could still open something: an unknown layout opens no
//     tab, and an unknown corner opens no view.
//
// NEGATIVE CONTROL: with pip leaving the old view open, Rex holds two views
// and the test fails. With layout_load leaving out --name, the new panes
// have no names and the test fails.
func TestRexFleetLayoutAndPiP(t *testing.T) {
	requireReal(t, "it opens tuios panes in the blocks and layers of a real Rex server")
	if _, err := exec.LookPath("rex"); err != nil {
		t.Skip("rex is not on PATH")
	}
	base := t.TempDir()
	killDaemon(t, base)
	editDir, logsDir := filepath.Join(base, "src"), filepath.Join(base, "logs")
	for _, d := range []string{editDir, logsDir} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if out, err := tuiosCLI(t, base, "new", "work", "--detach", "--cwd", editDir); err != nil {
		t.Fatalf("new work: %v\n%s", err, out)
	}
	if out, err := tuiosCLI(t, base, "new-window", "logs", "-s", "work", "--no-focus", "--cwd", logsDir); err != nil {
		t.Fatalf("new-window logs: %v\n%s", err, out)
	}
	work := fleetPanes(t, base, "work")
	if len(work) != 2 {
		t.Fatalf("work has %d panes, want 2", len(work))
	}
	if out, err := tuiosCLI(t, base, "set-window", "-s", "work", "-w", work[0].ID, "--name", "editor"); err != nil {
		t.Fatalf("name the first pane: %v\n%s", err, out)
	}
	for i, id := range []string{work[0].ID, work[1].ID} {
		cmd := "echo PIP-" + strconv.Itoa(i) + "-$((6*7))\n"
		if out, err := tuiosCLI(t, base, "send-text", "-s", "work", "-w", id, cmd); err != nil {
			t.Fatalf("send-text: %v\n%s", err, out)
		}
		waitForCapture(t, base, nil, []string{"-s", "work", "-w", id}, "PIP-"+strconv.Itoa(i)+"-42")
	}
	if out, err := tuiosCLI(t, base, "layout", "save", "two", "-s", "work"); err != nil {
		t.Fatalf("layout save: %v\n%s", err, out)
	}
	rex := newRexBackend(t, base, "")
	rex.run("new", "fleet")
	tabs := len(rex.fleetView("fleet").Windows)

	out := rex.fleetRefused("fleet", "tuios_layout_load", "layout=nosuch", "session=fleet")
	if !strings.Contains(out, "no layout named") {
		t.Errorf("ASSERTION: an unknown layout is not named in the refusal:\n%s", out)
	}
	if n := len(rex.fleetView("fleet").Windows); n != tabs {
		t.Fatalf("ASSERTION: an unknown layout opened a tab: %d tabs, want %d", n, tabs)
	}
	var loaded struct {
		Panes  int      `json:"panes"`
		Blocks []string `json:"block_ids"`
	}
	rex.fleetDo(&loaded, "fleet", "tuios_layout_load", "layout=two", "session=fleet")
	if loaded.Panes != 2 || len(loaded.Blocks) != 2 {
		t.Fatalf("ASSERTION: the layout opened %d panes in %d blocks, want 2 and 2", loaded.Panes, len(loaded.Blocks))
	}
	view := rex.fleetView("fleet")
	tab := view.tabNamed("two")
	if tab < 0 {
		t.Fatalf("ASSERTION: no Rex tab has the layout's name: %+v", view.Windows)
	}
	want := map[string]string{"editor": editDir, "logs": logsDir}
	waitTextOf(t, "the layout's panes in the session fleet", uiTimeout*4, func() string {
		var got []string
		for _, p := range fleetPanes(t, base, "fleet") {
			if dir, ok := want[p.Name]; ok && strings.TrimSuffix(p.Cwd, "/") == dir {
				got = append(got, p.Name)
			}
		}
		slices.Sort(got)
		return strings.Join(got, " ")
	}, func(s string) bool { return s == "editor logs" })
	for _, b := range loaded.Blocks {
		rex.waitBlockShows(b, "$")
	}
	rex.saveLabelledFrame("rex-fleet-layout-tab", view.labels(tab, "tiled"), loaded.Blocks...)

	out = rex.fleetRefused("fleet", "tuios_pip", "session=work", "window="+work[0].ID, "corner=middle")
	if !strings.Contains(out, "corner is bottom-right") {
		t.Errorf("ASSERTION: an unknown corner is not refused with the corners:\n%s", out)
	}
	if n := len(rex.fleetView("fleet").pipBlocks()); n != 0 {
		t.Fatalf("ASSERTION: an unknown corner opened %d views", n)
	}
	var pip struct {
		Blocks   []string `json:"block_ids"`
		Replaced int      `json:"replaced"`
		Closed   int      `json:"closed"`
	}
	rex.fleetDo(&pip, "fleet", "tuios_pip", "session=work", "window="+work[0].ID)
	if len(pip.Blocks) != 1 {
		t.Fatalf("ASSERTION: tuios_pip made %d blocks, want 1", len(pip.Blocks))
	}
	first := pip.Blocks[0]
	rex.waitBlockShows(first, "PIP-0-42")
	if v := rex.fleetView("fleet").pipBlocks(); len(v) != 1 || v[0] != first {
		t.Fatalf("ASSERTION: Rex holds the views %v, want the one floating block %s", v, first)
	}
	rex.saveRexFrame("rex-fleet-pip", first)
	rex.fleetDo(&pip, "fleet", "tuios_pip", "session=work", "window="+work[1].ID, "corner=top-left")
	if len(pip.Blocks) != 1 || pip.Replaced != 1 {
		t.Fatalf("ASSERTION: the second view made %d blocks and replaced %d, want 1 and 1", len(pip.Blocks), pip.Replaced)
	}
	rex.waitBlockShows(pip.Blocks[0], "PIP-1-42")
	second := pip.Blocks[0]
	waitTextOf(t, "one view in Rex after the second", uiTimeout*3, func() string {
		return strings.Join(rex.fleetView("fleet").pipBlocks(), " ")
	}, func(s string) bool { return s == second })
	pip.Closed = 0
	rex.fleetDo(&pip, "fleet", "tuios_pip", "off=true")
	if pip.Closed != 1 {
		t.Fatalf("ASSERTION: off closed %d views, want 1", pip.Closed)
	}
	waitTextOf(t, "no view in Rex after off", uiTimeout*3, func() string {
		return strconv.Itoa(len(rex.fleetView("fleet").pipBlocks()))
	}, func(s string) bool { return s == "0" })
	if len(fleetPanes(t, base, "work")) != 2 {
		t.Fatalf("ASSERTION: closing the view ended a pane of work")
	}
}

func (r *rexBackend) statusRecords(block string) string {
	out, _ := r.try("block", "call", "-b", block, "program_status")
	return out
}

type rexStatusRecord struct {
	ID       string `json:"id"`
	State    string `json:"state"`
	Progress *int   `json:"progress"`
	Msg      string `json:"msg"`
}

func (r *rexBackend) copyRecord(block string) (rexStatusRecord, bool) {
	var got struct {
		Records []rexStatusRecord `json:"records"`
	}
	out := r.statusRecords(block)
	if i := strings.Index(out, "{"); i < 0 || json.Unmarshal([]byte(out[i:]), &got) != nil {
		return rexStatusRecord{}, false
	}
	for _, rec := range got.Records {
		if rec.ID == "tuios-cp" {
			return rec, true
		}
	}
	return rexStatusRecord{}, false
}

// TestRexFleetCopyShowsProgress: tuios_cp runs tuios cp in a new Rex split,
// and the copy reports one status record in that block: working with a share
// of the bytes, then done.
//
// How it could pass wrongly, written down first:
//   - The record could come from something other than tuios cp: the block
//     runs only tuios cp, and the same copy in a block with REX_BLOCK unset
//     must leave no record.
//   - Done could be written before the copy ended: the copied file must have
//     every byte when the record says done.
//   - Progress could be a fixed number: at least one working record must
//     carry a share between 1 and 99, with the copy held to 1 MB a second.
//
// NEGATIVE CONTROL: with newTransferStatus returning nil, the block has no
// tuios-cp record and the test fails at the first working record.
func TestRexFleetCopyShowsProgress(t *testing.T) {
	requireReal(t, "it runs tuios cp in the blocks of a real Rex server")
	if _, err := exec.LookPath("rex"); err != nil {
		t.Skip("rex is not on PATH")
	}
	base := t.TempDir()
	killDaemon(t, base)
	if out, err := tuiosCLI(t, base, "start-server"); err != nil {
		t.Fatalf("start the daemon: %v\n%s", err, out)
	}
	src := filepath.Join(base, "big.bin")
	data := make([]byte, 4<<20)
	for i := range data {
		data[i] = byte(i * 7)
	}
	if err := os.WriteFile(src, data, 0o644); err != nil {
		t.Fatal(err)
	}
	plain, viaRex := filepath.Join(base, "plain"), filepath.Join(base, "rex")
	for _, d := range []string{plain, viaRex} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	rex := newRexBackend(t, base, "")
	rex.run("new", "fleet")
	copied := func(dir string) string {
		st, err := os.Stat(filepath.Join(dir, "big.bin"))
		if err != nil {
			return ""
		}
		return strconv.FormatInt(st.Size(), 10)
	}
	want := strconv.Itoa(len(data))

	var split struct {
		Blocks []string `json:"block_ids"`
	}
	rex.jsonOf(&split, "split", "-s", "fleet", "--shell", "none", "--keep-open", "--json", "--", "env", "-u", "REX_BLOCK", tuiosBin, "cp", "--", src, plain+"/")
	if len(split.Blocks) != 1 {
		t.Fatalf("rex split made %d blocks, want 1", len(split.Blocks))
	}
	waitTextOf(t, "the copy outside Rex's sight", uiTimeout*6, func() string { return copied(plain) }, func(s string) bool { return s == want })
	waitTextOf(t, "the plain copy's block to say it is done", uiTimeout*3, func() string {
		out, _ := rex.try("capture", "-b", split.Blocks[0])
		return out
	}, func(s string) bool { return strings.Contains(s, "Copied") || strings.Contains(s, "copied") })
	if rec, ok := rex.copyRecord(split.Blocks[0]); ok {
		t.Fatalf("ASSERTION: tuios cp with no REX_BLOCK reported a record: %+v", rec)
	}

	var done struct {
		Blocks []string `json:"block_ids"`
	}
	rex.fleetDo(&done, "fleet", "tuios_cp", "src="+src, "dst="+viaRex+"/", "rate=1M")
	if len(done.Blocks) != 1 {
		t.Fatalf("ASSERTION: tuios_cp made %d blocks, want 1", len(done.Blocks))
	}
	block := done.Blocks[0]
	var shares []int
	waitTextOf(t, "a working record with a share between 1 and 99", uiTimeout*6, func() string {
		rec, ok := rex.copyRecord(block)
		if ok && rec.State == "working" && rec.Progress != nil {
			shares = append(shares, *rec.Progress)
			if *rec.Progress > 0 && *rec.Progress < 100 {
				return "mid"
			}
		}
		return rec.State
	}, func(s string) bool { return s == "mid" })
	var last rexStatusRecord
	waitTextOf(t, "a done record", uiTimeout*6, func() string {
		last, _ = rex.copyRecord(block)
		return last.State
	}, func(s string) bool { return s == "done" })
	if got := copied(viaRex); got != want {
		t.Fatalf("ASSERTION: the record says done with %s of %s bytes copied", got, want)
	}
	records := rex.statusRecords(block)
	saveText(t, "rex-fleet-cp-records", records)
	if !strings.Contains(records, "Copied big.bin") {
		t.Errorf("ASSERTION: the done record does not say what was copied: %s", records)
	}
	t.Logf("working shares seen: %v", shares)
	rex.saveRexFrame("rex-fleet-cp", block)
}
