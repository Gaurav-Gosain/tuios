package copymode

import (
	"strings"
	"testing"
)

func press(m *Mode, ks ...string) Effect {
	var e Effect
	for _, k := range ks {
		e = m.Key(k)
	}
	return e
}

const page = "first line here\nsecond (inner) line\n\nfourth https://tuios.dev/a and /tmp/x\nlast"

// Motions land where vi puts them, and y copies the selection.
//
// Ways it can go wrong: a motion off by one, a count ignored, a pending g
// or f eating the next key, the yank taking the wrong span.
func TestMotionsAndYank(t *testing.T) {
	m := New(nil, page, 80)
	if m.cy != 4 {
		t.Fatalf("copy mode starts on row %d, want the last row 4", m.cy)
	}
	press(m, "g", "g")
	if m.cy != 0 || m.cx != 0 {
		t.Fatalf("gg put the cursor at %d,%d", m.cy, m.cx)
	}
	press(m, "2", "w")
	if m.cx != 11 {
		t.Errorf("2w put the cursor at column %d, want 11", m.cx)
	}
	press(m, "j", "0", "f", "(")
	if m.cy != 1 || m.rows[1][m.cx] != '(' {
		t.Errorf("j0f( put the cursor at %d,%d", m.cy, m.cx)
	}
	press(m, "v", "%")
	if e := press(m, "y"); e.Copy != "(inner)" {
		t.Errorf("v%%y copied %q, want (inner)", e.Copy)
	}
	press(m, "V")
	if e := press(m, "j", "y"); e.Copy != "second (inner) line" {
		t.Errorf("Vjy copied %q", e.Copy)
	}
	press(m, "G")
	if m.cy != 4 {
		t.Errorf("G put the cursor on row %d", m.cy)
	}
	if e := press(m, "q"); !e.Close {
		t.Error("q did not close copy mode")
	}
}

// A search finds the next match, wraps, and says when there is none.
func TestSearch(t *testing.T) {
	m := New(nil, page, 80)
	press(m, "g", "g", "?")
	m.Text("line")
	press(m, "enter")
	if m.cy != 1 || m.cx != 15 {
		t.Errorf("?line from the top found %d,%d, want 1,15", m.cy, m.cx)
	}
	press(m, "N")
	if m.cy != 0 || m.cx != 6 {
		t.Errorf("N went to %d,%d, want 0,6", m.cy, m.cx)
	}
	press(m, "/")
	m.Text("nothing")
	press(m, "enter")
	if !strings.Contains(m.message, "nothing") {
		t.Errorf("a search with no match says %q", m.message)
	}
}

// Hints label the links and paths, and a label copies, types or opens
// its text by how it is typed.
func TestHints(t *testing.T) {
	m := New(nil, page, 80)
	if !label([]HintPane{{Mode: m, Row: m.cy, Col: m.cx}}, false) {
		t.Fatal("no hints on a page with a link and a path")
	}
	if len(m.hints) != 2 || m.hints[0].text != "https://tuios.dev/a" || m.hints[1].text != "/tmp/x" {
		t.Fatalf("hints %+v", m.hints)
	}
	if e := m.Text("s"); e.Hint != "/tmp/x" || e.HintAction != HintCopy || !e.Close {
		t.Errorf("s chose %+v", e)
	}
	label([]HintPane{{Mode: m, Row: m.cy, Col: m.cx}}, false)
	if e := m.Text("A"); e.Hint != "https://tuios.dev/a" || e.HintAction != HintType {
		t.Errorf("A chose %+v", e)
	}
	label([]HintPane{{Mode: m, Row: m.cy, Col: m.cx}}, false)
	if e := m.Key("ctrl+a"); e.Hint != "https://tuios.dev/a" || e.HintAction != HintOpen {
		t.Errorf("ctrl+a chose %+v", e)
	}
	m = New(nil, page, 80)
	press(m, "g", "g", "s")
	if len(m.hints) != 2 {
		t.Errorf("s in copy mode labelled %d texts, want 2", len(m.hints))
	}
	if label([]HintPane{{Mode: New(nil, "no links", 80)}}, false) {
		t.Error("hints on a page with nothing to label")
	}
}

// One set of labels runs over several panes. The same text has one label, a
// path has one for each pane, the pane with the keys has the short ones, and
// covered text has none.
func TestLabelsOverPanes(t *testing.T) {
	a := New(nil, "see https://tuios.dev/a and /tmp/x", 80)
	b := New(nil, "https://tuios.dev/a\n/tmp/x\n/tmp/hidden", 80)
	hide := func(row, _ int) bool { return row == 2 }
	if !Label([]HintPane{{ID: "a", Mode: a}, {ID: "b", Mode: b, Hidden: hide}}, false) {
		t.Fatal("no labels")
	}
	if a.hints[0].label != b.hints[0].label || a.hints[1].label == b.hints[1].label || len(b.hints) != 2 {
		t.Fatalf("labels %+v and %+v", a.hints, b.hints)
	}
	if e := a.Text(b.hints[1].label); e.From != "b" || e.Hint != "/tmp/x" || !e.Ends {
		t.Errorf("the path of the second pane gave %+v", e)
	}
	if !Label([]HintPane{{ID: "a", Mode: a}}, true) || len(a.hints) != 1 || a.hints[0].text != "/tmp/x" {
		t.Fatalf("path labels %+v", a.hints)
	}
	if e := a.Text("a"); !e.Here {
		t.Errorf("a path label gave %+v", e)
	}
}

// A link that runs over the end of a row has one label and copies whole.
func TestHintOverRows(t *testing.T) {
	m := New(nil, "go to https://tuios.dev/docs/scrolling now", 20)
	if !label([]HintPane{{Mode: m, Row: m.cy, Col: m.cx}}, false) || len(m.hints) != 1 || len(m.hints[0].at) != 2 {
		t.Fatalf("hints %+v", m.hints)
	}
	if e := m.Text("a"); e.Hint != "https://tuios.dev/docs/scrolling" {
		t.Errorf("the label gave %q", e.Hint)
	}
}

// A key the user bound to another copy mode action runs that action, and
// a key they unbound does nothing.
func TestTranslate(t *testing.T) {
	m := New(nil, page, 80)
	m.Translate = func(k string) (string, bool) {
		switch k {
		case "x":
			return "q", true
		case "q":
			return "", false
		}
		return k, true
	}
	if e := m.Key("q"); e.Close {
		t.Error("an unbound q closed copy mode")
	}
	if e := m.Key("x"); !e.Close {
		t.Error("x bound to exit did not close copy mode")
	}
}
