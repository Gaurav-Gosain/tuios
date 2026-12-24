package tuie2e

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Gaurav-Gosain/tuitest"
	"tuios.dev/shot"
)

const olderVersion = "v99.0.0"

var (
	olderOnce sync.Once
	olderBin  string
	olderErr  error
)

func olderTuios(t *testing.T) string {
	t.Helper()
	olderOnce.Do(func() {
		dir, err := runScratchDir("tuios-e2e-older")
		if err != nil {
			olderErr = err
			return
		}
		bin := filepath.Join(dir, "tuios")
		build := goBuild("-ldflags", "-X main.version="+olderVersion, "-o", bin, "./cmd/tuios")
		build.Dir = "../.."
		if out, err := build.CombinedOutput(); err != nil {
			olderErr = &buildError{err: err, out: string(out)}
			return
		}
		if olderErr = os.Chmod(bin, 0o755); olderErr != nil {
			return
		}
		if resolved, err := filepath.EvalSymlinks(bin); err == nil {
			bin = resolved
		}
		olderBin = bin
	})
	if olderErr != nil {
		t.Fatalf("build tuios stamped %s: %v", olderVersion, olderErr)
	}
	return olderBin
}

func runAs(bin string) []string { return []string{"sh", "-c", "exec " + posixQuote(bin) + ` "$@"`} }

func daemonOn(t *testing.T, base, bin string) {
	t.Helper()
	startHandoffDaemon(t, base)
	if out, err := handoffCLI(t, base, 90*time.Second, "daemon", "upgrade", "--binary", bin); err != nil {
		t.Fatalf("move the daemon to %s: %v\n%s", bin, err, out)
	}
	awaitDaemonVersion(t, base, versionOf(bin))
}

func versionOf(bin string) string {
	switch bin {
	case olderBin:
		return olderVersion
	case newerBin:
		return newerVersion
	}
	return ""
}

func daemonVersion(t *testing.T, base string) string {
	t.Helper()
	res, err := callVerb(t, base, "hello", map[string]any{})
	if err != nil {
		return ""
	}
	v, _ := res["daemon_version"].(string)
	return v
}

func awaitDaemonVersion(t *testing.T, base, want string) {
	t.Helper()
	waitUntil(t, "the daemon runs "+want, 30*time.Second, func() (bool, string) {
		v := daemonVersion(t, base)
		return v == want, "the daemon runs " + v
	})
}

type offerLook struct {
	name, theme string
	env         []string
}

var offerLooks = []offerLook{
	{name: "dark"},
	{name: "light", theme: "catppuccin_latte"},
	{name: "16-colours", env: []string{"TERM=xterm", "COLORTERM="}},
}

func clickText(t *testing.T, term *tuitest.Terminal, text string) {
	t.Helper()
	row, col := findText(t, term, text)
	mouseClick(t, term, col+1, row, tuitest.MouseLeft, 0)
}

func dockHasDot(s tuitest.Screen) (col, row int, ok bool) {
	cols, rows := s.Size()
	for r := rows - 1; r >= max(rows-2, 0); r-- {
		for c := cols - 1; c >= 0; c-- {
			if ch := s.Cell(c, r).Content; ch == "●" || ch == "*" {
				return c, r, true
			}
		}
	}
	return 0, 0, false
}

// TestUpgradeOfferUpgradesTheDaemon is the offer the person asked for: a
// client of a newer build attaches to a daemon of an older one. A toast says
// the daemon runs an older version. A click opens a dialog that names both
// versions, the binary, and the panes that keep running. "Not now" closes it
// and leaves a dot on the dock, with no second toast. A click on the dot
// opens the dialog again, and Upgrade moves the daemon to the newer build in
// place: same daemon pid, same pane pid, and a toast that the client
// reattached. Each look saves the toast, the dialog, the dot and the result.
//
// The ways it can go wrong, each an assertion here: no toast, or one that
// offers a restart; a dialog that does not say what moves; a "Not now" that
// toasts again or leaves no dot; an upgrade that restarts the daemon or ends
// the pane.
func TestUpgradeOfferUpgradesTheDaemon(t *testing.T) {
	requireReal(t, "live upgrade execs a new binary")
	older, newer := olderTuios(t), newerTuios(t)
	for _, look := range offerLooks {
		t.Run(look.name, func(t *testing.T) {
			base := t.TempDir()
			if look.theme != "" {
				writeConfig(t, base, "[appearance]\ntheme = \""+look.theme+"\"\n")
			}
			daemonOn(t, base, older)
			const sess = "e2e-offer"
			win := newCommandWindow(t, base, sess, "shell", false, "sh")
			pids := panePIDs(t, base, sess)
			before := helloImage(t, base)
			art := artifactDir(t)
			pal := hostPalette(t, look.theme)

			env := append([]string{}, look.env...)
			env = append(env, handoffTestEnv()...)
			term := startIn(t, base, startOpts{cols: 150, rows: 40, args: []string{"attach", sess}, wrap: runAs(newer), env: env, daemonDefault: true})
			toast := "The daemon runs an older version, " + olderVersion
			if err := term.WaitForText(toast, bootTimeout); err != nil {
				t.Fatalf("ASSERTION: no toast said the daemon runs an older version: %v\n%s", err, term.Snapshot())
			}
			savePNG(t, term.Screen(), pal, art, "toast")

			clickText(t, term, "an older version")
			if err := term.WaitFor(func(s tuitest.Screen) bool {
				txt := s.Text()
				return strings.Contains(txt, "Upgrade the daemon?") && strings.Contains(txt, "keep running")
			}, uiTimeout); err != nil {
				t.Fatalf("ASSERTION: the dialog never showed what the upgrade moves: %v\n%s", err, term.Snapshot())
			}
			dialog := term.Screen().Text()
			for _, want := range []string{olderVersion, newerVersion, filepath.Base(filepath.Dir(newer)) + "/tuios", "Skip this version", "Not now", "Upgrade", "1 keep running"} {
				if !strings.Contains(dialog, want) {
					t.Errorf("ASSERTION: the dialog lacks %q:\n%s", want, dialog)
				}
			}
			savePNG(t, term.Screen(), pal, art, "dialog")

			if err := term.SendKeys(tuitest.Esc); err != nil {
				t.Fatal(err)
			}
			if err := term.WaitFor(func(s tuitest.Screen) bool {
				_, _, dot := dockHasDot(s)
				return dot && !strings.Contains(s.Text(), "Upgrade the daemon?")
			}, uiTimeout); err != nil {
				t.Fatalf("ASSERTION: \"Not now\" left no dot on the dock: %v\n%s", err, term.Snapshot())
			}
			savePNG(t, term.Screen(), pal, art, "not-now-dot")
			stayTrue(t, "the toast stays away after \"Not now\"", time.Second, func() (bool, string) {
				return !strings.Contains(term.Screen().Text(), toast), term.Snapshot()
			})

			col, row, _ := dockHasDot(term.Screen())
			mouseClick(t, term, col, row, tuitest.MouseLeft, 0)
			if err := term.WaitForText("1 keep running", uiTimeout); err != nil {
				t.Fatalf("ASSERTION: a click on the dot did not open the dialog: %v\n%s", err, term.Snapshot())
			}
			dialogReady(t)
			if err := term.SendKeys(tuitest.Enter); err != nil {
				t.Fatal(err)
			}
			if err := term.WaitForText("Upgrading the daemon", uiTimeout); err == nil {
				savePNG(t, term.Screen(), pal, art, "progress")
			}
			if err := term.WaitForText("The daemon was upgraded. tuios reattached.", 2*bootTimeout); err != nil {
				t.Fatalf("ASSERTION: the client never said it reattached after the upgrade: %v\n%s", err, term.Snapshot())
			}
			savePNG(t, term.Screen(), pal, art, "result")

			after := helloImage(t, base)
			if v := daemonVersion(t, base); v != newerVersion {
				t.Errorf("ASSERTION: the daemon runs %q after the upgrade, want %s", v, newerVersion)
			}
			if after.PID != before.PID {
				t.Errorf("ASSERTION: the daemon pid moved from %d to %d: it was restarted, not upgraded", before.PID, after.PID)
			}
			if got := panePIDs(t, base, sess); got[win] == 0 || got[win] != pids[win] {
				t.Errorf("ASSERTION: the shell had pid %d and %d after the upgrade", pids[win], got[win])
			}
			if _, _, dot := dockHasDot(term.Screen()); dot {
				t.Errorf("ASSERTION: the dock still shows the dot after the upgrade:\n%s", term.Snapshot())
			}
		})
	}
}

// TestUpgradeOfferLeavesKeysToTheApp: the version toast is passive. The
// client decides what to offer after it runs --version on the tuios on PATH,
// which takes 5 seconds here. A mode key pressed meanwhile reaches the app,
// and its notice stays on top when the toast arrives under it. The toast
// that buried the newer mode notice failed the mixed-versions test, where
// the dock never said "Window management mode".
func TestUpgradeOfferLeavesKeysToTheApp(t *testing.T) {
	requireReal(t, "the client runs the installed tuios to read its version")
	older, newer := olderTuios(t), newerTuios(t)
	base := t.TempDir()
	writeConfig(t, base, "[notifications]\nduration = 60\n")
	daemonOn(t, base, older)
	const sess = "e2e-offer-keys"
	newCommandWindow(t, base, sess, "shell", false, "sh")

	slow, err := runScratchDir("tuios-e2e-slow-path")
	if err != nil {
		t.Fatal(err)
	}
	script := "#!/bin/sh\nsleep 5\nexec " + posixQuote(newer) + " \"$@\"\n"
	if err := os.WriteFile(filepath.Join(slow, "tuios"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	env := append([]string{"PATH=" + slow + string(os.PathListSeparator) + os.Getenv("PATH")}, handoffTestEnv()...)
	term := startIn(t, base, startOpts{cols: 150, rows: 40, args: []string{"attach", sess}, wrap: runAs(newer), env: env, daemonDefault: true})
	if err := term.WaitForText("shell", bootTimeout); err != nil {
		t.Fatalf("the client never drew the pane: %v\n%s", err, term.Snapshot())
	}
	windowManagementMode(t, term)
	queued := func(s tuitest.Screen) bool {
		_, rows := s.Size()
		line := s.Line(rows - 1)
		return strings.Contains(line, "+1") || strings.Contains(line, "older version")
	}
	if err := term.WaitFor(queued, bootTimeout); err != nil {
		t.Fatalf("ASSERTION: the version toast never arrived: %v\n%s", err, term.Snapshot())
	}
	dock := term.Screen()
	_, rows := dock.Size()
	if line := dock.Line(rows - 1); !strings.Contains(line, "Window management mode") || strings.Contains(line, "older version") {
		t.Fatalf("ASSERTION: the version toast covers the newer mode notice:\n%s", term.Snapshot())
	}
	enterTerminalMode(t, term)
}

// TestUpgradeOfferRestartsThisWindow is the other way round: the daemon runs
// the newer build, and the newer build is installed on PATH, while this
// client runs the older one. The toast offers to restart this window on the
// newer build, and the dialog does it on the same terminal. The
// new client says it runs the daemon's version, and the pane kept its pid.
func TestUpgradeOfferRestartsThisWindow(t *testing.T) {
	requireReal(t, "the client execs a new binary")
	older, newer := olderTuios(t), newerTuios(t)
	base := t.TempDir()
	daemonOn(t, base, newer)
	const sess = "e2e-catch-up"
	win := newCommandWindow(t, base, sess, "shell", false, "sh")
	pids := panePIDs(t, base, sess)
	art := artifactDir(t)

	path := filepath.Dir(newer) + string(os.PathListSeparator) + os.Getenv("PATH")
	term := startIn(t, base, startOpts{cols: 150, rows: 40, args: []string{"attach", sess}, wrap: runAs(older), env: []string{"PATH=" + path}, daemonDefault: true})
	if err := term.WaitForText("The daemon runs a newer version, "+newerVersion, bootTimeout); err != nil {
		t.Fatalf("ASSERTION: no toast said the daemon runs a newer version: %v\n%s", err, term.Snapshot())
	}
	savePNG(t, term.Screen(), shot.XTermPalette(), art, "toast")
	clickText(t, term, "a newer version")
	if err := term.WaitForText("Restart this window?", uiTimeout); err != nil {
		t.Fatalf("ASSERTION: the click did not open the dialog: %v\n%s", err, term.Snapshot())
	}
	savePNG(t, term.Screen(), shot.XTermPalette(), art, "dialog")
	dialogReady(t)
	if err := term.SendKeys(tuitest.Enter); err != nil {
		t.Fatal(err)
	}
	want := "This window now runs " + newerVersion + ", the same version as the daemon."
	if err := term.WaitForText(want, 2*bootTimeout); err != nil {
		t.Fatalf("ASSERTION: the restarted window never said %q: %v\n%s", want, err, term.Snapshot())
	}
	savePNG(t, term.Screen(), shot.XTermPalette(), art, "result")
	if exe := processExe(windowPID(t, term)); exe != newer {
		t.Errorf("ASSERTION: the window runs %q after the restart, want %s", exe, newer)
	}
	if got := panePIDs(t, base, sess); got[win] == 0 || got[win] != pids[win] {
		t.Errorf("ASSERTION: the shell had pid %d and %d after the restart", pids[win], got[win])
	}
}

// TestUpgradeOfferOnlyNotesANewerDaemon: the daemon runs the newer build and
// nothing newer than this client is installed. The client says which
// versions run and offers nothing: no upgrade, no restart, no dot.
func TestUpgradeOfferOnlyNotesANewerDaemon(t *testing.T) {
	requireReal(t, "live upgrade execs a new binary")
	older, newer := olderTuios(t), newerTuios(t)
	base := t.TempDir()
	daemonOn(t, base, newer)
	const sess = "e2e-note"
	newCommandWindow(t, base, sess, "shell", false, "sh")
	term := startIn(t, base, startOpts{cols: 150, rows: 40, args: []string{"attach", sess}, wrap: runAs(older), daemonDefault: true})
	if err := term.WaitForText("The daemon runs "+newerVersion+". Nothing to upgrade.", bootTimeout); err != nil {
		t.Fatalf("ASSERTION: no note said there is nothing to upgrade: %v\n%s", err, term.Snapshot())
	}
	art := artifactDir(t)
	savePNG(t, term.Screen(), shot.XTermPalette(), art, "note")
	clickText(t, term, "Nothing to upgrade")
	if err := term.WaitForText("This window runs "+olderVersion, uiTimeout); err != nil {
		t.Errorf("ASSERTION: the opened note does not say which version this window runs: %v\n%s", err, term.Snapshot())
	}
	savePNG(t, term.Screen(), shot.XTermPalette(), art, "note-opened")
	txt := term.Screen().Text()
	if !strings.Contains(txt, "no newer tuios is installed here.") {
		t.Errorf("ASSERTION: the opened note does not say that no newer tuios is installed:\n%s", term.Snapshot())
	}
	if strings.Contains(txt, "Upgrade the daemon?") || strings.Contains(txt, "Restart this window?") {
		t.Errorf("ASSERTION: the note opened an offer:\n%s", term.Snapshot())
	}
	if _, _, dot := dockHasDot(term.Screen()); dot {
		t.Errorf("ASSERTION: the dock shows the upgrade dot for a note:\n%s", term.Snapshot())
	}
}

// TestUpgradeOfferNamesTheMachine: a client served by tuios ssh runs for a
// person on another machine, so it cannot upgrade the daemon. It names the
// machine that runs the daemon and the command to run there.
func TestUpgradeOfferNamesTheMachine(t *testing.T) {
	requireReal(t, "tuios ssh serves a client")
	for _, bin := range []string{"ssh", "ssh-keygen"} {
		if _, err := exec.LookPath(bin); err != nil {
			t.Skipf("%s is not installed", bin)
		}
	}
	older, newer := olderTuios(t), newerTuios(t)
	base := t.TempDir()
	daemonOn(t, base, older)
	key := filepath.Join(base, "id_ed25519")
	if out, err := exec.Command("ssh-keygen", "-q", "-t", "ed25519", "-N", "", "-f", key).CombinedOutput(); err != nil {
		t.Fatalf("ssh-keygen: %v: %s", err, out)
	}
	srv := startSSHServerWith(t, newer, base, "daemon", "--no-auth")
	term := tuitest.StartT(t, append([]string{"ssh"}, sshKeyArgs(key, srv.port, "visitor")...), tuitest.WithSize(150, 40))
	host, _ := os.Hostname()
	want := "Run 'tuios daemon upgrade' on " + host + "."
	if err := term.WaitForText(want, bootTimeout); err != nil {
		t.Fatalf("ASSERTION: the served client never named the command and the daemon's machine: %v\n%s", err, term.Snapshot())
	}
	art := artifactDir(t)
	savePNG(t, term.Screen(), shot.XTermPalette(), art, "toast")
	clickText(t, term, "Run 'tuios daemon upgrade'")
	both := squashed("The daemon there runs " + olderVersion + ", and this window runs " + newerVersion + ".")
	if err := term.WaitFor(func(s tuitest.Screen) bool {
		return strings.Contains(squashed(s.Text()), both)
	}, uiTimeout); err != nil {
		t.Errorf("ASSERTION: the opened message does not name both versions: %v\n%s", err, term.Snapshot())
	}
	savePNG(t, term.Screen(), shot.XTermPalette(), art, "toast-opened")
	if strings.Contains(term.Screen().Text(), "Upgrade the daemon?") {
		t.Errorf("ASSERTION: a served client offered to upgrade a daemon it cannot reach:\n%s", term.Snapshot())
	}
}
