package main

import (
	"cmp"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/Gaurav-Gosain/tuios/internal/federation"
	"github.com/Gaurav-Gosain/tuios/internal/gitstate"
	"github.com/Gaurav-Gosain/tuios/internal/review"
)

type rexTarget struct {
	id, name, kind, state, task, folder, source, branch, delta string
	since                                                      time.Time
	rex                                                        *rexQuestion
	opts                                                       rexFileOptions
}

func (t rexTarget) label() string {
	if t.name == t.kind || t.kind == "" {
		return t.name
	}
	return t.name + " · " + t.kind
}

func (t rexTarget) send(text string) bool {
	if t.rex != nil {
		return t.rex.sendText(text)
	}
	return t.opts.call("queue-prompt", map[string]any{"text": text}, nil)
}

type rexRoster struct{ targets []rexTarget }

func (*rexRoster) agents() bool { return true }

func (*rexRoster) changed(v *rexBlockView) { v.doc.request() }

func (a *rexRoster) start(v *rexBlockView) {
	d := v.doc
	engines := map[string]*review.Engine{}
	v.runPanel(func() func() {
		var items []*rexQuestion
		ready := make(chan struct{})
		select {
		case <-d.stop:
			return nil
		case v.feed <- func() { items = slices.Clone(v.rexItems); close(ready) }:
		}
		<-ready
		var rows []rexTarget
		for _, q := range items {
			if q.record.Owner.PID < 1 || q.record.Owner.Name == "tuios" {
				continue
			}
			fg, _, ok := q.readScreen()
			if !ok {
				continue
			}
			folder := fg.Cwd
			if q.remote {
				folder = ""
			}
			rows = append(rows, rexTarget{id: q.id, name: q.name, kind: q.agent, state: q.state, task: q.message, source: q.source, folder: folder, since: q.since, rex: q})
		}
		var list struct {
			Hosts []struct {
				Host, Error string
				Agents      []struct {
					Name, State, Message, Cwd, Session string
					Window                             string `json:"window_id"`
					Harness                            string `json:"harness_id"`
					Since                              int64  `json:"agent_state_at"`
				}
			}
		}
		if (rexFileOptions{}).call("list-host-agents", map[string]any{}, &list) {
			for _, host := range list.Hosts {
				if host.Error != "" {
					continue
				}
				name := host.Host
				if name == federation.LocalHostName {
					name = ""
				}
				for _, r := range host.Agents {
					if r.Window == "" || r.State == "ended" {
						continue
					}
					opts := rexFileOptions{Window: r.Window, Session: r.Session, Host: name}
					rows = append(rows, rexTarget{id: name + "/" + r.Session + "/" + r.Window, name: plainLine(r.Name), kind: plainLine(r.Harness), state: plainLine(r.State), task: plainLine(r.Message), source: plainLine(cmp.Or(name, "tuios") + " / " + r.Session), folder: r.Cwd, since: time.Unix(0, r.Since), opts: opts})
				}
			}
		}
		current := map[string]string{}
		for i := range rows {
			r := &rows[i]
			if r.opts.Host != "" {
				if diff, _ := r.opts.readDiff(nil); diff != nil {
					r.delta = rexDelta(diff.Totals.Added, diff.Totals.Removed)
				}
			} else if filepath.IsAbs(r.folder) {
				_, _, root, ok := gitstate.Locate(r.folder)
				if ok {
					r.branch = plainLine(gitstate.Branch(root))
					if _, have := current[root]; !have {
						if engines[root] == nil {
							engines[root] = review.NewEngine()
							observeRepo(d, root)
						}
						if diff, _ := (rexFileOptions{Dir: root}).readDiff(engines[root]); diff != nil {
							current[root] = rexDelta(diff.Totals.Added, diff.Totals.Removed)
						}
					}
					r.delta = current[root]
				}
			}
			r.folder = plainLine(r.folder)
		}
		width := 0
		for _, r := range rows {
			_, removed, _ := strings.Cut(r.delta, "  ")
			width = max(width, len(removed))
		}
		for i := range rows {
			rows[i].delta = rexAlignedDelta(rows[i].delta, width)
		}
		slices.SortStableFunc(rows, func(x, y rexTarget) int { return cmp.Compare(x.name, y.name) })
		return func() { a.targets = rows }
	})
}
