package main

import (
	"github.com/Gaurav-Gosain/mygo/ui"

	"github.com/Gaurav-Gosain/tuios/internal/config"
	"github.com/Gaurav-Gosain/tuios/internal/guios/client"
	"github.com/Gaurav-Gosain/tuios/internal/guios/proto"

	"github.com/Gaurav-Gosain/tuios/cmd/guios/locales"
)

var fileRowActions = []string{
	"file_create", "file_rename", "file_delete", "file_delete_forever", "file_edit",
	"file_copy_path", "file_open_system", "file_send", "file_insert_path",
}

var fileRowKeys = map[string][]keyChord{
	"file_create":         {{0, ui.KeyA}},
	"file_rename":         {{0, ui.KeyR}},
	"file_delete":         {{0, ui.KeyD}},
	"file_delete_forever": {{ui.Shift, ui.KeyD}},
	"file_edit":           {{ui.Shift, ui.KeyEnter}},
	"file_copy_path":      {{ui.Shift, ui.KeyY}},
	"file_open_system":    {{0, ui.KeyO}},
	"file_send":           {{ui.Shift, ui.KeyS}},
	"file_insert_path":    {{ui.Shift, ui.KeyI}},
}

func init() {
	for _, id := range fileRowActions {
		idActions[id] = true
		nativeActions[id] = true
	}
}

func (a *App) fileRowTreeKeys(tree ui.Element, s *proto.Session, it fileItem) {
	for _, id := range fileRowActions {
		if a.viewHit(tree, config.TableSidebarFiles, id, fileRowKeys[id]...) {
			a.fileRowAction(s, it, id)
			return
		}
	}
}

func (a *App) fileRowFromPalette(id string) {
	s := a.session(a.selected)
	fs := &a.side.files
	if s == nil || fs.at == nil || fs.at.path != fs.cursor || fs.atSession != s.ID {
		a.toast(locales.FilesPickRowFirst())
		return
	}
	a.fileRowAction(s, *fs.at, id)
}

func (a *App) fileRowAction(s *proto.Session, it fileItem, id string) {
	root, _ := a.filesRoot(s)
	if root == nil {
		return
	}
	pane := root.ID
	h := a.hostOf(pane)
	dir, rel := it.parent, it.parentRel
	if it.Dir {
		dir, rel = it.path, it.rel
	}
	switch id {
	case "file_create":
		a.startCreate(s, pane, dir, rel, false)
	case "file_rename":
		a.startRenameEntry(s, pane, it)
	case "file_delete":
		a.askDelete(pane, it)
	case "file_delete_forever":
		a.askDeleteForever(h, it)
	case "file_edit":
		if it.Dir {
			a.toast(locales.FilesEditNeedsFile())
			return
		}
		a.split(s, proto.CreateParams{Split: a.focusOf(s), Direction: "down", Command: editorCommand(h, it.path)})
	case "file_copy_path":
		a.copyText = it.path
		a.copyNote = locales.FilesPathCopied(it.Name)
	case "file_open_system":
		if h.remote() {
			a.toast(locales.FilesOpenNeedsLocal())
			return
		}
		a.openPath(it.path)
	case "file_insert_path":
		id := a.focusOf(s)
		if a.termFor(id) == nil {
			return
		}
		a.closeViewThen(s, func() {
			current := a.session(a.selected)
			if current == nil || current.ID != s.ID || a.focusOf(current) != id {
				return
			}
			if t := a.termFor(id); t != nil {
				a.focusTerminal()
				if text, ok := a.quoteFor(id, it.path); ok {
					t.Send([]byte(text))
				}
			}
		})
	case "file_send":
		a.sendFile(h, it)
	}
}

func (a *App) sendFile(from *host, it fileItem) {
	var ready []*host
	for _, to := range a.hosts {
		if to != from && (!to.remote() || to.rep.Status == client.HostUp) {
			ready = append(ready, to)
		}
	}
	switch len(ready) {
	case 0:
		a.toast(locales.FilesSendNoMachine())
	case 1:
		a.copyTo(from, it.path, ready[0])
	default:
		a.toast(locales.FilesSendPickMachine())
	}
}

func (a *App) askDeleteForever(h *host, it fileItem) {
	title := locales.FilesDeleteFileTitle(it.Name)
	if it.Dir {
		title = locales.FilesDeleteFolderTitle(it.Name)
	}
	a.confirm = &confirmation{
		open:    true,
		title:   title,
		detail:  locales.FilesDeleteForGoodDetail(),
		action:  locales.FilesDelete(),
		destroy: true,
		run: func() {
			a.callOn(h, "fs.delete", proto.FSDeleteParams{Path: it.path}, func(err error) {
				if err != nil {
					a.toast(locales.FilesDeleteFailed(it.Name, err.Error()))
					return
				}
				a.side.files.gen++
			})
		},
	}
}
