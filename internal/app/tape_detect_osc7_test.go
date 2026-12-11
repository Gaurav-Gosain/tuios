package app

import (
	"os"
	"testing"

	"github.com/Gaurav-Gosain/tuios/internal/config"
)

// TestTapeIgnoresAFolderTheShellIsNotIn: a pane names its folder with OSC 7,
// and any program in the pane can print that sequence. Project tape detection
// must not take the word of the pane over the folder its shell is in, or
// printed bytes play a tape the person trusted for one folder into a pane
// that is somewhere else. The test process stands in for the pane's shell,
// and t.Chdir moves it.
func TestTapeIgnoresAFolderTheShellIsNotIn(t *testing.T) {
	trusted := func(t *testing.T, mode string) (*OS, string) {
		t.Helper()
		m, store := newDetectOS(t, mode)
		dir := tapeDir(t, "Scope current\nType \"echo ran\" Enter\n")
		res := checkTape(t, store, dir)
		if err := store.Trust(res.Path, res.Hash); err != nil {
			t.Fatalf("trust: %v", err)
		}
		m.Windows[0].ShellPgid = os.Getpid()
		return m, dir
	}

	t.Run("announced in auto mode", func(t *testing.T) {
		m, dir := trusted(t, config.TapeAutorunAuto)
		t.Chdir(t.TempDir())
		drive(t, m, "focused", "file://localhost"+dir)
		if m.ScriptMode {
			t.Fatalf("ASSERTION: a pane whose shell is not in %s announced it and its trusted tape played", dir)
		}
	})

	t.Run("announced in ask mode", func(t *testing.T) {
		m, dir := trusted(t, config.TapeAutorunAsk)
		t.Chdir(t.TempDir())
		drive(t, m, "focused", "file://localhost"+dir)
		if _, ok := m.tapeIndicatorStatus(); ok {
			t.Fatalf("ASSERTION: a pane whose shell is not in %s announced it and got the banner of its tape", dir)
		}
	})

	t.Run("focus on a pane that announced it", func(t *testing.T) {
		m, dir := trusted(t, config.TapeAutorunAuto)
		t.Chdir(t.TempDir())
		m.Windows[0].Cwd = dir
		if cmd := m.tapeFollowFocus(); cmd != nil {
			m.handleTapeDebounce(m.tapeDetect.gen)
		}
		if m.ScriptMode {
			t.Fatalf("ASSERTION: focus on a pane whose shell is not in %s played its trusted tape", dir)
		}
	})

	t.Run("a pane of a daemon on another machine", func(t *testing.T) {
		m, dir := trusted(t, config.TapeAutorunAuto)
		t.Chdir(dir)
		m.AttachedHost = "build-box"
		drive(t, m, "focused", "file://localhost"+dir)
		if m.ScriptMode {
			t.Fatalf("ASSERTION: a pane of a daemon on another machine announced %s and the local trusted tape there played", dir)
		}
	})

	t.Run("shell really there", func(t *testing.T) {
		m, dir := trusted(t, config.TapeAutorunAuto)
		t.Chdir(dir)
		drive(t, m, "focused", "file://localhost"+dir)
		if !m.ScriptMode {
			t.Fatalf("a pane whose shell is in %s did not play its trusted tape", dir)
		}
	})
}
