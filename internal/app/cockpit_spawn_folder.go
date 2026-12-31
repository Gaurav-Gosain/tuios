package app

import (
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/Gaurav-Gosain/tuios/internal/sortx"

	tea "charm.land/bubbletea/v2"

	"github.com/Gaurav-Gosain/tuios/internal/pathroot"
)

const spawnFoldersKept = 8

const spawnFolderRows = 10

const spawnFolderLabelMax = 56

const (
	spawnFolderFieldMin = 16
	spawnFolderFieldMax = 48
)

func spawnFolderText(dir string) string {
	return pathroot.ContractUserHome(dir)
}

func (s *spawnSheet) folderPending() bool {
	if s.folderEd == nil {
		return false
	}
	text := strings.TrimSpace(s.folderEd.Text())
	return text != spawnFolderText(s.folder) && text != s.folder
}

func (m *OS) spawnFolderLeft(s *spawnSheet, before spawnField) tea.Cmd {
	if m.Inbox.ck.spawn != s || before != spFolder || s.field == spFolder || s.starting || !s.folderPending() {
		return nil
	}
	cmd, _ := m.spawnApplyFolder(s)
	return cmd
}

func (m *OS) spawnApplyFolder(s *spawnSheet) (tea.Cmd, bool) {
	text := strings.TrimSpace(s.folderEd.Text())
	if text == "" || m.LearnMode {
		s.folderEd.SetText(spawnFolderText(s.folder))
		return nil, true
	}
	dir := pathroot.ExpandHome(text)
	if !filepath.IsAbs(dir) {
		dir = filepath.Join(s.folder, dir)
	}
	dir = filepath.Clean(dir)
	if dir == s.folder {
		s.folderEd.SetText(spawnFolderText(dir))
		return nil, true
	}
	info, err := os.Stat(dir)
	switch {
	case err != nil:
		s.field, s.list, s.notice = spFolder, false, "The folder "+printableTitle(text)+" does not exist."
		return nil, false
	case !info.IsDir():
		s.field, s.list, s.notice = spFolder, false, printableTitle(text)+" is not a folder."
		return nil, false
	}
	s.folder, s.notice, s.read = dir, "", false
	s.folderEd.SetText(spawnFolderText(dir))
	s.repo, s.head, s.origin, s.dirty, s.branches = "", "", "", 0, nil
	s.placeSeq++
	s.placing, s.place, s.placeErr = false, nil, ""
	s.base.Clear()
	m.spawnWireTask(s)
	return spawnInfoCmd(s.gen, dir), true
}

func (m *OS) spawnFolderItems(cur string) []spawnItem {
	var out []spawnItem
	add := func(dir, note string) {
		if dir == "" || len(out) >= spawnFolderRows {
			return
		}
		for _, it := range out {
			if it.value == dir {
				return
			}
		}
		out = append(out, spawnItem{label: spawnTailTrunc(spawnFolderText(dir), spawnFolderLabelMax), value: dir, note: note})
	}
	add(cur, "this pane")
	for _, w := range m.Windows {
		if w == nil || !m.paneIsLocal(w) {
			continue
		}
		if dir, ok := paneShellDir(w, true); ok {
			add(dir, "open pane")
		}
	}
	for _, dir := range m.Inbox.ck.spawnFolders {
		if info, err := os.Stat(dir); err == nil && info.IsDir() {
			add(dir, "past agent")
		}
	}
	return out
}

func (m *OS) spawnRememberFolder(dir string) {
	if dir == "" {
		return
	}
	ck := &m.Inbox.ck
	kept := append([]string{dir}, sortx.DeleteFunc(slices.Clone(ck.spawnFolders), func(d string) bool { return d == dir })...)
	ck.spawnFolders = kept[:min(len(kept), spawnFoldersKept)]
	m.saveSidebarState()
}
