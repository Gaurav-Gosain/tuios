package app

import (
	"os"
	"strings"
	"testing"
	"time"

	"github.com/Gaurav-Gosain/tuios/internal/config"
	"github.com/Gaurav-Gosain/tuios/internal/federation"
	"github.com/Gaurav-Gosain/tuios/internal/framecache"
	"github.com/Gaurav-Gosain/tuios/internal/session"
)

func frameTestOS(t *testing.T) *OS {
	t.Helper()
	framecache.RemoveAll()
	t.Cleanup(func() { framecache.SetOff(false); framecache.RemoveAll() })
	w := newTestWindow(t, "frame-0001", 60, 10)
	w.DaemonMode, w.PTYID = true, "pty-0001"
	m := newTestOS(w)
	m.DaemonClient = session.NewTUIClient()
	m.UserConfig = config.DefaultConfig()
	m.SessionName = "secrets"
	m.Width, m.Height = 80, 24
	return m
}

func onDisk(host, name string) bool {
	_, err := os.Stat(framecache.Path(host, name))
	return err == nil
}

func waitFrame(t *testing.T, host, name string, want bool) {
	t.Helper()
	for end := time.Now().Add(5 * time.Second); onDisk(host, name) != want; time.Sleep(5 * time.Millisecond) {
		if time.Now().After(end) {
			t.Fatalf("the saved screen of %s on %s: on disk %v, want %v", name, host, !want, want)
		}
	}
}

// TestNoScreenIsSavedWithHistoryOff: persist_scrollback = false keeps what the
// panes print off the disk, the last screen of a session included. The switch
// still draws the session at once, from memory.
func TestNoScreenIsSavedWithHistoryOff(t *testing.T) {
	m := frameTestOS(t)
	m.captureSwitchFrame()
	waitFrame(t, federation.LocalHostName, "secrets", true)

	off := false
	cfg := config.DefaultConfig()
	cfg.Daemon.PersistScrollback = &off
	m.ApplyReloadedConfig(cfg)
	if _, err := os.Stat(framecache.Dir()); !os.IsNotExist(err) {
		t.Fatalf("the folder with the screens is still there after the setting was turned off: %v", err)
	}

	m.SessionName = "other"
	m.captureSwitchFrame()
	key := switchFrameKey("", "other")
	f := m.switchFrameOf(key)
	if f == nil || !m.switchFrameFits(f) {
		t.Fatal("the screen is not in memory, so a switch back does not draw it at once")
	}
	saveSwitchFrame(framecache.Dir(), key, f)
	if _, err := os.Stat(framecache.Dir()); !os.IsNotExist(err) {
		t.Fatalf("a screen was saved with the setting off: %v", err)
	}
}

// TestScreenGoesWithItsSession: a session that ended and a host that was
// removed leave no screen behind, in memory or on disk.
func TestScreenGoesWithItsSession(t *testing.T) {
	m := frameTestOS(t)
	put := func(host, name string) *switchFrame {
		f := &switchFrame{text: "export TOKEN=hunter2", w: 1, h: 1, at: time.Now()}
		if m.switchFrames.byKey == nil {
			m.switchFrames.byKey = map[string]*switchFrame{}
		}
		m.switchFrames.byKey[switchFrameKey(host, name)] = f
		saveSwitchFrame(framecache.Dir(), switchFrameKey(host, name), f)
		if !onDisk(host, name) {
			t.Fatalf("no screen was saved for %s on %s", name, host)
		}
		return f
	}
	local := federation.LocalHostName
	put(local, "here")
	put("build", "kept")
	ended := put("build", "ended")
	put("quiet", "unlisted")
	put("gone", "s")

	up := string(federation.StatusUp)
	m.applyFederationSnapshot(FederationHostsMsg{Configured: 2, Snapshot: FederationSnapshot{Hosts: []FederationHost{
		{Name: local, Status: up, Listed: true, Sessions: []FederationSession{{Name: "here"}}},
		{Name: "build", Status: up, Listed: true, Sessions: []FederationSession{{Name: "kept"}}},
		{Name: "quiet", Status: "unreachable"},
	}}})
	waitFrame(t, "build", "ended", false)
	waitFrame(t, "gone", "s", false)
	for _, k := range [][2]string{{local, "here"}, {"build", "kept"}, {"quiet", "unlisted"}} {
		if !onDisk(k[0], k[1]) || m.switchFrames.byKey[switchFrameKey(k[0], k[1])] == nil {
			t.Errorf("the screen of %s on %s is gone, but the session is not", k[1], k[0])
		}
	}
	for key := range m.switchFrames.byKey {
		if strings.HasSuffix(key, "ended") || strings.HasPrefix(key, "gone") {
			t.Errorf("the screen %q is still in memory", key)
		}
	}
	saveSwitchFrame(framecache.Dir(), switchFrameKey("build", "ended"), ended)
	if onDisk("build", "ended") {
		t.Error("a save that was late wrote the screen of an ended session again")
	}
	m.applyFederationSnapshot(FederationHostsMsg{})
	if !onDisk("build", "kept") {
		t.Error("a poll that failed deleted the screens")
	}
	m.forgetSwitchFrame("", "here")
	if onDisk(local, "here") {
		t.Error("the screen of a killed session is still on disk")
	}
}
