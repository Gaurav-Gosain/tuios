package inspect

import (
	"strings"
	"testing"

	"tuios.dev/ui/agent"
)

const clipboardSequence = "\x1b]52;c;aGk=\x07"

// TestAppTreeShowsNoRawEscapes: an app names its parts, and the text tree and
// the list of changes go to a terminal, so a sequence in a role, an id, a
// state or an action must not come out as it went in.
func TestAppTreeShowsNoRawEscapes(t *testing.T) {
	part := agent.Part{Ref: "ref" + clipboardSequence, Kind: "button" + clipboardSequence, Label: "Save" + clipboardSequence,
		State: []string{"on\xc2\x9b2J"}, Actions: []string{"press\x7f" + clipboardSequence}, Items: []string{"one" + clipboardSequence}}
	at := agent.Tree{W: 80, H: 24, Focus: part.Ref, Parts: []agent.Part{part}}
	tree := FromAgent(&at, "4ebed147")
	empty := FromAgent(&agent.Tree{W: 80, H: 24}, "4ebed147")

	var b strings.Builder
	if err := tree.WriteText(&b); err != nil {
		t.Fatal(err)
	}
	for _, c := range append(Diff(&empty, &tree), Diff(&tree, &empty)...) {
		b.WriteString(c.String())
		b.WriteByte('\n')
	}
	out := b.String()
	if !strings.Contains(out, "button") || !strings.Contains(out, "press") {
		t.Fatalf("the text tree lost the part:\n%q", out)
	}
	if i := strings.IndexFunc(out, func(r rune) bool { return r != '\n' && (r < 0x20 || r >= 0x7f && r < 0xa0) }); i >= 0 {
		t.Fatalf("a control character is in the text at %d: %q", i, out)
	}
	if _, _, ok := tree.Find(tree.Focus); !ok {
		t.Fatalf("the focus %q names no node", tree.Focus)
	}
}
