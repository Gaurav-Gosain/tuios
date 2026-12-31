package term

import (
	"strings"
	"testing"

	"github.com/Gaurav-Gosain/mygo/v2/ui"
	"github.com/Gaurav-Gosain/tuios/internal/pastequote"
)

func TestMacInputAtRetinaScale(t *testing.T) {
	k := newCopyRig(t)
	first := k.p.Terminal()
	for _, scale := range []float32{1, 2, 1} {
		k.tt.SetScale(scale)
		if k.p.Terminal() != first || !strings.Contains(first.Text(), "docs now") {
			t.Fatal("Changing scale lost the terminal.")
		}
		if caret, ok := k.tt.TextCaret(); !ok || caret.H <= 0 || caret.X < 0 || caret.X >= 600 || caret.Y < 0 || caret.Y >= 300 {
			t.Fatalf("scale %g has caret %+v, active %v", scale, caret, ok)
		}
	}
	k.tt.Compose("にほ", 2)
	if got := k.l.sent(); got != "" {
		t.Fatalf("sent preedit %q", got)
	}
	k.tt.Type("日本")
	if !settle(k.tt, func() bool { return k.l.sent() == "日本" }) {
		t.Fatalf("commit sent %q", k.l.sent())
	}
	k.r.Do("gui_find", "")
	k.tt.Frame()
	k.tt.Type("draft")
	k.tt.Key(ui.Super, ui.KeyA)
	k.tt.Type("docs")
	if got := k.p.findQuery.Peek(); got != "docs" {
		t.Errorf("replace selection gave %q", got)
	}
	k.tt.Key(ui.Super, ui.KeyZ)
	if got := k.p.findQuery.Peek(); got != "draft" {
		t.Errorf("undo gave %q", got)
	}
	if got := k.l.sent(); got != "日本" {
		t.Errorf("field input leaked into terminal %q", got)
	}
}

func TestMacOptionCompositionMultifocus(t *testing.T) {
	k := newCopyRig(t)
	peer := newCopyRig(t)
	k.ps.m["peer"] = peer.p
	k.ps.MultifocusAll("s", []string{"p1", "peer"})
	k.tt.KeyPress(ui.Alt, ui.KeyE)
	k.tt.Compose("´", 1)
	k.tt.KeyRelease(ui.Alt, ui.KeyE)
	k.tt.Type("é")
	if !settle(k.tt, func() bool { return k.l.sent() == "é" && peer.l.sent() == "é" }) {
		t.Fatalf("terminal %q, peer %q", k.l.sent(), peer.l.sent())
	}
}

func TestMacOptionMeta(t *testing.T) {
	k := newCopyRig(t, func(k *copyRig) { k.p.set.OptionAsAlt = true })
	k.tt.KeyPress(ui.Alt, ui.KeyB)
	k.tt.Type("∫")
	k.tt.KeyRelease(ui.Alt, ui.KeyB)
	if !settle(k.tt, func() bool { return k.l.sent() == "\x1bb" }) {
		t.Fatalf("Option-B sent %q", k.l.sent())
	}
}

func TestMacFinderDrop(t *testing.T) {
	k := newCopyRig(t)
	k.ps.Hooks.Dialect = func(string) pastequote.Dialect { return pastequote.DialectOf("zsh") }
	p := ui.Point{X: 100, Y: 100}
	if !k.tt.DropFiles(p, "/tmp/a b", "/tmp/test") {
		t.Fatal("No drop target.")
	}
	if !settle(k.tt, func() bool { return strings.Contains(k.l.sent(), "/tmp/test") }) {
		t.Fatalf("drop sent %q", k.l.sent())
	}
	got := k.l.sent()
	if !strings.Contains(got, "a\\ b") && !strings.Contains(got, "'/tmp/a b'") {
		t.Fatalf("unquoted path %q", got)
	}
	k.tt.DropFiles(p, "/tmp/safe", "/tmp/a\nb")
	if len(k.shown) == 0 || k.l.sent() != got {
		t.Fatal("A drop with a line break must reject all files.")
	}
}
