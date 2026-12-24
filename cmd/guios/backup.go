package main

import (
	"encoding/json"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/Gaurav-Gosain/mygo/ui"
	"github.com/Gaurav-Gosain/mygo/ui/editor"

	"github.com/Gaurav-Gosain/tuios/internal/guios/proto"
)

const backupDelay = time.Second

type viewerBackup struct {
	Views   map[string]viewBackup `json:"views,omitempty"`
	Unsaved []unsavedText         `json:"unsaved,omitempty"`
}

type viewBackup struct {
	Workspace int    `json:"workspace,omitempty"`
	Kind      string `json:"kind"`
	Pane      string `json:"pane,omitempty"`
	Path      string `json:"path,omitempty"`
	Rel       string `json:"rel,omitempty"`
}

type unsavedText struct {
	Kind string `json:"kind"`
	Host string `json:"host,omitempty"`
	Pane string `json:"pane,omitempty"`
	Path string `json:"path"`
	Hash string `json:"hash"`
	Text string `json:"text"`
}

func (u unsavedText) key() string { return unsavedKey(u.Kind, u.Host, u.Path) }

func unsavedKey(kind, host, path string) string { return kind + "\x00" + host + "\x00" + path }

func backupPath() string { return filepath.Join(proto.Dir(), "unsaved.json") }

type backupState struct {
	unsaved      map[string]unsavedText
	sig, written string
	changed      time.Time
}

func (a *App) loadBackup() {
	b, err := os.ReadFile(backupPath())
	if err != nil {
		return
	}
	var vb viewerBackup
	if json.Unmarshal(b, &vb) != nil {
		return
	}
	a.side.backup.unsaved = map[string]unsavedText{}
	for _, u := range vb.Unsaved {
		a.side.backup.unsaved[u.key()] = u
	}
	for sid, v := range vb.Views {
		if v.Kind != sideChanges && v.Kind != sideFiles {
			continue
		}
		if a.side.views == nil {
			a.side.views = map[string]*sideView{}
		}
		sv := &sideView{kind: v.Kind, workspace: v.Workspace}
		if v.Path != "" {
			sv.file = &fileView{pane: v.Pane, path: v.Path, rel: v.Rel}
		}
		if v.Kind == sideFiles && sv.file == nil {
			continue
		}
		a.side.views[sid] = sv
	}
}

func (a *App) restoreEdit(kind string, h *host, path string, b *editor.Buffer, hash *string) {
	key := unsavedKey(kind, h.name, path)
	u, ok := a.side.backup.unsaved[key]
	if !ok {
		return
	}
	delete(a.side.backup.unsaved, key)
	replaceText(b, u.Text)
	*hash = u.Hash
}

func (a *App) backupNow() viewerBackup {
	vb := viewerBackup{Views: map[string]viewBackup{}}
	for sid, v := range a.side.views {
		if v.kind == "" {
			continue
		}
		b := viewBackup{Kind: v.kind, Workspace: v.workspace}
		if f := v.file; f != nil {
			b.Pane, b.Path, b.Rel = f.pane, f.path, f.rel
		}
		vb.Views[sid] = b
	}
	for _, t := range a.allTargets() {
		vb.Unsaved = append(vb.Unsaved, unsavedText{Kind: t.kind, Host: a.hostOf(t.pane).name, Pane: t.pane, Path: t.path, Hash: *t.hash, Text: bufferText(t.buf)})
	}
	for _, u := range a.side.backup.unsaved {
		vb.Unsaved = append(vb.Unsaved, u)
	}
	slices.SortFunc(vb.Unsaved, func(x, y unsavedText) int { return strings.Compare(x.key(), y.key()) })
	return vb
}

func (a *App) backupSig() string {
	var b strings.Builder
	for sid, v := range a.side.views {
		if v.kind != "" {
			fmt.Fprint(&b, sid, v.kind, v.workspace)
			if v.file != nil {
				b.WriteString(v.file.path)
			}
			b.WriteByte(0)
		}
	}
	for _, t := range a.allTargets() {
		fmt.Fprint(&b, t.kind, t.path, t.buf.Version(), *t.hash, "\x00")
	}
	fmt.Fprint(&b, len(a.side.backup.unsaved))
	return b.String()
}

func (a *App) backupEdits(c *ui.Context) {
	bs := &a.side.backup
	sig := a.backupSig()
	if sig != bs.sig {
		bs.sig, bs.changed = sig, c.Now()
	}
	if sig == bs.written {
		return
	}
	if wait := backupDelay - c.Now().Sub(bs.changed); wait > 0 {
		c.After(wait)
		return
	}
	bs.written = sig
	writeBackup(a.backupNow())
}

func writeBackup(vb viewerBackup) {
	path := backupPath()
	if len(vb.Views) == 0 && len(vb.Unsaved) == 0 {
		os.Remove(path)
		return
	}
	b, err := json.Marshal(vb)
	if err != nil {
		return
	}
	if err := writePrivate(path, b); err != nil {
		log.Printf("guios: save %s: %v", path, err)
	}
}

func (a *App) backupOnQuit() {
	writeBackup(a.backupNow())
}
