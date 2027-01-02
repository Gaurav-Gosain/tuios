package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"

	"github.com/Gaurav-Gosain/tuios/internal/dirwatch"
	"github.com/Gaurav-Gosain/tuios/internal/jsonx"
	"github.com/Gaurav-Gosain/tuios/internal/review"
)

type rexFileOptions struct {
	File, Agent, Window, Session, Host, Dir, Base string
}
type rexDocument struct {
	rexFileOptions
	Line     int
	Notes    []rexComment
	Assigned map[string]rexAssignment
	source   []byte
	edits    atomic.Uint64
	lines    []string
	blocks   []rexSection
	heads    []int
	problem  string
	asking   string
	draft    review.Note
	choices  map[string]*rexQuestion
	author   *rexQuestion
	caller   rexCaller
	stop     chan struct{}
	tml      *rexTML
	panel    rexPanel
	reload   chan struct{}
	reply    func([]string, string)
}

func rexFileFlavor(name, title, desc string) map[string]any {
	props := map[string]any{"file": map[string]any{"type": "string", "description": "Absolute path on the Rex server."}}
	if name == "plan" {
		for _, key := range []string{"agent", "window", "session", "host"} {
			props[key] = map[string]any{"type": "string"}
		}
	}
	schema := map[string]any{"type": "object", "properties": props, "required": []string{"file"}, "additionalProperties": false}
	return map[string]any{"name": name, "title": title, "description": desc, "ui": []string{"terminal"}, "bound_actions": name != "tml", "options_schema": schema}
}

func (v *rexBlockView) openDocument(m rexMessage) {
	d := &rexDocument{rexFileOptions: m.Options, Line: 1, stop: make(chan struct{})}
	v.doc = d
	if m.Flavor == "tml" {
		d.tml = &rexTML{wake: make(chan struct{}, 1)}
		go v.followTML(d)
	}
	if m.Type == "block.restore" {
		raw, err := os.ReadFile(filepath.Join(m.Dir, "document"))
		if err != nil || jsonx.Unmarshal(raw, d) != nil {
			d.problem = "Cannot restore this file. Open it again."
			return
		}
	}
	for _, p := range rexPanels {
		if p.name == m.Flavor {
			d.reload = make(chan struct{}, 1)
			d.panel = p.open(v)
			return
		}
	}
	if !filepath.IsAbs(d.File) {
		d.problem = "Open the file with an absolute path."
		return
	}
	go v.watchDocument(d)
}

func (v *rexBlockView) closeDocument() {
	close(v.doc.stop)
	if v.isTML() {
		v.doc.tml.reset()
	}
}

func (v *rexBlockView) snapshot(m rexMessage) error {
	data, err := jsonx.Marshal(v.doc)
	if err == nil {
		err = os.WriteFile(filepath.Join(m.Dir, "document"), data, 0600)
	}
	if err != nil {
		return err
	}
	return v.send(map[string]any{"type": "reply", "id": m.ID})
}

func (v *rexBlockView) watchDocument(d *rexDocument) {
	changed := make(chan struct{}, 1)
	notify := func() {
		select {
		case changed <- struct{}{}:
		default:
		}
	}
	dir, err := dirwatch.Watch(filepath.Dir(d.File), notify)
	if dir != nil {
		defer dir.Close()
	}
	var file *dirwatch.Watcher
	defer func() {
		if file != nil {
			file.Close()
		}
	}()
	var prev os.FileInfo
	for {
		version := d.edits.Load()
		info, statErr := os.Stat(d.File)
		if statErr == nil && info.Mode().IsRegular() {
			if prev == nil || !os.SameFile(prev, info) {
				if file != nil {
					file.Close()
				}
				file, _ = dirwatch.WatchFile(d.File, notify)
				prev = info
			}
		}
		var raw []byte
		problem := ""
		if info == nil || !info.Mode().IsRegular() {
			problem = "File unavailable. Check the path."
		} else if data, e := os.ReadFile(d.File); e != nil {
			problem = "Cannot read the file. Check its permissions."
		} else {
			raw = data
		}
		if err != nil || file == nil && problem == "" {
			problem = "Cannot watch this file. Open it again."
		}
		select {
		case <-d.stop:
			return
		case v.feed <- func() {
			if v.views[v.id] != v || version != d.edits.Load() || d.problem == problem && d.source != nil && bytes.Equal(raw, d.source) {
				return
			}
			d.problem = problem
			d.source = raw
			if d.tml != nil {
				d.tml.reset()
			} else if list, ok := d.panel.(*rexIdeas); ok {
				list.load(d)
			} else if problem == "" {
				d.loadPlan(strings.TrimSuffix(plainText(string(raw)), "\n"))
			}
			v.draw()
		}:
		}
		select {
		case <-d.stop:
			return
		case <-changed:
		}
	}
}
