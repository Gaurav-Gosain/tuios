//go:build unix

package app

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/Gaurav-Gosain/tuios/internal/composer"
	"github.com/Gaurav-Gosain/tuios/internal/imagekind"
	"github.com/Gaurav-Gosain/tuios/internal/session"
)

func pictureDir(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	t.Setenv("TMPDIR", dir)
	return dir
}

func writeDrop(t *testing.T, dir, name string, data []byte) string {
	t.Helper()
	p := filepath.Join(dir, name)
	if err := os.WriteFile(p, data, 0o600); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestPicturePasteRequiresOneFreshTempFile(t *testing.T) {
	outside := t.TempDir()
	dir := pictureDir(t)
	private := writeDrop(t, outside, "private.png", fakePNG)
	fresh := writeDrop(t, dir, "fresh", fakePNG)
	link := filepath.Join(dir, "link.png")
	if err := os.Symlink(fresh, link); err != nil {
		t.Fatal(err)
	}
	parent := filepath.Join(dir, "linked")
	if err := os.Symlink(outside, parent); err != nil {
		t.Fatal(err)
	}
	hard := filepath.Join(dir, "hard.png")
	if err := os.Link(private, hard); err != nil {
		t.Fatal(err)
	}
	old := writeDrop(t, dir, "old.png", fakePNG)
	future := writeDrop(t, dir, "future.png", fakePNG)
	for path, dt := range map[string]time.Duration{old: -2 * time.Minute, future: time.Minute} {
		when := time.Now().Add(dt)
		if err := os.Chtimes(path, when, when); err != nil {
			t.Fatal(err)
		}
	}
	big := writeDrop(t, dir, "big.png", fakePNG)
	if err := os.Truncate(big, session.PasteImageMaxBytes+1); err != nil {
		t.Fatal(err)
	}
	for name, path := range map[string]string{
		"private":       writeDrop(t, outside, "other.png", fakePNG),
		"symlink":       link,
		"hard link":     hard,
		"linked folder": filepath.Join(parent, "other.png"),
		"old":           old,
		"future":        future,
		"large":         big,
		"folder":        dir,
		"fake":          writeDrop(t, dir, "rex-clipboard-test.png", []byte("text")),
		"bmp":           writeDrop(t, dir, "screen.bmp", []byte("BM"+strings.Repeat("x", 30))),
		"multiple":      fresh + " " + fresh,
	} {
		t.Run(name, func(t *testing.T) {
			m, typed, calls := imagePasteOS(t, &fakeClipboard{})
			m.IsDaemonSession = true
			m.AttachedHost = "build"
			runMsg(t, m, m.DropPaste(path))
			if !m.CopyDialogOpen() || len(*calls) != 0 || typed.Len() != 0 {
				t.Fatalf("expected confirmation for %q", path)
			}
			d := m.transfers.dialog
			if d.list.Cursor != 0 || !slices.Equal(d.rows, []string{"Send", "Paste the path", "Cancel"}) {
				t.Errorf("choices %v, row %d", d.rows, d.list.Cursor)
			}
			if name == "multiple" && (!strings.Contains(d.lines()[0], "2 files") || d.drop.size != int64(2*len(fakePNG))) {
				t.Errorf("wrong count or size: %v", d.lines())
			}
			m.CopyDialogKey("down", "")
			m.CopyDialogKey("enter", "")
			if typed.String() != path {
				t.Errorf("got %q, want original %q", typed.String(), path)
			}
		})
	}
}

func TestPicturePasteSendsTheCheckedBytes(t *testing.T) {
	for _, attached := range []bool{false, true} {
		m, typed, calls := imagePasteOS(t, &fakeClipboard{})
		m.IsDaemonSession = true
		if attached {
			m.AttachedHost = "build"
		} else {
			m.Windows[0].Host = "build"
		}
		path := writeDrop(t, pictureDir(t), "my picture", fakePNG)
		probe := m.DropPaste("'" + path + "' ")()
		writeDrop(t, filepath.Dir(path), filepath.Base(path), []byte("changed"))
		send := m.applyDropProbe(probe.(dropProbeMsg))
		if m.CopyDialogOpen() || send == nil {
			t.Fatal("a fresh picture asked for confirmation")
		}
		m.ShowNotification("Terminal mode", "info", 2*time.Second)
		batch := send().(tea.BatchMsg)
		runMsg(t, m, batch[0])
		if len(*calls) != 1 || (*calls)[0]["verb"] != "paste-image" || (*calls)[0]["content"] != base64.StdEncoding.EncodeToString(fakePNG) {
			t.Fatalf("wrong image call: %v", *calls)
		}
		if !strings.Contains(typed.String(), "tuios-paste-1.png") || lastMessage(m) != "Picture sent to build" {
			t.Fatalf("paste %q, notice %q", typed.String(), lastMessage(m))
		}
		runMsg(t, m, batch[1])
		if lastMessage(m) != "Picture sent to build" {
			t.Fatal("late progress hid the result")
		}
	}
}

func TestPicturePasteFailureOffersThePath(t *testing.T) {
	m, typed, _ := imagePasteOS(t, &fakeClipboard{})
	m.IsDaemonSession = true
	m.AttachedHost = "build"
	m.imagePaste.call = func(string, map[string]any, time.Duration) (json.RawMessage, error) {
		return nil, errors.New("offline")
	}
	path := writeDrop(t, pictureDir(t), "screen.png", fakePNG)
	send := m.applyDropProbe(m.DropPaste(path)().(dropProbeMsg))
	if send == nil {
		t.Fatal("no send")
	}
	batch := send().(tea.BatchMsg)
	runMsg(t, m, batch[1])
	if !strings.Contains(lastMessage(m), "Sending picture to build") {
		t.Fatalf("missing progress: %q", lastMessage(m))
	}
	runMsg(t, m, batch[0])
	if !m.CopyDialogOpen() || typed.Len() != 0 || len(m.Notifications) != 1 || !strings.Contains(lastMessage(m), "offline") {
		t.Fatalf("missing failure dialog: %v", m.Notifications)
	}
	m.CopyDialogActivate(1)
	if typed.String() != path {
		t.Fatalf("got %q", typed.String())
	}
}

func TestPicturePasteIntoAgentDraft(t *testing.T) {
	for _, data := range [][]byte{fakePNG, {0xff, 0xd8, 0xff}, []byte("GIF89a"), []byte("RIFF0000WEBP"), []byte("II*\x00"), []byte("\x00\x00\x00\x10ftypheic0000")} {
		m, _ := replyOS(t)
		if !m.openHostReply("build", "work", "w-2", "agent", "") {
			t.Fatal("no editor")
		}
		ed := m.Inbox.reply.editor
		dir := pictureDir(t)
		path := writeDrop(t, dir, "picture", data)
		runMsg(t, m, m.inboxReplyPasteCmd(ed, path))
		if n, _ := ed.comp.Images(); n != 1 || m.CopyDialogOpen() {
			t.Fatalf("picture %q did not attach: %q", data, ed.comp.Text())
		}
		path = writeDrop(t, dir, "notes.png", []byte("plain text"))
		runMsg(t, m, m.inboxReplyPasteCmd(ed, path))
		if !m.CopyDialogOpen() {
			t.Fatal("non-picture skipped confirmation")
		}
		m.CopyDialogActivate(1)
		if !strings.Contains(ed.comp.Text(), path) {
			t.Fatalf("path missing from draft %q", ed.comp.Text())
		}
	}
}

func TestPicturePasteToAgentMailStaysInItsDraft(t *testing.T) {
	m, _ := replyOS(t)
	m.Windows[0].Host = "build"
	st := &m.AgentMail
	st.Composing = true
	st.Comp = m.newMailDraft(m.Windows[0].ID)
	path := writeDrop(t, pictureDir(t), "photo", fakePNG)
	stale := m.AgentMailPaste(path)
	st.Comp = m.newMailDraft(m.Windows[0].ID)
	runMsg(t, m, stale)
	if st.Comp.Text() != "" {
		t.Fatal("a closed draft changed the new draft")
	}
	runMsg(t, m, m.AgentMailPaste(path))
	if n, _ := st.Comp.Images(); n != 1 {
		t.Fatal("the picture did not attach")
	}
}

func TestPicturePasteRequiresLocalInput(t *testing.T) {
	m, _, _ := imagePasteOS(t, &fakeClipboard{})
	m.IsDaemonSession = true
	path := writeDrop(t, pictureDir(t), "picture", fakePNG)
	if m.DropPaste(path) != nil {
		t.Fatal("intercepted a local paste")
	}
	m.AttachedHost = "build"
	m.ProcessingRemoteKeys = true
	if m.DropPaste(path) != nil {
		t.Fatal("probed a path from send-keys")
	}
}

func TestTheComposerAndTheDaemonKnowTheSamePictures(t *testing.T) {
	pad := strings.Repeat("\x00", 40)
	for _, head := range []string{"\x89PNG\r\n\x1a\n", "\xff\xd8\xff", "GIF87a", "GIF89a", "RIFF0000WEBP", "BM", "II*\x00", "MM\x00*", "0000ftypheic", "0000ftypheix", "0000ftyphevc", "0000ftyphevx", "0000ftypmp42", "text", ""} {
		data := []byte(head + pad)
		if a, b := composer.SniffImage(data), imagekind.Sniff(data); a != b {
			t.Errorf("%q: the composer says %q, the daemon says %q", head, a, b)
		}
	}
}
