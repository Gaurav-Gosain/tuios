package editor

import (
	"strings"
	"testing"

	"tuios.dev/ui"
)

func TestClickGradeChoosesItsColumn(t *testing.T) {
	src := `<tml id="tuios-app" version="1"><col pad="1 3"><card title="Marks"><table rows='[{"Student":"Nila","Sketch":7,"Color":9,"Design":8},{"Student":"A name that extends past the visible end of the first column","Sketch":8,"Color":9,"Design":7}]'><column field="Student" w="fill"/><column field="Sketch" align="right"/><column field="Color" align="right"/><column field="Design" align="right"/></table></card></col></tml>`
	e, h := host(t, Options{Source: []byte(src)}, 84, 26)
	click(t, h, "Marks")
	h.Press("enter")
	x, y := at(t, h, "DESIGN")
	hit := x + len("DESIGN") - 1
	if h.Frame.Buf.At(hit, y+2).Rune != '7' {
		t.Fatal(h.Text())
	}
	mouse(h, ui.Press, hit, y+2)
	mouse(h, ui.Release, hit, y+2)
	h.Type("10")
	h.Press("enter")
	if !strings.Contains(string(e.Source()), `"A name that extends past the visible end of the first column","Sketch":8,"Color":9,"Design":10`) {
		t.Fatalf("edited another mark:\n%s", e.Source())
	}
	h.Press("ctrl+z")
	if string(e.Source()) != src {
		t.Fatalf("undo changed the other marks:\n%s", e.Source())
	}
}

func TestPasteClickKeepsTheColumn(t *testing.T) {
	e, h := host(t, Options{Source: idea2(t, "empty")}, 110, 36)
	putPart(t, e, h, "Table")
	h.Paste("Student\tSketch\tDesign\nNila\t7\t8\nRavi\t8\t7")
	x, y := at(t, h, "DESIGN")
	tap(h, x+len("DESIGN")-1, y+2)
	p, ok := e.side.(*pasted)
	if !ok || p.r != 1 || p.c != 2 {
		t.Fatalf("expected Ravi's Design mark:\n%s", h.Text())
	}
	h.Type("10")
	h.Press("enter", "enter")
	if !strings.Contains(string(e.Source()), `"Ravi","Sketch":8,"Design":10`) {
		t.Fatal(string(e.Source()))
	}
}

func TestTableNumberSortedDuplicate(t *testing.T) {
	const src = `<tml id="tuios-app" version="1"><col pad="1 3"><card title="Grades">
 <table sort="design:desc" rows='[{"art":11,"design":12},{"art":11,"design":23}]'>
 <column field="art" title="Art" align="right" w="fill"/><column field="design" title="Design" align="right"/>
 </table></card></col></tml>
`
	var saved string
	_, h := host(t, Options{Source: []byte(src), Save: func(_ string, b []byte) error {
		saved = string(b)
		return nil
	}}, 110, 34)
	click(t, h, "Grades")
	x, y := at(t, h, "ART")
	if h.Frame.Buf.At(x+2, y+1).Rune != '1' || !strings.Contains(h.Screen()[y+1], "23") {
		t.Fatal(h.Text())
	}
	tap(h, x+2, y+1)
	h.Type("47")
	h.Press("enter")
	want := strings.Replace(src, `"art":11,"design":23`, `"art":47,"design":23`, 1)
	if saved != want {
		t.Fatalf("clicked Art beside Design 23, saved:\n%s", saved)
	}
}

func TestTableNumberPendingClick(t *testing.T) {
	const src = `<tml id="tuios-app" version="1"><col pad="1 3"><card title="Grades">
 <table sort="design:desc" rows='[{"art":11,"design":12},{"art":88,"design":23}]'>
 <column field="art" title="Art" align="right" w="fill"/><column field="design" title="Design" align="right"/>
 </table></card></col></tml>
`
	var saved string
	_, h := host(t, Options{Source: []byte(src), Save: func(_ string, b []byte) error {
		saved = string(b)
		return nil
	}}, 110, 34)
	click(t, h, "Grades")
	x, y := at(t, h, "ART")
	tap(h, x+2, y+2)
	h.Type("88")
	tap(h, x+2, y+1)
	h.Type("47")
	h.Press("enter")
	first := strings.Replace(src, `"art":11`, `"art":88`, 1)
	want := strings.Replace(first, `"art":88,"design":23`, `"art":47,"design":23`, 1)
	if saved != want {
		t.Fatalf("click during typing saved:\n%s", saved)
	}
	h.Press("ctrl+z")
	if saved != first {
		t.Fatalf("undo should keep the first edit:\n%s", saved)
	}
}

func TestTableNumberClickOnPendingField(t *testing.T) {
	const src = `<tml id="tuios-app" version="1"><col pad="1 3"><card title="Grades">
 <table h="4" filter="11" rows='[{"design":12,"art":11},{"design":23,"art":11}]'>
 <column field="design" title="Design" w="fill"/><column field="art" title="Art" align="right"/>
 </table></card></col></tml>
`
	var saved string
	_, h := host(t, Options{Source: []byte(src), Save: func(_ string, b []byte) error {
		saved = string(b)
		return nil
	}}, 110, 34)
	click(t, h, "Grades")
	x, y := at(t, h, "ART")
	tap(h, x+2, y+1)
	h.Type("47")
	x, y = at(t, h, "47")
	tap(h, x+1, y)
	h.Press("ctrl+a", "2", "8", "enter")
	want := strings.Replace(src, `"design":12,"art":11`, `"design":12,"art":28`, 1)
	if saved != want {
		t.Fatalf("click on the pending number saved:\n%s", saved)
	}
	h.Press("ctrl+z")
	if saved != src {
		t.Fatalf("undo left a second edit:\n%s", saved)
	}
}

func TestTableNumberClickOnEndCaret(t *testing.T) {
	const src = `<tml id="tuios-app" version="1"><col pad="1 3"><card title="Grades">
 <table sort="right" rows='[{"item":"Birch","left":42,"right":42},{"item":"Cedar","left":63,"right":63},{"item":"Elm","left":81,"right":81}]'>
 <column field="item" title="Item" w="fill"/><column field="left" title="Left" align="right" w="14"/><column field="right" title="Right" align="right" w="14"/>
 </table></card></col></tml>`
	var saved string
	_, h := host(t, Options{Source: []byte(src), Save: func(_ string, b []byte) error {
		saved = string(b)
		return nil
	}}, 150, 44)
	click(t, h, "Grades")
	x, y := at(t, h, "RIGHT")
	tap(h, x+6, y+1)
	h.Type("95")
	x, y = at(t, h, "95")
	if !strings.Contains(h.Screen()[y], "Birch") {
		t.Fatal(h.Text())
	}
	tap(h, x+2, y)
	if saved != "" {
		t.Errorf("click on the end caret saved the number early:\n%s", saved)
	}
	h.Press("6", "enter")
	want := strings.Replace(src, `"right":42`, `"right":956`, 1)
	if saved != want {
		t.Fatalf("the last digit is missing:\n%s", saved)
	}
	h.Press("ctrl+z")
	if saved != src {
		t.Fatalf("undo changed another number:\n%s", saved)
	}
}

func TestTableNumberDragClippedDigits(t *testing.T) {
	const src = `<tml id="tuios-app" version="1"><col pad="1 3"><card title="Grades">
 <table h="5" filter="42" rows='[{"item":"Birch","left":17,"right":42},{"item":"Cedar","left":42,"right":42}]'>
 <column field="item" title="Item" w="fill"/><column field="left" title="Left" w="14"/><column field="right" title="Right" w="14"/>
 </table></card></col></tml>`
	var saved string
	_, h := host(t, Options{Source: []byte(src), Save: func(_ string, b []byte) error {
		saved = string(b)
		return nil
	}}, 150, 44)
	click(t, h, "Grades")
	x, y := at(t, h, "RIGHT")
	tap(h, x, y+1)
	h.Type("98765130987651309")
	x, y = at(t, h, "130987651309")
	mouse(h, ui.Press, x+1, y)
	mouse(h, ui.Motion, x+2, y)
	mouse(h, ui.Release, x+2, y)
	h.Press("6", "enter")
	want := strings.Replace(src, `"right":42`, `"right":98765160987651309`, 1)
	if saved != want {
		t.Fatalf("drag selected the wrong digits:\n%s", saved)
	}
	h.Press("ctrl+z")
	if saved != src {
		t.Fatalf("undo changed another number:\n%s", saved)
	}
}

func TestTableNumberClickAfterTyping(t *testing.T) {
	const src = `<tml id="tuios-app" version="1"><col pad="1 3"><card title="Grades">
 <table h="4" filter="11" rows='[{"design":12,"art":11},{"design":23,"art":11}]'>
 <column field="design" title="Design" w="fill"/><column field="art" title="Art" align="right"/>
 </table></card></col></tml>`
	for _, double := range []bool{false, true} {
		var saved string
		_, h := host(t, Options{Source: []byte(src), Save: func(_ string, b []byte) error { saved = string(b); return nil }}, 110, 34)
		click(t, h, "Grades")
		x, y := at(t, h, "ART")
		tap(h, x+2, y+1)
		h.Type("47")
		x, y = at(t, h, "47")
		if double {
			tap(h, x+1, y)
		}
		h.Send(ui.Event{Kind: ui.MouseEvent, Mouse: ui.Mouse{X: x + 1, Y: y, Button: ui.Left, Action: ui.Press, Count: 2}})
		mouse(h, ui.Release, x+1, y)
		h.Press("6", "enter")
		n := "467"
		if double {
			n = "6"
		}
		want := strings.Replace(src, `"art":11`, `"art":`+n, 1)
		if saved != want {
			t.Errorf("double click %t, expected %s, saved:\n%s", double, n, saved)
		}
		h.Press("ctrl+z")
		if saved != src {
			t.Fatalf("undo changed another number:\n%s", saved)
		}
	}
}
