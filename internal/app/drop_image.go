package app

import (
	"os"
	"path/filepath"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/Gaurav-Gosain/tuios/internal/imagekind"
	"github.com/Gaurav-Gosain/tuios/internal/session"
	"github.com/Gaurav-Gosain/tuios/internal/units"
)

// A path can come from any pasted text. Only send a snapshot of the file
// we checked, never the path for the daemon to reopen.
func temporaryPicture(path string, before os.FileInfo) []byte {
	if !before.Mode().IsRegular() || before.Size() <= 0 || before.Size() > session.PasteImageMaxBytes || !singleOwnedFile(before) {
		return nil
	}
	tmp := filepath.Clean(os.TempDir())
	dir, err := filepath.EvalSymlinks(tmp)
	if err != nil || !filepath.IsAbs(dir) || filepath.Dir(dir) == dir {
		return nil
	}
	rel, err := filepath.Rel(tmp, path)
	if err != nil || !filepath.IsLocal(rel) {
		rel, err = filepath.Rel(dir, path)
		if err != nil || !filepath.IsLocal(rel) {
			return nil
		}
	}
	resolved, err := filepath.EvalSymlinks(path)
	if err != nil || resolved != filepath.Join(dir, rel) {
		return nil
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return nil
	}
	defer root.Close()
	f, err := root.OpenFile(rel, os.O_RDONLY|openNonblock, 0)
	if err != nil {
		return nil
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil || !os.SameFile(info, before) || !singleOwnedFile(info) || info.Size() != before.Size() {
		return nil
	}
	if age := time.Since(info.ModTime()); age < 0 || age > time.Minute {
		return nil
	}
	data := make([]byte, info.Size())
	if _, err := f.ReadAt(data, 0); err != nil {
		return nil
	}
	switch imagekind.Sniff(data) {
	case "png", "jpeg", "gif", "webp", "tiff", "heic":
		return data
	}
	return nil
}

type pictureSend struct {
	ask  dropAsk
	done bool
}

type pictureProgressMsg struct{ send *pictureSend }

func (m *OS) sendPicture(ask dropAsk, data []byte) tea.Cmd {
	w := m.windowByID(ask.window)
	if w == nil || !m.IsDaemonSession || (w.Host != "" && m.AttachedHost != "") || (w.Host != ask.host && m.AttachedHost != ask.host) {
		m.ShowNotification("The destination changed. Paste the picture again.", "warning", m.Settings.NotificationDuration)
		return nil
	}
	p := &pictureSend{ask: ask}
	cmd := m.deliverImageCmd(ask.window, data, p)
	if cmd == nil {
		m.openCopyDialog(&copyDialog{kind: copyDialogDrop, drop: &ask})
		return nil
	}
	return tea.Batch(cmd, tea.Tick(500*time.Millisecond, func(time.Time) tea.Msg { return pictureProgressMsg{p} }))
}

func (p *pictureSend) progress() string {
	return "Sending picture to " + transferPlace(p.ask.host) + " (" + units.Bytes(p.ask.size) + ")"
}
