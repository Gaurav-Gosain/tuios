package edit

import (
	"bytes"
	"errors"
	"strings"
	"testing"
)

func TestApplyAtRefusalLeavesDocAndUndoIntact(t *testing.T) {
	d := open(t, shop)
	if err := d.Set("/children/0", "gap", "2"); err != nil {
		t.Fatal(err)
	}
	if err := d.Set("/children/0", "gap", "3"); err != nil {
		t.Fatal(err)
	}
	if !d.Undo() {
		t.Fatal("expected undo")
	}
	before := d.Source()
	if !d.CanUndo() || !d.CanRedo() {
		t.Fatal("expected both undo and redo available")
	}

	// Simulate an applyAt whose target offset does not match any tag.
	idx := bytes.Index(before, []byte(`gap="2"`))
	if idx < 0 {
		t.Fatal("missing gap attr")
	}
	_, err := d.applyAt(999999, splice{from: idx, to: idx + len(`gap="2"`), text: []byte(`gap="4"`)})
	if !errors.Is(err, ErrNoPart) {
		t.Fatalf("got err %v, want ErrNoPart", err)
	}
	if got := d.Source(); !bytes.Equal(got, before) {
		t.Fatalf("refused applyAt changed document:\ngot:\n%s\nwant:\n%s", got, before)
	}
	if !d.CanRedo() {
		t.Fatal("refused applyAt cleared redo stack")
	}
	if !d.Undo() || string(d.Source()) != shop {
		t.Fatalf("undo after refused applyAt gave:\n%s", d.Source())
	}
	if !d.Redo() || !bytes.Equal(d.Source(), before) {
		t.Fatalf("first redo after refused applyAt gave:\n%s", d.Source())
	}
	wantGap3 := strings.Replace(shop, `gap="1"`, `gap="3"`, 1)
	if !d.Redo() || string(d.Source()) != wantGap3 {
		t.Fatalf("second redo after refused applyAt gave:\n%s", d.Source())
	}
}

func TestUndoRedoAfterRefusedOperations(t *testing.T) {
	d := open(t, shop)
	if err := d.Set("/children/0", "gap", "2"); err != nil {
		t.Fatal(err)
	}
	step1 := d.Source()
	if err := d.Set("/children/0", "gap", "3"); err != nil {
		t.Fatal(err)
	}
	step2 := d.Source()
	if !d.Undo() || !bytes.Equal(d.Source(), step1) {
		t.Fatal("undo to step1 failed")
	}

	refused := []struct {
		name string
		do   func() error
	}{
		{"move into self", func() error { _, err := d.Move("/children/0", "/children/0/children/0", 0); return err }},
		{"remove root", func() error { return d.Remove("") }},
		{"bad attr value", func() error { return d.Set("/children/0", "gap", "wide") }},
		{"bad insert part", func() error { _, err := d.Insert("/children/0", 0, "<nope/>"); return err }},
		{"duplicate id", func() error { return d.Set("/children/0", "id", "line") }},
		{"wrap root", func() error { _, err := d.Wrap("", "card"); return err }},
		{"duplicate root", func() error { _, err := d.Duplicate(""); return err }},
		{"set text on col", func() error { return d.SetText("/children/0", "nope") }},
	}
	for _, tc := range refused {
		if err := tc.do(); err == nil {
			t.Errorf("%s: expected error", tc.name)
		}
		if !bytes.Equal(d.Source(), step1) {
			t.Fatalf("%s: document changed", tc.name)
		}
		if !d.CanUndo() || !d.CanRedo() {
			t.Fatalf("%s: undo=%v redo=%v, want both true", tc.name, d.CanUndo(), d.CanRedo())
		}
	}

	if !d.Undo() || string(d.Source()) != shop {
		t.Fatal("undo to original failed")
	}
	if d.Undo() {
		t.Fatal("unexpected extra undo")
	}
	if !d.Redo() || !bytes.Equal(d.Source(), step1) {
		t.Fatal("redo to step1 failed")
	}
	if !d.Redo() || !bytes.Equal(d.Source(), step2) {
		t.Fatal("redo to step2 failed")
	}
	if d.Redo() {
		t.Fatal("unexpected extra redo")
	}
}
