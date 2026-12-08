package tuie2e

import (
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"testing"

	"github.com/Gaurav-Gosain/tuitest"
	"tuios.dev/shot"
)

var (
	stampedOnce sync.Once
	stampedBin  string
	stampedVer  string
	stampedErr  error
)

var notesFileRe = regexp.MustCompile(`^v(\d+)\.(\d+)\.(\d+)\.md$`)

func newestNotesVersion(t *testing.T) string {
	t.Helper()
	entries, err := os.ReadDir(filepath.Join("..", "..", "docs", "release-notes"))
	if err != nil {
		t.Fatal(err)
	}
	var best string
	var bestV [3]int
	for _, e := range entries {
		m := notesFileRe.FindStringSubmatch(e.Name())
		if m == nil {
			continue
		}
		var v [3]int
		for i := range v {
			v[i], _ = strconv.Atoi(m[i+1])
		}
		if best == "" || v[0] > bestV[0] || v[0] == bestV[0] && (v[1] > bestV[1] || v[1] == bestV[1] && v[2] > bestV[2]) {
			best, bestV = e.Name(), v
		}
	}
	if best == "" {
		t.Fatal("no release notes file in docs/release-notes")
	}
	return strings.TrimSuffix(best, ".md")
}

func releaseStampedTuios(t *testing.T) (bin, version string) {
	t.Helper()
	version = newestNotesVersion(t)
	stampedOnce.Do(func() {
		dir, err := runScratchDir("tuios-e2e-release-notes")
		if err != nil {
			stampedErr = err
			return
		}
		bin := filepath.Join(dir, "tuios")
		build := goBuild("-ldflags", "-X main.version="+strings.TrimPrefix(version, "v"), "-o", bin, "./cmd/tuios")
		build.Dir = "../.."
		if out, err := build.CombinedOutput(); err != nil {
			stampedErr = &buildError{err: err, out: string(out)}
			return
		}
		stampedBin, stampedVer = bin, version
	})
	if stampedErr != nil {
		t.Fatalf("build tuios stamped %s: %v", version, stampedErr)
	}
	return stampedBin, stampedVer
}

func releaseNotesTitle(version string) string { return "What is new in tuios " + version }

func seedOlderSidebarState(t *testing.T, base string) {
	t.Helper()
	p := sidebarStatePath(base)
	if err := os.MkdirAll(filepath.Dir(p), 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(`{"collapsed":false}`), 0o600); err != nil {
		t.Fatal(err)
	}
}

func startStamped(t *testing.T, base, bin string) *tuitest.Terminal {
	t.Helper()
	var term *tuitest.Terminal
	withBinary("", func() {
		tuiosBin = bin
		term = startIn(t, base, startOpts{cols: 120, rows: 40})
	})
	return term
}

func waitSeenVersion(t *testing.T, base, version string) {
	t.Helper()
	want := `"release_notes":"` + version + `"`
	waitUntil(t, "ASSERTION: sidebar.json records "+version, uiTimeout, func() (bool, string) {
		b, _ := os.ReadFile(sidebarStatePath(base))
		return strings.Contains(string(b), want), string(b)
	})
}

func assertNoReleaseNotes(t *testing.T, term *tuitest.Terminal, version, why string) {
	t.Helper()
	waitBoot(t, term)
	_ = term.WaitStable(uiTimeout)
	if strings.Contains(term.Screen().Text(), releaseNotesTitle(version)) {
		t.Fatalf("ASSERTION: the release notes opened %s\n%s", why, term.Snapshot())
	}
}

// TestReleaseNotesShowOnceAfterAnUpdate holds the release notes dialog after an update.
//
// A client stamped with the version of the newest docs/release-notes file
// shows those notes once, on its first start over a config.toml left by an
// older version. It records the version in sidebar.json, so the next start
// shows nothing. A first install (no config.toml) and startup.release_notes
// = false record the version and show nothing. The palette entry "Show the
// release notes" opens the dialog on any build.
//
// Failure modes this holds:
//   - the dialog never opens after an update (the version compare is wrong,
//     the embedded notes are stale, or the open is lost at startup);
//   - it opens on every start (the seen version is not saved or not read);
//   - it opens on a first install, where there was no update;
//   - it ignores startup.release_notes = false;
//   - esc does not close it;
//   - the palette entry is missing or does nothing.
//
// Negative control: drop the line in releaseNotesOnStart that opens the
// dialog, and TestReleaseNotesShowOnceAfterAnUpdate fails at its first wait.
// Drop the saveSidebarState call there, and the second start shows the notes
// again and the test fails.
func TestReleaseNotesShowOnceAfterAnUpdate(t *testing.T) {
	requireReal(t, "runs a binary stamped with a release version")
	bin, version := releaseStampedTuios(t)
	base := t.TempDir()
	seedOlderSidebarState(t, base)

	term := startStamped(t, base, bin)
	if err := term.WaitForText(releaseNotesTitle(version), bootTimeout); err != nil {
		t.Fatalf("ASSERTION: the release notes did not open after an update to %s: %v\n%s", version, err, term.Snapshot())
	}
	_ = term.WaitStable(uiTimeout)
	dir := artifactDir(t)
	savePNG(t, term.Screen(), shot.XTermPalette(), dir, "release-notes")
	saveArtifact(t, term, dir, "release-notes")
	waitSeenVersion(t, base, version)

	if err := term.SendKeys(tuitest.Esc); err != nil {
		t.Fatal(err)
	}
	if err := term.WaitFor(func(s tuitest.Screen) bool {
		return !strings.Contains(s.Text(), releaseNotesTitle(version))
	}, uiTimeout); err != nil {
		t.Fatalf("ASSERTION: esc did not close the release notes: %v\n%s", err, term.Snapshot())
	}
	term.Close()

	term = startStamped(t, base, bin)
	assertNoReleaseNotes(t, term, version, "a second time for the same version")
	savePNG(t, term.Screen(), shot.XTermPalette(), dir, "second-start")
	term.Close()
}

// TestReleaseNotesShowAfterAnUpdateWithoutSidebarState holds the update from
// a v0.13.3 state dir. v0.13.3 writes config.toml on its first start, and it
// writes sidebar.json only after the person changes the rail or the agent
// views. An update over a config.toml alone still shows the notes once.
//
// Failure modes this holds:
//   - the notes wait for a sidebar.json that v0.13.3 never wrote;
//   - they show again on the next start.
//
// Negative control: make releaseNotesOnStart show only when sidebar.json was
// found, and this test fails at its first wait.
func TestReleaseNotesShowAfterAnUpdateWithoutSidebarState(t *testing.T) {
	requireReal(t, "runs a binary stamped with a release version")
	bin, version := releaseStampedTuios(t)
	base := t.TempDir()
	if _, err := os.Stat(sidebarStatePath(base)); err == nil {
		t.Fatal("the state dir has a sidebar.json before the first start")
	}

	term := startStamped(t, base, bin)
	if _, err := os.Stat(filepath.Join(xdgDir(base, "XDG_CONFIG_HOME"), "tuios", "config.toml")); err != nil {
		t.Fatalf("the state dir has no config.toml from an earlier version: %v", err)
	}
	if err := term.WaitForText(releaseNotesTitle(version), bootTimeout); err != nil {
		t.Fatalf("ASSERTION: the release notes did not open after an update with no sidebar.json: %v\n%s", err, term.Snapshot())
	}
	_ = term.WaitStable(uiTimeout)
	dir := artifactDir(t)
	savePNG(t, term.Screen(), shot.XTermPalette(), dir, "release-notes-no-sidebar-state")
	waitSeenVersion(t, base, version)
	term.Close()

	term = startStamped(t, base, bin)
	assertNoReleaseNotes(t, term, version, "a second time after an update with no sidebar.json")
	term.Close()
}

// TestReleaseNotesStayClosedOnAFirstInstall starts with no config.toml, as a
// new install does. The welcome question shows and the notes do not. The
// first start records the version, so the second start, which now has a
// config.toml, does not show them either.
//
// Negative control: return from releaseNotesOnStart on a first start before
// it saves sidebar.json, and the second start shows the notes.
func TestReleaseNotesStayClosedOnAFirstInstall(t *testing.T) {
	requireReal(t, "runs a binary stamped with a release version")
	bin, version := releaseStampedTuios(t)
	base := t.TempDir()
	useShippedLooks(base)
	term := startStamped(t, base, bin)
	waitBoot(t, term)
	if err := term.WaitForText(welcomeQuestion, uiTimeout); err != nil {
		t.Fatalf("the first install did not ask the welcome question: %v\n%s", err, term.Snapshot())
	}
	assertNoReleaseNotes(t, term, version, "on a first install")
	waitSeenVersion(t, base, version)
	term.Close()

	term = startStamped(t, base, bin)
	assertNoReleaseNotes(t, term, version, "on the second start of a new install")
	savePNG(t, term.Screen(), shot.XTermPalette(), artifactDir(t), "new-install-second-start")
	term.Close()
}

func TestReleaseNotesSettingOff(t *testing.T) {
	requireReal(t, "runs a binary stamped with a release version")
	bin, version := releaseStampedTuios(t)
	base := t.TempDir()
	seedOlderSidebarState(t, base)
	cfg := filepath.Join(xdgDir(base, "XDG_CONFIG_HOME"), "tuios", "config.toml")
	if err := os.MkdirAll(filepath.Dir(cfg), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(cfg, []byte("[startup]\nrelease_notes = false\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	term := startStamped(t, base, bin)
	assertNoReleaseNotes(t, term, version, "with startup.release_notes = false")
	waitSeenVersion(t, base, version)
	term.Close()
}

func TestReleaseNotesFromThePalette(t *testing.T) {
	version := newestNotesVersion(t)
	term, _ := start(t, startOpts{cols: 120, rows: 40})
	waitBoot(t, term)
	runPaletteRow(t, term, "release notes", "Show the release notes", releaseNotesTitle(version))
	if err := term.SendKeys("q"); err != nil {
		t.Fatal(err)
	}
	if err := term.WaitFor(func(s tuitest.Screen) bool {
		return !strings.Contains(s.Text(), releaseNotesTitle(version))
	}, uiTimeout); err != nil {
		t.Fatalf("ASSERTION: q did not close the release notes: %v\n%s", err, term.Snapshot())
	}
}
