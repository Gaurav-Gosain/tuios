package main

import (
	"cmp"
	"context"
	"encoding/hex"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/Gaurav-Gosain/tuios/internal/gitstate"
	"github.com/Gaurav-Gosain/tuios/internal/review"
	"github.com/Gaurav-Gosain/tuios/internal/worktree"
)

func init() {
	rexPanels = append(rexPanels, rexPanelType{"turns", "Turns", "Inspect a turn or restore its files.", "dir agent window session host", openTurns})
	rexMoves = append(rexMoves, rexMove{"save", "Save this turn", "w"})
}

type rexTurns struct {
	list []worktree.Checkpoint
	diff *review.Diff
	root string
}

func openTurns(v *rexBlockView) rexPanel {
	d := v.doc
	t := &rexTurns{}
	o := d.rexFileOptions
	v.runPanel(func() func() {
		list, root, ok := o.turnList()
		slices.Reverse(list)
		n := 1
		ready := make(chan struct{})
		select {
		case <-d.stop:
			return nil
		case v.feed <- func() { n = max(1, min(len(list), d.Line)); close(ready) }:
		}
		<-ready
		var diff *review.Diff
		if n <= len(list) {
			cp := list[n-1]
			if o.Window != "" {
				var result review.Diff
				if o.call("checkpoint-diff", map[string]any{"n": cp.N}, &result) {
					diff = &result
				}
			} else {
				ctx := context.Background()
				if sha, _, err := worktree.CheckpointBase(ctx, root, list, cp); err == nil {
					diff, _ = review.Build(ctx, review.Options{Dir: root, Tree: cp.Tree, Base: review.Base{SHA: sha}, Context: 3})
				}
			}
		}
		return func() {
			d.problem = ""
			if !ok {
				d.problem = "Check the repository or pane."
			}
			t.root, t.list = root, list
			v.navigate("", len(list))
			if n == d.Line {
				t.diff = diff
			} else {
				t.diff = nil
				d.request()
			}
		}
	})
	return t
}

func (*rexTurns) agents() bool { return true }

func (*rexTurns) changed(v *rexBlockView) { v.doc.request() }

func (o rexFileOptions) turnPrefix() string {
	return "refs/tuios/rex/" + cmp.Or(hex.EncodeToString([]byte(o.Agent)), "local") + "/"
}

func (o rexFileOptions) turnList() ([]worktree.Checkpoint, string, bool) {
	if o.Window != "" {
		var resp struct {
			Checkpoints []worktree.Checkpoint
			Worktree    string
		}
		ok := o.call("list-checkpoints", map[string]any{}, &resp)
		return resp.Checkpoints, resp.Worktree, ok
	}
	if !filepath.IsAbs(o.Dir) || o.Host != "" {
		return nil, "", false
	}
	repo := gitstate.Find(o.Dir)
	if repo.Root == "" || repo.JJ {
		return nil, "", false
	}
	root := repo.Root
	prefix := o.turnPrefix()
	out, err := review.Git(context.Background(), root, nil, "for-each-ref", "--sort=refname", "--format=%(refname) %(objectname) %(objecttype)", prefix)
	if err != nil {
		return nil, root, false
	}
	var list []worktree.Checkpoint
	for line := range strings.SplitSeq(out, "\n") {
		fields := strings.Fields(line)
		if len(fields) != 3 || fields[2] != "tree" {
			continue
		}
		ts, name, _ := strings.Cut(strings.TrimPrefix(fields[0], prefix), "-")
		at, err := strconv.ParseInt(ts, 10, 64)
		label, e := hex.DecodeString(name)
		if err == nil && e == nil {
			list = append(list, worktree.Checkpoint{N: len(list) + 1, Tree: fields[1], Ref: fields[0], Label: plainLine(string(label)), At: at, Worktree: root})
		}
	}
	return list, root, true
}

func (o rexFileOptions) keepTree(root, tree, label string) bool {
	ref := o.turnPrefix() + strconv.FormatInt(time.Now().UnixNano(), 10) + "-" + hex.EncodeToString([]byte(label))
	_, err := review.Git(context.Background(), root, nil, "update-ref", ref, tree, "")
	return err == nil
}

func (o rexFileOptions) restoreTurn(root string, cp worktree.Checkpoint, expected string) bool {
	list, dir, ok := o.turnList()
	if !ok || dir != root || !slices.ContainsFunc(list, func(c worktree.Checkpoint) bool { return cp.N == c.N && cp.Tree == c.Tree && cp.Ref == c.Ref }) {
		return false
	}
	if o.Window != "" {
		return o.call("restore-checkpoint", map[string]any{"n": cp.N}, nil)
	}
	ctx := context.Background()
	tree, _, err := worktree.SnapshotTree(ctx, root, 0)
	if err != nil || tree != expected || !o.keepTree(root, tree, "Before restore") {
		return false
	}
	res, err := worktree.RestoreTree(ctx, root, tree, cp.Tree)
	return err == nil && len(res.Skipped) == 0
}

func (t *rexTurns) move(v *rexBlockView, m string, from rexCaller) {
	d := v.doc
	o, root := d.rexFileOptions, t.root
	if root == "" {
		d.request()
		return
	}
	if m == "save" && o.Window == "" {
		v.inputText(from, "Name this turn in "+filepath.Base(root), "Save", func(label string) {
			if len(label) > 110 {
				v.note = "Use a shorter name."
				return
			}
			v.sending = true
			go func() {
				tree, _, err := worktree.SnapshotTree(context.Background(), root, 0)
				ok := err == nil && o.keepTree(root, tree, label)
				v.feed <- func() {
					v.sending = false
					v.note = "Cannot save. Check permissions."
					if ok {
						v.note = "Saved the turn."
						d.Line = 1
					}
					d.request()
				}
			}()
		})
		return
	}
	if m != "restore" && m != "answer" {
		v.navigate(m, len(t.list))
		t.diff = nil
		d.request()
		return
	}
	if d.Line < 1 || d.Line > len(t.list) {
		return
	}
	cp := t.list[d.Line-1]
	if m == "answer" {
		if t.diff == nil {
			return
		}
		var rows []string
		for _, f := range t.diff.Files {
			rows = append(rows, f.Path+"  "+rexDelta(f.Added, f.Removed))
		}
		if len(rows) == 0 {
			v.note = "No files changed."
			return
		}
		v.pick(from, "Files in turn "+strconv.Itoa(cp.N), rows, func(i int) { v.note = plainLine(rows[i]) })
		return
	}
	if o.Window == "" && o.Agent != "" {
		if q := v.author(); q == nil || q.state == "working" || q.state == "blocked" {
			v.note = "Wait for the agent to finish."
			return
		}
	}
	v.sending = true
	go func() {
		var before string
		if o.Window == "" {
			before, _, _ = worktree.SnapshotTree(context.Background(), root, 0)
		}
		v.feed <- func() {
			v.sending = false
			if v.views[v.id] != v {
				return
			}
			if o.Window == "" && before == "" {
				v.note = "Cannot read the current files."
				v.draw()
				return
			}
			v.pick(from, "Replace files in "+root+" with turn "+strconv.Itoa(cp.N)+"? "+cp.Label, []string{"Cancel", "Save current files and restore"}, func(i int) {
				if i != 1 {
					return
				}
				if o.Window == "" && o.Agent != "" {
					if q := v.author(); q == nil || q.state == "working" || q.state == "blocked" {
						v.note = "Wait for the agent to finish."
						return
					}
				}
				v.sending = true
				go func() {
					ok := o.restoreTurn(root, cp, before)
					v.feed <- func() {
						v.sending = false
						v.note = "Restore failed. Check the files."
						if ok {
							v.note = "Restored turn " + strconv.Itoa(cp.N) + "."
							d.Line = 1
						}
						d.request()
					}
				}()
			})
		}
	}()
}

func (t *rexTurns) draw(v *rexBlockView, w, h int) {
	d := v.doc
	split := 0
	if w >= 78 {
		split = w / 2
	}
	count := strconv.Itoa(len(t.list)) + " saved"
	v.chrome("Turns", count, split)
	width := w - 4
	if split > 0 {
		width = split - 4
	}
	v.text(2, 4, width, plainLine(cmp.Or(d.Window, filepath.Base(t.root))), v.bold)
	if len(t.list) == 0 {
		v.text(2, 6, width, cmp.Or(d.problem, "No turns yet."), v.dim)
	}
	v.page = max(1, (h-10)/3)
	start := max(0, min(len(t.list)-v.page, d.Line-1-v.page/2))
	for i := start; i < min(len(t.list), start+v.page); i++ {
		cp := t.list[i]
		y := 6 + (i-start)*3
		st, dim := v.row(1, y, width+2, 2, i+1)
		v.text(2, y, width, plainLine(cmp.Or(cp.Label, cp.Kind)), st)
		v.text(2, y+1, width, "Turn "+strconv.Itoa(cp.N)+"  ·  "+time.Unix(0, cp.At).Format("Jan 2 15:04"), dim)
	}
	info := ""
	if t.diff != nil {
		totals := t.diff.Totals
		unit := " files"
		if len(t.diff.Files) == 1 {
			unit = " file"
		}
		info = strconv.Itoa(len(t.diff.Files)) + unit
		if split > 0 {
			x := split + 3
			end := v.fileDelta(w-2, 4, totals.Added, totals.Removed, totals.Removed, v.bold)
			v.text(x, 4, end-x-1, "Changes   "+info, v.bold)
			for i, f := range t.diff.Files {
				y := 6 + i*2
				if y >= h-5 {
					break
				}
				v.fileDelta(w-2, y, f.Added, f.Removed, totals.Removed, v.accent)
				v.text(x, y, end-x-1, plainLine(f.Path), v.dim)
			}
			info = ""
		} else {
			info += "   " + rexDelta(totals.Added, totals.Removed)
		}
	}
	v.text(2, h-4, width, cmp.Or(v.note, d.problem, info), v.dim)
	z := 2
	if d.Window == "" {
		z = v.action(z, "w", "Save", "save")
	}
	z = v.action(z, "u", "Restore", "restore")
	z = v.action(z, "Enter", "Files", "answer")
	if w >= 60 {
		v.action(z, "r", "Refresh", "refresh")
	}
}
