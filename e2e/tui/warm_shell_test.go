package tuie2e

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"
)

func warmShells(pid int) map[int]string {
	return warmShellsWith(pid, "")
}

func warmShellsWith(pid int, want string) map[int]string {
	out := map[int]string{}
	entries, _ := os.ReadDir("/proc")
	for _, e := range entries {
		child, err := strconv.Atoi(e.Name())
		if err != nil {
			continue
		}
		stat, err := os.ReadFile(filepath.Join("/proc", e.Name(), "stat"))
		if err != nil {
			continue
		}
		_, rest, ok := strings.Cut(string(stat), ") ")
		fields := strings.Fields(rest)
		if !ok || len(fields) < 2 || fields[1] != strconv.Itoa(pid) {
			continue
		}
		env, err := os.ReadFile(filepath.Join("/proc", e.Name(), "environ"))
		if err != nil {
			continue
		}
		vars := strings.Split(string(env), "\x00")
		if want != "" && !slices.Contains(vars, want) {
			continue
		}
		for _, kv := range vars {
			if file, ok := strings.CutPrefix(kv, "TUIOS_WARM_ENV="); ok {
				out[child] = file
			}
		}
	}
	return out
}

type warmWindow struct {
	WindowID   string `json:"window_id"`
	CustomName string `json:"custom_name"`
	PID        int    `json:"pid"`
	TTY        string `json:"tty"`
	Width      int    `json:"width"`
	Height     int    `json:"height"`
}

type warmListing struct {
	Windows []warmWindow `json:"windows"`
}

func warmList(t *testing.T, base, sess string) warmListing {
	t.Helper()
	out, err := tuiosOut(base, "list-windows", "-s", sess, "--json")
	if err != nil {
		t.Fatalf("list-windows: %v\n%s", err, out)
	}
	var l warmListing
	if err := json.Unmarshal([]byte(out), &l); err != nil {
		t.Fatalf("read list-windows: %v\n%s", err, out)
	}
	return l
}

const warmProbe = `printf 'PID=%s\nSES=%s\nPPID=%s\nTTY=%s\nTOLD=%s\nWARM=%s\nSIZE=%s\n' "$TUIOS_PANE_ID" "$TUIOS_SESSION" "$$" "$(tty)" "$TUIOS_PANE_TTY" "${TUIOS_WARM_ENV-unset}" "$(stty size)"`

func warmProbeFields(t *testing.T, out string) []string {
	t.Helper()
	keys := []string{"PID", "SES", "PPID", "TTY", "TOLD", "WARM", "SIZE"}
	got := map[string]string{}
	for line := range strings.SplitSeq(out, "\n") {
		k, v, ok := strings.Cut(strings.TrimSpace(line), "=")
		if ok && slices.Contains(keys, k) {
			got[k] = v
		}
	}
	fields := make([]string, 0, len(keys))
	for _, k := range keys {
		v, ok := got[k]
		if !ok {
			t.Fatalf("the pane printed no %s line:\n%s", k, out)
		}
		fields = append(fields, v)
	}
	return fields
}

// TestWarmShellsGiveEachPaneItsOwnIdentity opens panes back to back on a
// daemon that keeps a bash warm. The first new pane must take the warm
// shell, every pane must see its own pane id, session, terminal and size,
// none may keep the warm file variable, and each must hold a token of its
// own. A warm shell that waits must not wake.
//
// How it could pass wrongly, and what holds each case:
//   - The panes could all be cold: the first new pane's shell pid must be
//     the warm shell's.
//   - The identity could be right only because the pane was cold: the
//     checks run on the warm pane too, and the warm file must be gone after
//     the shell read it.
//   - Two panes could share an identity: the pane ids and pids must differ.
func TestWarmShellsGiveEachPaneItsOwnIdentity(t *testing.T) {
	requireReal(t, "starts shells ahead of time and reads them in /proc")
	bash := needTool(t, "bash")
	const sess = "warm"
	base := siSession(t, sess, bash, "\n[shell]\nwarm_shells = 1\n", map[string]string{".bashrc": "PS1='warm$ '\n"}, nil)
	daemon := daemonPID(t, base)

	var pooled map[int]string
	waitUntil(t, "the daemon never started a warm shell", shellTimeout, func() (bool, string) {
		pooled = warmShells(daemon)
		return len(pooled) == 1, fmt.Sprint(pooled)
	})
	var warmPID int
	var warmFile string
	for pid, file := range pooled {
		warmPID, warmFile = pid, file
	}
	pause(t, "the warm shell draws its prompt and then waits", 500*time.Millisecond)
	before := procCtxSwitches(warmPID)
	stayTrue(t, "the waiting warm shell does not wake", 3*time.Second, func() (bool, string) {
		woke := procCtxSwitches(warmPID) - before
		return woke == 0, fmt.Sprintf("it woke %d times", woke)
	})

	var ids []string
	for range 3 {
		out, err := tuiosOut(base, "new-window", "-s", sess, "--print-id")
		if err != nil {
			t.Fatalf("new-window: %v\n%s", err, out)
		}
		ids = append(ids, strings.TrimSpace(out))
	}
	listing := warmList(t, base, sess)
	seenPIDs, seenTokens := map[string]bool{}, map[string]bool{}
	for i, w := range listing.Windows {
		f := warmProbeFields(t, siRunOK(t, base, sess, w.WindowID, warmProbe))
		if len(f) != 7 {
			t.Fatalf("pane %d printed %d probe fields: %q", i, len(f), f)
		}
		id, session, pid, tty, toldTTY, warmVar, size := f[0], f[1], f[2], f[3], f[4], f[5], f[6]
		if id != w.WindowID {
			t.Errorf("ASSERTION: pane %s sees TUIOS_PANE_ID %q", w.WindowID, id)
		}
		if session != sess {
			t.Errorf("ASSERTION: pane %s sees TUIOS_SESSION %q", w.WindowID, session)
		}
		if pid != strconv.Itoa(w.PID) {
			t.Errorf("ASSERTION: pane %s runs shell %s, the daemon lists %d", w.WindowID, pid, w.PID)
		}
		if tty != w.TTY || toldTTY != w.TTY {
			t.Errorf("ASSERTION: pane %s runs on %s and was told %s, the daemon lists %s", w.WindowID, tty, toldTTY, w.TTY)
		}
		if warmVar != "unset" {
			t.Errorf("ASSERTION: pane %s still has TUIOS_WARM_ENV=%s", w.WindowID, warmVar)
		}
		if want := fmt.Sprintf("%d %d", w.Height-2, w.Width-2); size != want {
			t.Errorf("ASSERTION: pane %s has size %q, the daemon lists %q", w.WindowID, size, want)
		}
		if seenPIDs[pid] {
			t.Errorf("ASSERTION: two panes run shell %s", pid)
		}
		seenPIDs[pid] = true
		tok := strings.TrimSpace(siRunOK(t, base, sess, w.WindowID, `printf 'TOK=%s\n' "$TUIOS_PANE_TOKEN"`))
		tok = tok[strings.LastIndex(tok, "TOK=")+4:]
		if tok == "" || seenTokens[tok] {
			t.Errorf("ASSERTION: pane %s has an empty or shared TUIOS_PANE_TOKEN %q", w.WindowID, tok)
		}
		seenTokens[tok] = true
	}
	firstNew := slices.IndexFunc(listing.Windows, func(w warmWindow) bool {
		return w.WindowID == ids[0]
	})
	if firstNew < 0 || listing.Windows[firstNew].PID != warmPID {
		t.Fatalf("ASSERTION: the first new pane did not take warm shell %d: %+v", warmPID, listing.Windows)
	}
	if _, err := os.Stat(warmFile); !os.IsNotExist(err) {
		t.Errorf("ASSERTION: the warm variables file %s is still there after the shell read it (%v)", warmFile, err)
	}
}

// TestWarmShellsSkipAShellWhoseRCReadsThePane starts a bash whose .bashrc
// writes TUIOS_PANE_ID to a file. A warm shell would write an empty line, so
// the daemon must keep no warm bash, and every pane must write its own id.
// When the .bashrc stops naming the variable, the next refill must start a
// warm shell again.
//
// How it could pass wrongly, and what holds each case:
//   - The pool could be off for some other reason: the last step edits the
//     .bashrc and waits for a warm shell to appear.
//   - A pane could get a warm shell that read the file late: every line of
//     the file must be a pane id the daemon lists.
func TestWarmShellsSkipAShellWhoseRCReadsThePane(t *testing.T) {
	requireReal(t, "starts shells ahead of time and reads them in /proc")
	bash := needTool(t, "bash")
	const sess = "warmrc"
	const rc = "printf '%s\\n' \"$TUIOS_PANE_ID\" >> \"$HOME/seen\"\nPS1='rc$ '\n"
	base := siSession(t, sess, bash, "\n[shell]\nwarm_shells = 1\n", map[string]string{".bashrc": rc}, nil)
	home := xdgDir(base, "HOME")
	daemon := daemonPID(t, base)

	for range 3 {
		if out, err := tuiosOut(base, "new-window", "-s", sess, "--print-id"); err != nil {
			t.Fatalf("new-window: %v\n%s", err, out)
		}
	}
	listing := warmList(t, base, sess)
	want := map[string]bool{}
	for _, w := range listing.Windows {
		want[w.WindowID] = true
	}
	var lines []string
	waitUntil(t, "the panes never wrote their ids", shellTimeout, func() (bool, string) {
		data, _ := os.ReadFile(filepath.Join(home, "seen"))
		lines = strings.Fields(string(data))
		return len(lines) >= len(want), string(data)
	})
	stayTrue(t, "the daemon keeps no warm shell for a .bashrc that reads TUIOS_PANE_ID", 2*time.Second, func() (bool, string) {
		pooled := warmShells(daemon)
		for _, w := range warmList(t, base, sess).Windows {
			delete(pooled, w.PID)
		}
		return len(pooled) == 0, fmt.Sprint(pooled)
	})
	data, _ := os.ReadFile(filepath.Join(home, "seen"))
	if got := strings.Split(strings.TrimRight(string(data), "\n"), "\n"); len(got) != len(want) {
		t.Fatalf("ASSERTION: %d lines in the seen file for %d panes:\n%s", len(got), len(want), data)
	} else {
		for _, id := range got {
			if !want[id] {
				t.Errorf("ASSERTION: a shell wrote pane id %q, the daemon lists %v", id, want)
			}
		}
	}

	if err := os.WriteFile(filepath.Join(home, ".bashrc"), []byte("PS1='rc$ '\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if out, err := tuiosOut(base, "new-window", "-s", sess, "--print-id"); err != nil {
		t.Fatalf("new-window: %v\n%s", err, out)
	}
	waitUntil(t, "no warm shell after the .bashrc stopped naming TUIOS_PANE_ID", shellTimeout, func() (bool, string) {
		pooled := warmShells(daemon)
		return len(pooled) == 1, fmt.Sprint(pooled)
	})
}

// TestWarmShellsOnAFarDaemon opens panes on a host linked over TRP whose
// daemon keeps a bash warm. The far daemon's pool must hand its warm shell to
// the second pane, and that pane must see the near window's id as its pane
// id, with no warm file variable left. The pane's prompt must show without a
// keystroke, and the test logs how long each pane took to show it.
//
// How it could pass wrongly, and what holds each case:
//   - The far pane could be cold: its shell pid must be the far daemon's warm
//     shell.
//   - A warm shell could hold the near window's identity because it was
//     cold after all: the pid check rules that out first.
func TestWarmShellsOnAFarDaemon(t *testing.T) {
	requireReal(t, "a near daemon linked to a far daemon over TRP, with shells in /proc")
	bash := needTool(t, "bash")
	near := t.TempDir()
	far := remoteMachine(t)
	killDaemon(t, near)
	writeConfig(t, far, fmt.Sprintf("[appearance]\npreferred_shell = %q\n\n[shell]\nwarm_shells = 1\n", bash))
	if err := os.WriteFile(filepath.Join(xdgDir(far, "HOME"), ".bashrc"), []byte("PS1='far$ '\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	trpAuthorize(t, far, trpKey(t, near))
	if out, err := tuiosCLI(t, far, "new", "work", "--detach"); err != nil {
		t.Fatalf("create the far session: %v: %s", err, out)
	}
	srv := startTRPServerEnv(t, far, nil)
	addr := "127.0.0.1:" + strconv.Itoa(srv.port)
	writeConfig(t, near, "[hosts.far]\naddr = \"nobody@127.0.0.1\"\ntransport = \"trp\"\ntrp_addr = \""+addr+"\"\nconnect_timeout = 5\n")
	pins := filepath.Join(xdgDir(near, "XDG_STATE_HOME"), "tuios", "trp")
	if err := os.MkdirAll(pins, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(pins, "known_pins"), []byte(addr+" "+srv.pin+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if out, err := trpCLI(t, near, nil, "new", "here", "--detach"); err != nil {
		t.Fatalf("start the near daemon: %v: %s", err, out)
	}
	waitUntil(t, "the TRP host never came up", 30*time.Second, func() (bool, string) {
		h, out := farHost(t, near, nil)
		return h.Status == "up", out
	})
	farDaemon := daemonPID(t, far)

	open := func(what string) (string, time.Duration) {
		t.Helper()
		start := time.Now()
		out, err := trpCLI(t, near, nil, "new-window", "-s", "here", "--host", "far", "--print-id")
		if err != nil {
			t.Fatalf("open %s on the far host: %v\n%s", what, err, out)
		}
		id := strings.TrimSpace(out)
		siWaitScreen(t, near, "here", id, "far$")
		return id, time.Since(start)
	}
	_, coldTook := open("the first pane")
	var pooled map[int]string
	waitUntil(t, "the far daemon never started a warm shell for hosted panes", shellTimeout, func() (bool, string) {
		pooled = warmShellsWith(farDaemon, "TUIOS_PANE_HOSTED=1")
		return len(pooled) == 1, fmt.Sprint(pooled)
	})
	var warmPID int
	for pid := range pooled {
		warmPID = pid
	}
	id, warmTook := open("the second pane")
	t.Logf("far pane to prompt: cold %s, warm %s", coldTook.Round(time.Millisecond), warmTook.Round(time.Millisecond))

	if out, err := tuiosOut(near, "send-text", "-s", "here", "-w", id, "echo \"FAR\"\"PID=$$\"; echo \"FAR\"\"ID=$TUIOS_PANE_ID\"; echo \"FAR\"\"WARM=${TUIOS_WARM_ENV-unset}\"\n"); err != nil {
		t.Fatalf("send-text: %v\n%s", err, out)
	}
	screen := siWaitScreen(t, near, "here", id, "FARWARM=")
	if !strings.Contains(screen, "FARPID="+strconv.Itoa(warmPID)) {
		t.Fatalf("ASSERTION: the second far pane did not take warm shell %d:\n%s", warmPID, screen)
	}
	if !strings.Contains(screen, "FARID="+id) {
		t.Errorf("ASSERTION: the far pane does not see the near window id %s as its pane id:\n%s", id, screen)
	}
	if !strings.Contains(screen, "FARWARM=unset") {
		t.Errorf("ASSERTION: the far pane still has TUIOS_WARM_ENV:\n%s", screen)
	}
}
