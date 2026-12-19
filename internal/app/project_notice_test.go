//go:build !js

package app

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Gaurav-Gosain/tuios/internal/projectnotice"
	"github.com/Gaurav-Gosain/tuios/internal/tape/trust"
)

type noticeRig struct {
	state, project string
	store          *trust.Store
}

func newNoticeRig(t *testing.T, text string) *noticeRig {
	t.Helper()
	r := &noticeRig{state: t.TempDir(), project: t.TempDir()}
	if err := os.Mkdir(filepath.Join(r.project, ".git"), 0o755); err != nil {
		t.Fatal(err)
	}
	p := filepath.Join(r.project, projectnotice.RelPath)
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
	store, err := trust.LoadFromPath(filepath.Join(t.TempDir(), "trust.toml"))
	if err != nil {
		t.Fatal(err)
	}
	r.store = store
	return r
}

func (r *noticeRig) trust(t *testing.T) {
	t.Helper()
	n := projectnotice.Check(r.store, filepath.Join(r.project, projectnotice.RelPath))
	if err := r.store.Trust(n.Path, n.Hash); err != nil {
		t.Fatal(err)
	}
}

func (r *noticeRig) open(t *testing.T) *OS {
	t.Helper()
	m := newNarrowOS(t, 120, 40)
	prev := sidebarStateDir
	sidebarStateDir = func() string { return r.state }
	t.Cleanup(func() { sidebarStateDir = prev })
	m.loadSidebarState()
	m.tapeDetect.store = r.store
	m.checkProjectNotice(filepath.Join(r.project, "sub"))
	return m
}

func noticeHint(m *OS) bool {
	for _, n := range m.Notifications {
		if strings.Contains(n.Message, "tuios notice trust") {
			return true
		}
	}
	return false
}

// TestProjectNoticeWaitsForTrust: an untrusted notice opens no card and
// gives one hint, once. After trust the card opens, once by default.
func TestProjectNoticeWaitsForTrust(t *testing.T) {
	r := newNoticeRig(t, "# Read me\n\nRun `just test` before a push.")
	m := r.open(t)
	if m.ProjectNoticeOpen() {
		t.Fatal("an untrusted notice opened the card")
	}
	if !noticeHint(m) {
		t.Fatal("an untrusted notice gave no hint")
	}
	if again := r.open(t); noticeHint(again) {
		t.Error("the hint showed a second time for the same file")
	}

	r.trust(t)
	m = r.open(t)
	if !m.ProjectNoticeOpen() {
		t.Fatal("a trusted notice opened no card")
	}
	if m.projectNotice.title != "Notice for "+filepath.Base(r.project) {
		t.Errorf("title = %q", m.projectNotice.title)
	}
	if layers := m.renderProjectNotice(nil); len(layers) != 1 {
		t.Fatalf("render made %d layers, want 1", len(layers))
	}
	if !m.ProjectNoticeEsc() || m.ProjectNoticeOpen() {
		t.Fatal("esc did not close the card")
	}
	if again := r.open(t); again.ProjectNoticeOpen() {
		t.Error("a once notice opened a second time")
	}
}

func TestProjectNoticeAlwaysShows(t *testing.T) {
	r := newNoticeRig(t, "+++\ntitle = \"Before you push\"\nshow = \"always\"\n+++\nRun the tests.")
	r.trust(t)
	for i := range 2 {
		m := r.open(t)
		if !m.ProjectNoticeOpen() || m.projectNotice.title != "Before you push" {
			t.Fatalf("open %d: card %v, title %q", i, m.ProjectNoticeOpen(), m.projectNotice.title)
		}
	}
}

// TestProjectNoticeLeavesEscToOverlays: with another overlay up, esc goes to
// that overlay and the card stays.
func TestProjectNoticeLeavesEscToOverlays(t *testing.T) {
	r := newNoticeRig(t, "Hello")
	r.trust(t)
	m := r.open(t)
	m.ShowCommandPalette = true
	if m.ProjectNoticeEsc() || !m.ProjectNoticeOpen() {
		t.Fatal("the card took esc from the palette")
	}
	m.ShowCommandPalette = false
	m.renderProjectNotice(nil)
	rc := m.projectNotice.rect
	if m.ProjectNoticeClick(rc.X0-1, rc.Y0) {
		t.Fatal("a click left of the card closed it")
	}
	if !m.ProjectNoticeClick(rc.X0+1, rc.Y0+1) || m.ProjectNoticeOpen() {
		t.Fatal("a click on the card did not close it")
	}
}
