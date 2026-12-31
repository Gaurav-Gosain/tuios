//go:build linux

package atspi

import (
	"os"
	"slices"
	"testing"

	"github.com/Gaurav-Gosain/tuios/internal/a11y"
)

// TestTextChangeSkipsAScroll: a reader hears what changed in the pane and
// not the rows that moved. Negative control: drop the Top loop, or the
// alternate screen branch, from textChange.
func TestTextChangeSkipsAScroll(t *testing.T) {
	node := func(top int64, caret int, text string) *a11y.Node {
		return &a11y.Node{Text: text, Caret: caret, Top: top}
	}
	cases := []struct {
		name     string
		was, now *a11y.Node
		at       int
		del, ins string
	}{
		{"typed letter", node(5, 2, "$ "), node(5, 3, "$ l"), 2, "", "l"},
		{"erased letter", node(5, 3, "$ l"), node(5, 2, "$ "), 2, "l", ""},
		{"scroll by one", node(5, 5, "a\nb\n$ "), node(6, 4, "b\n$ \n"), 4, "", "\n"},
		{"scroll past all", node(5, 0, "a\nb"), node(9, 0, "x\ny"), 0, "", ""},
		{"program opens", node(5, 2, "a\n$ "), node(-1, 0, "file"), 0, "a\n$ ", "file"},
		{"program ends", node(-1, 0, "file"), node(5, 4, "a\n$ "), 2, "", "$ "},
	}
	for _, c := range cases {
		at, del, ins := textChange(c.was, c.now)
		if at != c.at || string(del) != c.del || string(ins) != c.ins {
			t.Errorf("%s: at %d, deleted %q, inserted %q", c.name, at, string(del), string(ins))
		}
	}
}

// TestAncestorsHoldTheParent: the terminal is found among the processes
// above tuios. Negative control: return an empty map from ancestors.
func TestAncestorsHoldTheParent(t *testing.T) {
	if up := ancestors(os.Getpid()); !up[os.Getppid()] {
		t.Fatalf("parent %d is not in %v", os.Getppid(), up)
	}
}

// TestCarryKeepsWhatWasNotRead: a tree that replaces an unread one keeps its
// messages and output, and a frame that could not read the pane keeps the
// last text, so no typed letter is lost. Negative control: return t at the
// top of carry.
func TestCarryKeepsWhatWasNotRead(t *testing.T) {
	tree := func(text string, out ...string) a11y.Tree {
		return a11y.Tree{Focus: "p", Output: out, Say: out, Root: a11y.Node{ID: "app", Kids: []a11y.Node{
			{ID: "p", Role: a11y.RoleTerminal, Text: text, TextReady: text != ""}}}}
	}
	got := carry(tree("$ l", "one"), tree("", "two"), true)
	n, _, _ := got.Find("p")
	if !n.TextReady {
		t.Fatal("the busy pane lost its last successful read")
	}
	if n.Text != "$ l" || !slices.Equal(got.Output, []string{"one", "two"}) || !slices.Equal(got.Say, got.Output) {
		t.Fatalf("text %q, output %q, messages %q", n.Text, got.Output, got.Say)
	}
	if got := carry(tree("$ l", "one"), tree("$ ls", "two"), false); !slices.Equal(got.Output, []string{"two"}) {
		t.Fatalf("a read tree is read again: %q", got.Output)
	}
}

func TestCarryAcceptsEmptyPane(t *testing.T) {
	frame := func() a11y.Tree {
		return a11y.Tree{Focus: "p", Root: a11y.Node{ID: "p", Role: a11y.RoleTerminal, TextReady: true}}
	}
	old := frame()
	old.Root.Text, old.Root.Caret, old.Root.Top = "abc", 3, 5
	cleared := carry(old, frame(), false)
	busy := frame()
	busy.Root.TextReady = false
	for _, got := range []a11y.Tree{cleared, carry(cleared, busy, true)} {
		n := got.Root
		if !n.TextReady || n.Text != "" || n.Caret != 0 || n.Top != 0 {
			t.Errorf("cleared pane has text %q, caret %d, top %d, ready %t", n.Text, n.Caret, n.Top, n.TextReady)
		}
	}
}
