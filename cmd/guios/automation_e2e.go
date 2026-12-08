//go:build guiose2e

package main

import (
	"bufio"
	"encoding/json"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/Gaurav-Gosain/mygo"
	_ "github.com/Gaurav-Gosain/mygo/plugins/automation"
	"github.com/Gaurav-Gosain/mygo/plugins/terminal"
	"github.com/Gaurav-Gosain/mygo/ui"
)

func init() {
	onNewApp = startProbe
	startAudit()
	if k, err := strconv.ParseFloat(os.Getenv("GUIOS_MOTION_SCALE"), 64); err == nil && k > 0 {
		scaleMotion(k)
	}
	if d, err := time.ParseDuration(os.Getenv("GUIOS_ATTACH_DELAY")); err == nil {
		attachDelay = d
	}
	if d, err := time.ParseDuration(os.Getenv("GUIOS_ACTION_DELAY")); err == nil && d > 0 {
		postAction = func(a *App, fn func()) {
			time.AfterFunc(d, func() { a.update(fn) })
		}
	}
	if path := os.Getenv("GUIOS_KEY_AUDIT"); path != "" {
		if f, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600); err == nil {
			keyAudit = func(ev, what, note string) {
				fmt.Fprintf(f, "%s %s %q %s\n", time.Now().Format("15:04:05.000"), ev, what, note)
			}
			auditCaller = func() string {
				var out []string
				for i := 3; i < 6; i++ {
					if _, file, line, ok := runtime.Caller(i); ok {
						out = append(out, filepath.Base(file)+":"+strconv.Itoa(line))
					}
				}
				return strings.Join(out, " ")
			}
		}
	}
	if os.Getenv("GUIOS_SCROLL_TRACE") != "" {
		scrollTrace = func(y float32) { fmt.Fprintf(os.Stderr, "SCROLLTRACE %d %.2f\n", time.Now().UnixNano(), y) }
	}
}

func startAudit() {
	path := os.Getenv("GUIOS_FRAME_AUDIT")
	if path == "" {
		return
	}
	f, err := os.Create(path)
	if err != nil {
		return
	}
	w := bufio.NewWriter(f)
	type paneAudit struct {
		ID    string  `json:"id"`
		Mode  string  `json:"mode"`
		W     float32 `json:"w"`
		H     float32 `json:"h"`
		Chars int     `json:"chars"`
		Cols  int     `json:"cols"`
		TW    float32 `json:"tw"`
		X     float32 `json:"x"`
	}
	var panes []paneAudit
	auditPane = func(id, mode string, t *terminal.Terminal) {
		n := 0
		if t != nil {
			for _, r := range t.Text() {
				if r != ' ' && r != '\n' {
					n++
				}
			}
		}
		cols := 0
		if t != nil {
			cols, _ = t.Size()
		}
		panes = append(panes, paneAudit{ID: id, Mode: mode, Chars: n, Cols: cols})
	}
	auditFrame = func(a *App, c *ui.Context) {
		for i := range panes {
			b := a.paneRef("card-" + panes[i].ID).Bounds(c)
			panes[i].W, panes[i].H, panes[i].X = b.W, b.H, b.X
			panes[i].TW = a.paneRef(panes[i].ID).Bounds(c).W
		}
		line, _ := json.Marshal(map[string]any{"t": c.Now().UnixNano(), "panes": panes})
		w.Write(append(line, '\n'))
		w.Flush()
		panes = panes[:0]
	}
}

func startProbe(a *App) {
	path := os.Getenv("GUIOS_PROBE")
	if path == "" {
		return
	}
	var copied string
	clipSink = func(text string) { copied = text }
	_ = os.Remove(path)
	ln, err := net.Listen("unix", path)
	if err != nil {
		return
	}
	var mu sync.Mutex
	terms := func() []*terminal.Terminal {
		done := make(chan []*terminal.Terminal, 1)
		a.update(func() {
			var ts []*terminal.Terminal
			for _, e := range a.terms {
				if e.term != nil {
					ts = append(ts, e.term)
				}
			}
			done <- ts
		})
		return <-done
	}
	go func() {
		for {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			go func() {
				defer conn.Close()
				mu.Lock()
				ts := terms()
				mu.Unlock()
				sc := bufio.NewScanner(conn)
				for sc.Scan() {
					if p, ok := strings.CutPrefix(sc.Text(), "image "); ok {
						a.update(func() {
							if s := a.ck.spawn; s != nil && s.open {
								a.addImageFiles(&s.task, []string{p})
								return
							}
							if ag, ok := a.ckSelectedAgent(); ok {
								a.addImageFiles(a.draftFor(ag), []string{p})
							}
						})
						conn.Write([]byte("ok\n"))
						continue
					}
					if sc.Text() == "confirm" {
						a.update(func() {
							a.confirm = &confirmation{open: true, title: "Probe", detail: "A dialog the probe opened.", action: "OK", run: func() {}}
						})
						conn.Write([]byte("ok\n"))
						continue
					}
					if p, ok := strings.CutPrefix(sc.Text(), "size "); ok {
						var w, h int
						if _, err := fmt.Sscan(p, &w, &h); err == nil {
							a.update(func() { a.win.SetSize(w, h) })
						}
						conn.Write([]byte("ok\n"))
						continue
					}
					if sc.Text() == "clip" || strings.HasPrefix(sc.Text(), "clip ") {
						set, write := strings.CutPrefix(sc.Text(), "clip ")
						got := make(chan string, 1)
						a.update(func() {
							if write {
								mygo.Clipboard.WriteText(set)
							}
							got <- mygo.Clipboard.ReadText()
						})
						conn.Write([]byte(strconv.Quote(<-got) + "\n"))
						continue
					}
					if name, ok := strings.CutPrefix(sc.Text(), "action "); ok {
						a.update(func() { a.lastToast = ""; a.runKeyAction(name) })
						time.Sleep(1500 * time.Millisecond)
						got := make(chan string, 1)
						a.update(func() { got <- a.lastToast })
						line, _ := json.Marshal(map[string]string{"action": name, "toast": <-got})
						conn.Write(append(line, '\n'))
						continue
					}
					if rest, ok := strings.CutPrefix(sc.Text(), "noteaction "); ok {
						f := strings.SplitN(rest, " ", 3)
						for len(f) < 3 {
							f = append(f, "")
						}
						a.update(func() { a.lastToast = ""; a.noteAction(f[0], f[1], f[2]) })
						time.Sleep(1500 * time.Millisecond)
						got := make(chan string, 1)
						a.update(func() { got <- a.lastToast })
						line, _ := json.Marshal(map[string]string{"note": f[0], "action": f[1], "toast": <-got})
						conn.Write(append(line, '\n'))
						continue
					}
					if id, ok := strings.CutPrefix(sc.Text(), "menukeys "); ok {
						got := make(chan string, 1)
						a.update(func() { got <- a.actionKeys(id) })
						conn.Write([]byte(strconv.Quote(<-got) + "\n"))
						continue
					}
					if sc.Text() == "fx" {
						got := make(chan map[string]any, 1)
						a.update(func() {
							var keys []string
							for _, k := range a.cast.keys {
								l := k.label()
								if k.count > 1 {
									l += " x" + strconv.Itoa(k.count)
								}
								keys = append(keys, l)
							}
							got <- map[string]any{"keycast": a.keycastOn(), "keys": keys, "saver": a.saver.active, "saver_loading": a.saver.loading,
								"saver_runs": a.saver.started, "effect": a.saver.name, "confetti": len(a.party.parts), "party_at": a.party.at.UnixMilli()}
						})
						line, _ := json.Marshal(<-got)
						conn.Write(append(line, '\n'))
						continue
					}
					if sc.Text() == "notes" {
						got := make(chan map[string]any, 1)
						a.update(func() {
							ids := []string{}
							for id := range a.notes.shown {
								ids = append(ids, id)
							}
							slices.Sort(ids)
							needs, working := a.trayCounts()
							got <- map[string]any{"shown": ids, "tray_title": a.pop.lastTitle, "needs": needs, "working": working}
						})
						line, _ := json.Marshal(<-got)
						conn.Write(append(line, '\n'))
						continue
					}
					if sc.Text() == "traypop" {
						done := make(chan bool, 1)
						a.update(func() { a.trayClicked(); done <- a.pop.win != nil && a.pop.win.IsVisible() })
						line, _ := json.Marshal(map[string]bool{"visible": <-done})
						conn.Write(append(line, '\n'))
						continue
					}
					if sc.Text() == "traypopq" {
						done := make(chan bool, 1)
						a.update(func() {
							if a.pop.win == nil {
								a.newPopover()
							}
							a.pop.shownAt = time.Now()
							a.fitPopover()
							a.pop.win.SetPosition(1511, 76)
							present(a.pop.win)
							done <- a.pop.win.IsVisible()
						})
						line, _ := json.Marshal(map[string]bool{"visible": <-done})
						conn.Write(append(line, '\n'))
						continue
					}
					if look, ok := strings.CutPrefix(sc.Text(), "appearance "); ok {
						done := make(chan struct{})
						a.update(func() {
							s := a.set.Clone()
							s.Appearance = look
							a.apply(s, false)
							close(done)
						})
						<-done
						conn.Write([]byte("ok\n"))
						continue
					}
					if sc.Text() == "opencheck" {
						if openLog == "" {
							conn.Write([]byte("unguarded\n"))
							continue
						}
						done := make(chan struct{})
						a.update(func() { a.openExternal("guios-open-check://probe"); close(done) })
						<-done
						conn.Write([]byte("logged\n"))
						continue
					}
					if sc.Text() == "dockcells" {
						got := make(chan map[string]any, 1)
						a.update(func() {
							a.syncDockCells()
							var cells []map[string]string
							for _, name := range a.dockCells.names {
								comp, _ := a.dockCells.eng.Component(name)
								cells = append(cells, map[string]string{"name": name, "text": a.dockCells.eng.Text(name), "onclick": comp.OnClick})
							}
							got <- map[string]any{"on": a.set.DockCells, "cells": cells, "toast": a.lastToast}
						})
						line, _ := json.Marshal(<-got)
						conn.Write(append(line, '\n'))
						continue
					}
					if sc.Text() == "plugindialog" {
						got := make(chan map[string]any, 1)
						a.update(func() {
							d := &a.pdlg
							m := map[string]any{"asks": len(d.asks), "typed": d.typed, "err": d.err, "toast": a.lastToast}
							if d.open != nil {
								m["approval"] = d.open.ID
							}
							if d.change != nil {
								m["change"] = d.change.RequestID
							}
							got <- m
						})
						line, _ := json.Marshal(<-got)
						conn.Write(append(line, '\n'))
						continue
					}
					if name, ok := strings.CutPrefix(sc.Text(), "dockclick "); ok {
						done := make(chan bool, 1)
						a.update(func() {
							comp, found := a.dockCells.eng.Component(name)
							if found && comp.OnClick != "" {
								a.runDockCellClick(name, comp.OnClick, 1)
							}
							done <- found && comp.OnClick != ""
						})
						if <-done {
							conn.Write([]byte("ran\n"))
						} else {
							conn.Write([]byte("none\n"))
						}
						continue
					}
					if v, ok := strings.CutPrefix(sc.Text(), "dockcellset "); ok {
						done := make(chan struct{})
						a.update(func() {
							a.set.DockCells = v == "on"
							a.applied.DockCells = a.set.DockCells
							if a.win != nil {
								a.win.Invalidate()
							}
							close(done)
						})
						<-done
						conn.Write([]byte("ok\n"))
						continue
					}
					if sc.Text() == "copystate" {
						got := make(chan map[string]any, 1)
						a.update(func() {
							m := map[string]any{"open": a.cm != nil, "clip": copied}
							if a.cm != nil {
								m["cy"], m["cx"] = a.cm.cy, a.cm.cx
								m["message"] = a.cm.message
							}
							if a.mc != nil {
								var panes []map[string]any
								for _, cm := range append([]*copyMode{a.cm}, a.mc.peers...) {
									panes = append(panes, map[string]any{"pane": cm.pane, "visual": int(cm.visual), "cy": cm.cy, "cx": cm.cx, "query": cm.query})
								}
								m["multi"], m["format"] = panes, a.mc.format
							}
							got <- m
						})
						line, _ := json.Marshal(<-got)
						conn.Write(append(line, '\n'))
						continue
					}
					if sc.Text() == "hints" {
						got := make(chan map[string]string, 1)
						a.update(func() {
							a.openHints()
							m := map[string]string{}
							if a.cm != nil {
								for _, h := range a.cm.hints {
									m[h.label] = h.text
								}
							}
							got <- m
						})
						line, _ := json.Marshal(<-got)
						conn.Write(append(line, '\n'))
						continue
					}
					if k, ok := strings.CutPrefix(sc.Text(), "hintkey "); ok {
						done := make(chan struct{})
						a.update(func() { a.lastToast = ""; a.copyKey(k); close(done) })
						<-done
						time.Sleep(1500 * time.Millisecond)
						got := make(chan string, 1)
						a.update(func() { got <- a.lastToast })
						line, _ := json.Marshal(map[string]string{"key": k, "toast": <-got})
						conn.Write(append(line, '\n'))
						continue
					}
					if sc.Text() == "arm" {
						done := make(chan struct{})
						a.update(func() {
							pane := ""
							if s := a.session(a.selected); s != nil {
								pane = a.focusOf(s)
							}
							a.arm(pane)
							close(done)
						})
						<-done
						conn.Write([]byte("ok\n"))
						continue
					}
					if q, ok := strings.CutPrefix(sc.Text(), "palette"); ok && (q == "" || q[0] == ' ') {
						got := make(chan []map[string]string, 1)
						a.update(func() {
							if !a.pal.open {
								a.openPalette()
							}
							a.pal.query = strings.TrimSpace(q)
							var rows []map[string]string
							for i, it := range a.paletteRanked() {
								if i == 30 {
									break
								}
								rows = append(rows, map[string]string{"title": it.title, "detail": it.detail})
							}
							got <- rows
						})
						line, _ := json.Marshal(<-got)
						conn.Write(append(line, '\n'))
						continue
					}
					if n, ok := strings.CutPrefix(sc.Text(), "palettepick "); ok {
						done := make(chan string, 1)
						a.update(func() {
							ranked := a.paletteRanked()
							i, err := strconv.Atoi(n)
							if err != nil || i < 0 || i >= len(ranked) {
								done <- "no such row"
								return
							}
							a.pal.open = false
							ranked[i].run()
							done <- ranked[i].title
						})
						conn.Write([]byte(<-done + "\n"))
						continue
					}
					if sc.Text() == "helprows" {
						got := make(chan [][3]string, 1)
						a.update(func() {
							var rows [][3]string
							for _, r := range a.helpRows() {
								rows = append(rows, [3]string{r.group, r.keys, r.what})
							}
							got <- rows
						})
						line, _ := json.Marshal(<-got)
						conn.Write(append(line, '\n'))
						continue
					}
					if sc.Text() == "loadkeys" {
						done := make(chan struct{})
						a.update(func() { a.loadKeys(); close(done) })
						<-done
						conn.Write([]byte("ok\n"))
						continue
					}
					if k, ok := strings.CutPrefix(sc.Text(), "stepkey "); ok {
						took := make(chan bool, 1)
						a.update(func() { a.lastToast = ""; took <- a.stepKey(k) })
						t := <-took
						time.Sleep(1500 * time.Millisecond)
						got := make(chan map[string]any, 1)
						a.update(func() {
							a.tk.mu.Lock()
							menu := a.tk.menu
							a.tk.mu.Unlock()
							got <- map[string]any{"key": k, "took": t, "armed": a.tk.armed.Load(), "menu": menu, "toast": a.lastToast}
						})
						line, _ := json.Marshal(<-got)
						conn.Write(append(line, '\n'))
						continue
					}
					if t, ok := strings.CutPrefix(sc.Text(), "toast "); ok {
						a.update(func() { a.toast(t); a.win.Invalidate() })
						conn.Write([]byte("ok\n"))
						continue
					}
					if sc.Text() == "texts" {
						got := make(chan map[string]string, 1)
						a.update(func() {
							m := map[string]string{}
							for id, e := range a.terms {
								if e.term != nil {
									m[id] = e.term.Text()
								}
							}
							got <- m
						})
						line, _ := json.Marshal(<-got)
						conn.Write(append(line, '\n'))
						continue
					}
					c, ok := strings.CutPrefix(sc.Text(), "count ")
					if !ok {
						continue
					}
					n := 0
					for _, t := range ts {
						n += strings.Count(t.Text(), c)
					}
					conn.Write([]byte(strconv.Itoa(n) + "\n"))
				}
			}()
		}
	}()
}

func scaleMotion(k float64) {
	for _, a := range []*ui.Animation{&motionQuick, &motionOut, &motionBase, &motionLayout, &sidebarMotion} {
		a.Duration = time.Duration(float64(a.Duration) * k)
	}
	enterKeys = []ui.Keyframe{{At: 0, Value: 0}, {At: motionQuick.Duration, Value: 1, Ease: easeOut}}
}
