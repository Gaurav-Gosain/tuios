package main

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Gaurav-Gosain/tuios/internal/quota"
	"github.com/Gaurav-Gosain/tuios/internal/review"
	"github.com/Gaurav-Gosain/tuios/internal/worktree"
)

func TestRexIdeasEdits(t *testing.T) {
	path := filepath.Join(t.TempDir(), "ideas.md")
	src := []byte("## Notes\r\n  - [ ] Check depth\r\n* [x] Check depth\r\n")
	if err := os.WriteFile(path, src, 0600); err != nil {
		t.Fatal(err)
	}
	a := &rexIdeas{}
	v := testInbox(40, 24)
	d := &rexDocument{Line: 1, source: src, panel: a}
	d.File = path
	v.doc = d
	a.load(d)
	if len(a.rows) != 2 || a.rows[0].key == a.rows[1].key {
		t.Fatal(a.rows)
	}
	v.move("tick", rexCaller{})
	raw, _ := os.ReadFile(path)
	if !bytes.Equal(raw, src) {
		t.Fatal("changed without a client")
	}
	v.move("tick", rexCaller{Client: "app"})
	raw, _ = os.ReadFile(path)
	if !bytes.Equal(raw, bytes.Replace(src, []byte("[ ]"), []byte("[x]"), 1)) {
		t.Fatal(string(raw))
	}
	if ideaFile(path, src, src) {
		t.Fatal("replaced a newer file")
	}
}

func TestRexIdeasPendingRead(t *testing.T) {
	path := filepath.Join(t.TempDir(), "ideas.md")
	src := []byte("- [ ] Trace islands\n- [ ] Check depth\n")
	if err := os.WriteFile(path, src, 0600); err != nil {
		t.Fatal(err)
	}
	v := testInbox(40, 24)
	v.views = map[string]*rexBlockView{v.id: v}
	v.feed = make(chan func())
	a := &rexIdeas{}
	d := &rexDocument{Line: 1, source: src, panel: a, stop: make(chan struct{})}
	d.File = path
	v.doc = d
	a.load(d)
	done := make(chan struct{})
	go func() { defer close(done); v.watchDocument(d) }()
	defer func() { close(d.stop); <-done }()
	apply := <-v.feed
	v.move("tick", rexCaller{Client: "app"})
	apply()
	d.Line = 2
	v.move("tick", rexCaller{Client: "app"})
	raw, err := os.ReadFile(path)
	if err != nil || bytes.Count(raw, []byte("[x]")) != 2 {
		t.Fatalf("lost a tick after a pending file read: %q, %v", raw, err)
	}
}

func TestRexPanelLayout(t *testing.T) {
	a := rexRoster{targets: []rexTarget{{name: "Tides", kind: "Claude", state: "working", task: strings.Repeat("Depth ", 40), delta: rexDelta(25, 8)}}}
	q := quota.Reading{Harness: "codex", Short: &quota.Window{Minutes: 300, Used: 25}, Week: &quota.Window{Minutes: 10080, Used: 80}}
	for _, p := range []rexPanel{&rexTurns{list: []worktree.Checkpoint{{Label: "Check"}}}, &rexAgents{rexRoster: a}, &rexUsage{list: []quota.Reading{q}, at: time.Now()}, &rexIdeas{rows: []rexIdea{{text: "Trace the outer islands"}}}, &rexChanges{}} {
		for _, w := range []int{28, 40, 71, 72, 80, 100, 160} {
			v := testInbox(w, 26)
			v.doc = &rexDocument{panel: p, Line: 1}
			v.draw()
			if _, n := v.frame.Spills(); n != 0 {
				t.Fatalf("%T at width %d spills %d cells", p, w, n)
			}
		}
	}
}

func TestRexReviewAndRestore(t *testing.T) {
	root := t.TempDir()
	ctx := context.Background()
	git := func(args ...string) string {
		s, err := review.Git(ctx, root, nil, args...)
		if err != nil {
			t.Fatal(err)
		}
		return s
	}
	git("init", "-q")
	f := filepath.Join(root, "depth")
	put := func(s string) {
		if err := os.WriteFile(f, []byte(s+"\n"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	put("0")
	git("add", "depth")
	index := git("write-tree")
	put("1")
	o := rexFileOptions{Dir: root, Base: "index"}
	diff, _ := o.readDiff(nil)
	if diff == nil || len(diff.Files) != 1 {
		t.Fatalf("diff %v", diff)
	}
	c := &rexChanges{}
	d := &rexDocument{Line: 1}
	c.set(d, diff)
	l := c.lines[0]
	if n := l.note(); n.Side != review.SideOld || c.find(n) != 1 {
		t.Fatalf("note %v", n)
	}
	snapshot := func() string {
		tree, _, err := worktree.SnapshotTree(ctx, root, 0)
		if err != nil {
			t.Fatal(err)
		}
		return tree
	}
	tree := snapshot()
	if !o.keepTree(root, tree, "First") {
		t.Fatal("save")
	}
	put("2")
	if l.apply(o, "stage") || l.apply(o, "restore") {
		t.Fatal("accepted a stale hunk")
	}
	list, _, ok := o.turnList()
	if !ok || len(list) != 1 {
		t.Fatal(list)
	}
	if o.restoreTurn(root, list[0], tree) {
		t.Fatal("accepted a stale restore")
	}
	if !o.restoreTurn(root, list[0], snapshot()) {
		t.Fatal("restore")
	}
	if snapshot() != tree || git("write-tree") != index {
		t.Fatal("wrong files or index")
	}
	list, _, ok = o.turnList()
	if !ok || len(list) != 2 || list[1].Label != "Before restore" {
		t.Fatal(list)
	}
}

func TestRexUsageClockAndBar(t *testing.T) {
	now := time.Now()
	q := quota.Reading{Harness: "codex", At: now, Short: &quota.Window{Minutes: 300, Used: 50, Reset: "5pm"}}
	at := time.Date(2027, 1, 2, 12, 0, 0, 0, time.Local)
	for input, want := range map[string]string{"5pm": "17:00", "16:30": "16:30", "Jan 5, 9am": "Jan 5 09:00", "Monday": "Monday"} {
		if got, _ := rexReset(quota.Reading{At: at}, &quota.Window{Reset: input}); got != want {
			t.Errorf("%s: got %s, want %s", input, got, want)
		}
	}
	for _, w := range []int{40, 80, 160} {
		v := testInbox(w, 26)
		v.doc = &rexDocument{Line: 1, panel: &rexUsage{list: []quota.Reading{q, q}, at: now}}
		v.draw()
		b := v.frame.Buf
		for _, x := range []int{9, 24} {
			if got := b.At(x, 6); got.Rune != '━' || b.Tab.StyleOf(got.Style).Bg != b.Tab.StyleOf(v.panel).Bg {
				t.Errorf("bar has wrong background at %d, width %d", x, w)
			}
		}
	}
}

func TestRexFileCounts(t *testing.T) {
	v := testInbox(80, 24)
	v.fileDelta(78, 4, 13, 0, 120, v.bold)
	v.fileDelta(78, 5, 2, 120, 120, v.bold)
	b := v.frame.Buf
	for y := 4; y <= 5; y++ {
		if b.At(77, y).Rune != '0' || b.At(71, y).Rune != []uint32{'3', '2'}[y-4] {
			t.Fatal(b.String())
		}
	}
}
