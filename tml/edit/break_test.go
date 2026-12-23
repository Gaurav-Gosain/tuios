package edit

import (
	"bytes"
	"errors"
	"strings"
	"testing"

	"tuios.dev/tml"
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

func TestCommentsInOddPlaces(t *testing.T) {
	t.Run("text ending in comment close does not steal text", func(t *testing.T) {
		src := "<tml version=\"1\">\n  <text>\n    <!-- keep -->\n    arrow -->\n    <b>bold</b>\n  </text>\n</tml>\n"
		d := open(t, src)
		if err := d.Remove("/children/0/children/1"); err != nil {
			t.Fatal(err)
		}
		want := strings.Replace(src, "    <b>bold</b>\n", "", 1)
		if got := string(d.Source()); got != want {
			t.Fatalf("got:\n%s\nwant:\n%s", got, want)
		}
		if !d.Undo() || string(d.Source()) != src {
			t.Fatalf("undo failed:\n%s", d.Source())
		}

		// Insert before <b> must land after "arrow -->", not before "<!-- keep -->".
		at, err := d.Insert("/children/0", 1, "<i>mid</i>")
		if err != nil {
			t.Fatal(err)
		}
		if at != "/children/0/children/1" {
			t.Fatalf("pointer %q, want /children/0/children/1", at)
		}
		wantIns := strings.Replace(src, "    <b>bold</b>", "    <i>mid</i>\n    <b>bold</b>", 1)
		if got := string(d.Source()); got != wantIns {
			t.Fatalf("got:\n%s\nwant:\n%s", got, wantIns)
		}
	})

	t.Run("comment containing nested comment opener", func(t *testing.T) {
		src := "<tml version=\"1\">\n  <col>\n    <!-- outer\n    <!-- inner -->\n    <text>A</text>\n    <card title=\"Empty\"/>\n  </col>\n</tml>\n"
		d := open(t, src)

		// Remove takes the whole outer comment and <text>A</text>.
		if err := d.Remove("/children/0/children/0"); err != nil {
			t.Fatal(err)
		}
		wantRem := strings.Replace(src, "    <!-- outer\n    <!-- inner -->\n    <text>A</text>\n", "", 1)
		if got := string(d.Source()); got != wantRem {
			t.Fatalf("remove got:\n%s\nwant:\n%s", got, wantRem)
		}
		if !d.Undo() || string(d.Source()) != src {
			t.Fatalf("undo failed")
		}

		// Insert at 0 lands above <!-- outer, not inside the comment.
		at, err := d.Insert("/children/0", 0, "<text>First</text>")
		if err != nil {
			t.Fatal(err)
		}
		if at != "/children/0/children/0" {
			t.Fatalf("pointer %q, want /children/0/children/0", at)
		}
		wantIns := strings.Replace(src, "    <!-- outer", "    <text>First</text>\n    <!-- outer", 1)
		if got := string(d.Source()); got != wantIns {
			t.Fatalf("insert got:\n%s\nwant:\n%s", got, wantIns)
		}
		if !d.Undo() || string(d.Source()) != src {
			t.Fatalf("undo failed")
		}

		// Move carries the entire outer comment into <card>.
		at, err = d.Move("/children/0/children/0", "/children/0/children/1", 0)
		if err != nil {
			t.Fatal(err)
		}
		if at != "/children/0/children/0/children/0" || d.Root().At(at).Type != "text" {
			t.Fatalf("move pointer %q", at)
		}
		wantMove := "<tml version=\"1\">\n  <col>\n    <card title=\"Empty\">\n      <!-- outer\n      <!-- inner -->\n      <text>A</text>\n    </card>\n  </col>\n</tml>\n"
		if got := string(d.Source()); got != wantMove {
			t.Fatalf("move got:\n%s\nwant:\n%s", got, wantMove)
		}
	})

	t.Run("same-line trailing comment stays with its part", func(t *testing.T) {
		src := "<tml version=\"1\">\n  <col>\n    <text>A</text> <!-- about A -->\n    <text>B</text>\n  </col>\n</tml>\n"
		d := open(t, src)
		at, err := d.Insert("/children/0", 1, "<text>Mid</text>")
		if err != nil {
			t.Fatal(err)
		}
		if at != "/children/0/children/1" {
			t.Fatalf("pointer %q, want /children/0/children/1", at)
		}
		want := strings.Replace(src, "<!-- about A -->", "<!-- about A -->\n    <text>Mid</text>", 1)
		if got := string(d.Source()); got != want {
			t.Fatalf("got:\n%s\nwant:\n%s", got, want)
		}
		if !d.Undo() || string(d.Source()) != src {
			t.Fatal("undo failed")
		}

		at, err = d.Duplicate("/children/0/children/0")
		if err != nil {
			t.Fatal(err)
		}
		if at != "/children/0/children/1" {
			t.Fatalf("dup pointer %q", at)
		}
		wantDup := strings.Replace(src, "<!-- about A -->", "<!-- about A -->\n    <text>A</text>", 1)
		if got := string(d.Source()); got != wantDup {
			t.Fatalf("dup got:\n%s\nwant:\n%s", got, wantDup)
		}
	})

	t.Run("same-line indented siblings insert inline", func(t *testing.T) {
		src := "<tml version=\"1\">\n  <col>\n    <text>A</text><text>B</text>\n  </col>\n</tml>\n"
		d := open(t, src)
		at, err := d.Insert("/children/0", 1, "<text>Mid</text>")
		if err != nil {
			t.Fatal(err)
		}
		if at != "/children/0/children/1" {
			t.Fatalf("pointer %q", at)
		}
		want := strings.Replace(src, "<text>A</text><text>B</text>", "<text>A</text><text>Mid</text><text>B</text>", 1)
		if got := string(d.Source()); got != want {
			t.Fatalf("got:\n%s\nwant:\n%s", got, want)
		}
	})
}

func TestMoveAncestryAndBothDirections(t *testing.T) {
	t.Run("non-canonical pointer into descendant is refused without panic", func(t *testing.T) {
		src := "<tml version=\"1\">\n  <col>\n    <card title=\"A\">\n      <text>x</text>\n    </card>\n  </col>\n</tml>\n"
		d := open(t, src)
		for _, tc := range []struct{ ptr, dst string }{
			{"/children/00", "/children/0/children/0"},
			{"/children/00", "/children/0"},
			{"/children/0", "/children/00/children/0"},
		} {
			if _, err := d.Move(tc.ptr, tc.dst, 0); !errors.Is(err, ErrInside) {
				t.Fatalf("Move(%q, %q): err=%v, want ErrInside", tc.ptr, tc.dst, err)
			}
			if string(d.Source()) != src || d.CanUndo() {
				t.Fatalf("Move(%q, %q) changed document", tc.ptr, tc.dst)
			}
		}
	})

	t.Run("moves inside one parent in both directions", func(t *testing.T) {
		src := "<tml version=\"1\">\n  <col>\n    <!-- first -->\n    <text>A</text>\n    <text>B</text>\n    <text>C</text>\n  </col>\n</tml>\n"
		cases := []struct {
			name    string
			ptr     string
			index   int
			wantPtr string
			want    string
		}{
			{
				"forward 0 to 2", "/children/0/children/0", 2, "/children/0/children/1",
				"<tml version=\"1\">\n  <col>\n    <text>B</text>\n    <!-- first -->\n    <text>A</text>\n    <text>C</text>\n  </col>\n</tml>\n",
			},
			{
				"forward 0 to end", "/children/0/children/0", 99, "/children/0/children/2",
				"<tml version=\"1\">\n  <col>\n    <text>B</text>\n    <text>C</text>\n    <!-- first -->\n    <text>A</text>\n  </col>\n</tml>\n",
			},
			{
				"forward 1 to end", "/children/0/children/1", 3, "/children/0/children/2",
				"<tml version=\"1\">\n  <col>\n    <!-- first -->\n    <text>A</text>\n    <text>C</text>\n    <text>B</text>\n  </col>\n</tml>\n",
			},
			{
				"backward 2 to 0", "/children/0/children/2", 0, "/children/0/children/0",
				"<tml version=\"1\">\n  <col>\n    <text>C</text>\n    <!-- first -->\n    <text>A</text>\n    <text>B</text>\n  </col>\n</tml>\n",
			},
			{
				"backward 2 to 1", "/children/0/children/2", 1, "/children/0/children/1",
				"<tml version=\"1\">\n  <col>\n    <!-- first -->\n    <text>A</text>\n    <text>C</text>\n    <text>B</text>\n  </col>\n</tml>\n",
			},
			{
				"backward 1 to 0", "/children/0/children/1", 0, "/children/0/children/0",
				"<tml version=\"1\">\n  <col>\n    <text>B</text>\n    <!-- first -->\n    <text>A</text>\n    <text>C</text>\n  </col>\n</tml>\n",
			},
		}
		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				d := open(t, src)
				at, err := d.Move(tc.ptr, "/children/0", tc.index)
				if err != nil {
					t.Fatal(err)
				}
				if at != tc.wantPtr {
					t.Fatalf("pointer %q, want %q", at, tc.wantPtr)
				}
				if got := string(d.Source()); got != tc.want {
					t.Fatalf("got:\n%s\nwant:\n%s", got, tc.want)
				}
				if !d.Undo() || string(d.Source()) != src {
					t.Fatalf("undo failed")
				}
			})
		}
	})

	t.Run("split swaps children in both directions", func(t *testing.T) {
		src := "<tml version=\"1\">\n  <split>\n    <text>Left</text>\n    <text>Right</text>\n  </split>\n</tml>\n"
		want := "<tml version=\"1\">\n  <split>\n    <text>Right</text>\n    <text>Left</text>\n  </split>\n</tml>\n"

		d := open(t, src)
		if at, err := d.Move("/children/0/children/0", "/children/0", 2); err != nil || at != "/children/0/children/1" {
			t.Fatalf("forward swap: at=%q err=%v", at, err)
		}
		if got := string(d.Source()); got != want {
			t.Fatalf("forward swap got:\n%s\nwant:\n%s", got, want)
		}

		d = open(t, src)
		if at, err := d.Move("/children/0/children/1", "/children/0", 0); err != nil || at != "/children/0/children/0" {
			t.Fatalf("backward swap: at=%q err=%v", at, err)
		}
		if got := string(d.Source()); got != want {
			t.Fatalf("backward swap got:\n%s\nwant:\n%s", got, want)
		}
	})
}

func TestCRLFPreserved(t *testing.T) {
	src := "<tml version=\"1\">\r\n  <col>\r\n    <!-- note -->\r\n    <text>A</text>\r\n    <card title=\"Empty\"/>\r\n  </col>\r\n</tml>\r\n"
	noBareLF := func(t *testing.T, b []byte) {
		t.Helper()
		for i, c := range b {
			if c == '\n' && (i == 0 || b[i-1] != '\r') {
				t.Fatalf("found bare LF at offset %d in %q", i, string(b))
			}
		}
	}

	t.Run("insert in empty part", func(t *testing.T) {
		d := open(t, src)
		if _, err := d.Insert("/children/0/children/1", 0, "<text>Hi</text>"); err != nil {
			t.Fatal(err)
		}
		noBareLF(t, d.Source())
		want := strings.Replace(src, `<card title="Empty"/>`, "<card title=\"Empty\">\r\n      <text>Hi</text>\r\n    </card>", 1)
		if got := string(d.Source()); got != want {
			t.Fatalf("got %q, want %q", got, want)
		}
	})

	t.Run("insert multiline LF part normalizes to CRLF", func(t *testing.T) {
		d := open(t, src)
		if _, err := d.Insert("/children/0", 2, "<card>\n  <text>Hi</text>\n</card>"); err != nil {
			t.Fatal(err)
		}
		noBareLF(t, d.Source())
		want := strings.Replace(src, `<card title="Empty"/>`, "<card title=\"Empty\"/>\r\n    <card>\r\n      <text>Hi</text>\r\n    </card>", 1)
		if got := string(d.Source()); got != want {
			t.Fatalf("got %q, want %q", got, want)
		}
	})

	t.Run("wrap keeps CRLF", func(t *testing.T) {
		d := open(t, src)
		if _, err := d.Wrap("/children/0/children/0", "card"); err != nil {
			t.Fatal(err)
		}
		noBareLF(t, d.Source())
		want := strings.Replace(src, "    <text>A</text>", "    <card>\r\n      <text>A</text>\r\n    </card>", 1)
		if got := string(d.Source()); got != want {
			t.Fatalf("got %q, want %q", got, want)
		}
	})

	t.Run("move and duplicate keep CRLF", func(t *testing.T) {
		d := open(t, src)
		if _, err := d.Move("/children/0/children/0", "/children/0/children/1", 0); err != nil {
			t.Fatal(err)
		}
		noBareLF(t, d.Source())
		if !d.Undo() || string(d.Source()) != src {
			t.Fatal("undo failed")
		}
		if _, err := d.Duplicate("/children/0/children/0"); err != nil {
			t.Fatal(err)
		}
		noBareLF(t, d.Source())
		want := strings.Replace(src, "<text>A</text>", "<text>A</text>\r\n    <text>A</text>", 1)
		if got := string(d.Source()); got != want {
			t.Fatalf("got %q, want %q", got, want)
		}
	})
}

func TestTabsPreserved(t *testing.T) {
	src := "<tml version=\"1\">\n\t<col>\n\t\t<text>A</text>\n\t\t<card title=\"Empty\"/>\n\t</col>\n</tml>\n"

	t.Run("insert in empty part uses tab step", func(t *testing.T) {
		d := open(t, src)
		if _, err := d.Insert("/children/0/children/1", 0, "<text>Hi</text>"); err != nil {
			t.Fatal(err)
		}
		want := strings.Replace(src, `<card title="Empty"/>`, "<card title=\"Empty\">\n\t\t\t<text>Hi</text>\n\t\t</card>", 1)
		if got := string(d.Source()); got != want {
			t.Fatalf("got %q, want %q", got, want)
		}
	})

	t.Run("wrap uses tab step", func(t *testing.T) {
		d := open(t, src)
		if _, err := d.Wrap("/children/0/children/0", "card"); err != nil {
			t.Fatal(err)
		}
		want := strings.Replace(src, "\t\t<text>A</text>", "\t\t<card>\n\t\t\t<text>A</text>\n\t\t</card>", 1)
		if got := string(d.Source()); got != want {
			t.Fatalf("got %q, want %q", got, want)
		}
	})

	t.Run("insert into empty root col in tab doc uses tab step", func(t *testing.T) {
		tabRoot := "<tml version=\"1\">\n\t<col/>\n</tml>\n"
		d := open(t, tabRoot)
		if _, err := d.Insert("/children/0", 0, "<text>Hi</text>"); err != nil {
			t.Fatal(err)
		}
		want := "<tml version=\"1\">\n\t<col>\n\t\t<text>Hi</text>\n\t</col>\n</tml>\n"
		if got := string(d.Source()); got != want {
			t.Fatalf("got %q, want %q", got, want)
		}
	})
}

func TestBOMPreservedAndStrippedFromInsert(t *testing.T) {
	const bom = "\xef\xbb\xbf"
	t.Run("document BOM stays intact across edits", func(t *testing.T) {
		src := bom + "<tml version=\"1\">\n  <col>\n    <text>A</text>\n  </col>\n</tml>\n"
		d := open(t, src)
		if err := d.Set("", "title", "Shop"); err != nil {
			t.Fatal(err)
		}
		want := strings.Replace(src, `<tml version="1">`, `<tml version="1" title="Shop">`, 1)
		if got := string(d.Source()); got != want {
			t.Fatalf("got %q, want %q", got, want)
		}
		if !d.Undo() || string(d.Source()) != src {
			t.Fatal("undo failed")
		}
	})

	t.Run("indented root after BOM keeps indent", func(t *testing.T) {
		src := bom + "  <col/>\n"
		d := open(t, src)
		if _, err := d.Insert("", 0, "<text>Hi</text>"); err != nil {
			t.Fatal(err)
		}
		want := bom + "  <col>\n    <text>Hi</text>\n  </col>\n"
		if got := string(d.Source()); got != want {
			t.Fatalf("got %q, want %q", got, want)
		}
	})

	t.Run("inserted part with BOM does not embed BOM in document", func(t *testing.T) {
		src := "<tml version=\"1\">\n  <col>\n    <text>A</text>\n  </col>\n</tml>\n"
		d := open(t, src)
		at, err := d.Insert("/children/0", 1, bom+"<text>B</text>")
		if err != nil {
			t.Fatal(err)
		}
		if at != "/children/0/children/1" {
			t.Fatalf("pointer %q", at)
		}
		if bytes.Contains(d.Source(), []byte(bom)) {
			t.Fatalf("BOM leaked into document: %q", string(d.Source()))
		}
		want := strings.Replace(src, "<text>A</text>", "<text>A</text>\n    <text>B</text>", 1)
		if got := string(d.Source()); got != want {
			t.Fatalf("got %q, want %q", got, want)
		}
	})
}

func TestMultilineAttributes(t *testing.T) {
	t.Run("multiline attribute value is not corrupted by reindent", func(t *testing.T) {
		src := "<tml version=\"1\">\n  <col>\n    <card title=\"Hello\n    world\"/>\n    <card title=\"Dst\"/>\n  </col>\n</tml>\n"
		d := open(t, src)
		wantTitle := d.Root().At("/children/0/children/0").AttrString("title")

		at, err := d.Wrap("/children/0/children/0", "col")
		if err != nil {
			t.Fatal(err)
		}
		gotTitle := d.Root().At(at + "/children/0").AttrString("title")
		if gotTitle != wantTitle {
			t.Fatalf("wrap corrupted multiline attr value: got %q, want %q\nsrc:\n%s", gotTitle, wantTitle, d.Source())
		}
		if !d.Undo() || string(d.Source()) != src {
			t.Fatal("undo failed")
		}

		at, err = d.Move("/children/0/children/0", "/children/0/children/1", 0)
		if err != nil {
			t.Fatal(err)
		}
		gotTitle = d.Root().At(at).AttrString("title")
		if gotTitle != wantTitle {
			t.Fatalf("move corrupted multiline attr value: got %q, want %q\nsrc:\n%s", gotTitle, wantTitle, d.Source())
		}
	})

	t.Run("attributes over many lines keep layout on set and unset", func(t *testing.T) {
		src := "<tml version=\"1\">\n  <col>\n    <card\n      title=\"Shop\"\n      pad=\"1\"\n      id=\"c1\"\n    >\n      <text>Hi</text>\n    </card>\n  </col>\n</tml>\n"
		d := open(t, src)
		if err := d.Set("/children/0/children/0", "pad", "3"); err != nil {
			t.Fatal(err)
		}
		wantSet := strings.Replace(src, `pad="1"`, `pad="3"`, 1)
		if got := string(d.Source()); got != wantSet {
			t.Fatalf("set got:\n%s\nwant:\n%s", got, wantSet)
		}
		if err := d.Unset("/children/0/children/0", "pad"); err != nil {
			t.Fatal(err)
		}
		wantUnset := strings.Replace(src, "\n      pad=\"1\"", "", 1)
		if got := string(d.Source()); got != wantUnset {
			t.Fatalf("unset got:\n%s\nwant:\n%s", got, wantUnset)
		}
	})
}

func TestRawTextParts(t *testing.T) {
	src := "<tml version=\"1\">\n  <col>\n    <code lang=\"go\">\n\tfmt.Println(\"hi\")\n</code>\n    <markdown>\n# Title\n\n> quote\n</markdown>\n    <mermaid>\ngraph LR\n  A --> B\n</mermaid>\n    <card title=\"Box\"/>\n  </col>\n</tml>\n"

	t.Run("SetText keeps raw lines tabs quotes and arrows verbatim", func(t *testing.T) {
		d := open(t, src)
		codeBody := "\nfunc f(a, b int) bool {\n\treturn a < b && b > 0\n}\n"
		if err := d.SetText("/children/0/children/0", codeBody); err != nil {
			t.Fatal(err)
		}
		wantCode := "\nfunc f(a, b int) bool {\n\treturn a &lt; b &amp;&amp; b > 0\n}\n"
		want := strings.Replace(src, "\n\tfmt.Println(\"hi\")\n", wantCode, 1)
		if got := string(d.Source()); got != want {
			t.Fatalf("code SetText got:\n%s\nwant:\n%s", got, want)
		}
		if got := d.Root().At("/children/0/children/0").Children[0].Text; got != codeBody {
			t.Fatalf("parsed code text %q, want %q", got, codeBody)
		}

		mermaidBody := "\ngraph TD\n  A --> B\n  B --> C\n"
		if err := d.SetText("/children/0/children/2", mermaidBody); err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(string(d.Source()), "<mermaid>\ngraph TD\n  A --> B\n  B --> C\n</mermaid>") {
			t.Fatalf("mermaid SetText mangled source:\n%s", d.Source())
		}
	})

	t.Run("moving and wrapping raw parts keeps body byte-identical", func(t *testing.T) {
		for idx, wantBody := range []string{
			"\n\tfmt.Println(\"hi\")\n",
			"\n# Title\n\n> quote\n",
			"\ngraph LR\n  A --> B\n",
		} {
			d := open(t, src)
			ptr := "/children/0/children/" + string(rune('0'+idx))
			at, err := d.Move(ptr, "/children/0/children/3", 0)
			if err != nil {
				t.Fatalf("move %d: %v", idx, err)
			}
			if got := d.Root().At(at).Children[0].Text; got != wantBody {
				t.Fatalf("move %d changed raw text: got %q, want %q", idx, got, wantBody)
			}
			if !strings.Contains(string(d.Source()), wantBody) {
				t.Fatalf("move %d changed raw source bytes:\n%s", idx, d.Source())
			}
		}
	})
}

func TestTextBetweenPartsAndInlineContainers(t *testing.T) {
	t.Run("insert at end after text stays inline", func(t *testing.T) {
		src := "<tml version=\"1\">\n  <text>Hello <b>world</b>!</text>\n</tml>\n"
		d := open(t, src)
		at, err := d.Insert("/children/0", 3, "<i>end</i>")
		if err != nil {
			t.Fatal(err)
		}
		if at != "/children/0/children/3" {
			t.Fatalf("pointer %q, want /children/0/children/3", at)
		}
		want := strings.Replace(src, "!</text>", "!<i>end</i></text>", 1)
		if got := string(d.Source()); got != want {
			t.Fatalf("got:\n%s\nwant:\n%s", got, want)
		}
	})

	t.Run("insert into empty inline tag injects no spaces", func(t *testing.T) {
		src := "<tml version=\"1\">\n  <text>a<b/>c</text>\n</tml>\n"
		d := open(t, src)
		at, err := d.Insert("/children/0/children/1", 0, "<i>x</i>")
		if err != nil {
			t.Fatal(err)
		}
		if at != "/children/0/children/1/children/0" {
			t.Fatalf("pointer %q", at)
		}
		want := strings.Replace(src, "<b/>", "<b><i>x</i></b>", 1)
		if got := string(d.Source()); got != want {
			t.Fatalf("got:\n%s\nwant:\n%s", got, want)
		}
		// Must have only 1 child inside <b> (no injected whitespace text nodes).
		if got := len(d.Root().At("/children/0/children/1").Children); got != 1 {
			t.Fatalf("<b> has %d children, want 1", got)
		}
	})

	t.Run("move inline tag past trailing text stays inline", func(t *testing.T) {
		src := "<tml version=\"1\">\n  <text>Hello <b>world</b> and <i>more</i>!</text>\n</tml>\n"
		d := open(t, src)
		at, err := d.Move("/children/0/children/1", "/children/0", 5)
		if err != nil {
			t.Fatal(err)
		}
		if at != "/children/0/children/3" {
			t.Fatalf("pointer %q", at)
		}
		want := "<tml version=\"1\">\n  <text>Hello  and <i>more</i>!<b>world</b></text>\n</tml>\n"
		if got := string(d.Source()); got != want {
			t.Fatalf("got:\n%s\nwant:\n%s", got, want)
		}
	})
}

func TestStateElementAndNameValidation(t *testing.T) {
	t.Run("Set and Unset work on <state> element with odd JSON", func(t *testing.T) {
		src := "<tml version=\"1\">\n  <!-- initial state -->\n  <state>\n    {\n      \"arrow\": \"-->\",\n      \"tag\": \"&lt;/tml&gt;\",\n      \"gt\": \">\",\n      \"n\": <!-- comment --> 1\n    }\n  </state>\n  <col>\n    <text>Hi</text>\n  </col>\n</tml>\n"
		d := open(t, src)

		// Editing another part leaves <state> byte-for-byte identical.
		if err := d.Set("/children/0", "gap", "2"); err != nil {
			t.Fatal(err)
		}
		wantGap := strings.Replace(src, "<col>", `<col gap="2">`, 1)
		if got := string(d.Source()); got != wantGap {
			t.Fatalf("edit beside state changed extra bytes:\ngot:\n%s\nwant:\n%s", got, wantGap)
		}
		if !d.Undo() || string(d.Source()) != src {
			t.Fatal("undo failed")
		}

		// Set("", "state", ...) updates <state> body in place.
		if err := d.Set("", "state", `{"n": 2, "gt": ">"}`); err != nil {
			t.Fatal(err)
		}
		wantSet := "<tml version=\"1\">\n  <!-- initial state -->\n  <state>{\"n\": 2, \"gt\": \">\"}</state>\n  <col>\n    <text>Hi</text>\n  </col>\n</tml>\n"
		if got := string(d.Source()); got != wantSet {
			t.Fatalf("set state got:\n%s\nwant:\n%s", got, wantSet)
		}

		// Bad JSON is refused without changing anything.
		if err := d.Set("", "state", "{not json"); err == nil {
			t.Fatal("expected error for invalid JSON")
		}
		if got := string(d.Source()); got != wantSet {
			t.Fatal("refused set state changed document")
		}

		// Unset("", "state") removes <state> element and keeps the comment above it.
		if err := d.Unset("", "state"); err != nil {
			t.Fatal(err)
		}
		wantUnset := "<tml version=\"1\">\n  <!-- initial state -->\n  <col>\n    <text>Hi</text>\n  </col>\n</tml>\n"
		if got := string(d.Source()); got != wantUnset {
			t.Fatalf("unset state got:\n%s\nwant:\n%s", got, wantUnset)
		}
		if !d.Undo() || string(d.Source()) != wantSet {
			t.Fatal("undo unset state failed")
		}
	})

	t.Run("Set updates self-closing <state/>", func(t *testing.T) {
		src := "<tml version=\"1\">\n  <state/>\n  <col/>\n</tml>\n"
		d := open(t, src)
		if err := d.Set("", "state", `{"a": 1}`); err != nil {
			t.Fatal(err)
		}
		want := "<tml version=\"1\">\n  <state>{\"a\": 1}</state>\n  <col/>\n</tml>\n"
		if got := string(d.Source()); got != want {
			t.Fatalf("got:\n%s\nwant:\n%s", got, want)
		}
	})

	t.Run("invalid attribute or box names are refused", func(t *testing.T) {
		src := "<tml version=\"1\">\n  <col>\n    <text>Hi</text>\n  </col>\n</tml>\n"
		d := open(t, src)
		if err := d.Set("/children/0", `gap="1" pad`, "2"); err == nil {
			t.Fatalf("attribute injection succeeded:\n%s", d.Source())
		}
		if string(d.Source()) != src || d.CanUndo() {
			t.Fatal("refused Set changed document")
		}
		if err := d.Set("/children/0", "", "1"); err == nil {
			t.Fatal("empty attribute name succeeded")
		}
		if _, err := d.Wrap("/children/0", `card title="x"><text`); err == nil {
			t.Fatal("invalid box name succeeded")
		}
		if string(d.Source()) != src || d.CanUndo() {
			t.Fatal("refused Wrap changed document")
		}
	})
}

func TestGreaterThanInQuotes(t *testing.T) {
	src := "<tml version=\"1\">\n  <col>\n    <stat label=\"a > b\" value='c /> d'/>\n    <card title=\"x > y\">\n      <text>hi</text>\n    </card>\n  </col>\n</tml>\n"
	d := open(t, src)

	if err := d.Set("/children/0/children/0", "label", "p > q"); err != nil {
		t.Fatal(err)
	}
	wantSet := strings.Replace(src, `label="a > b"`, `label="p &gt; q"`, 1)
	if got := string(d.Source()); got != wantSet {
		t.Fatalf("set got:\n%s\nwant:\n%s", got, wantSet)
	}
	if !d.Undo() || string(d.Source()) != src {
		t.Fatal("undo set failed")
	}

	at, err := d.Insert("/children/0/children/1", 1, "<text>bye</text>")
	if err != nil {
		t.Fatal(err)
	}
	if at != "/children/0/children/1/children/1" {
		t.Fatalf("pointer %q", at)
	}
	wantIns := strings.Replace(src, "<text>hi</text>", "<text>hi</text>\n      <text>bye</text>", 1)
	if got := string(d.Source()); got != wantIns {
		t.Fatalf("insert got:\n%s\nwant:\n%s", got, wantIns)
	}
	if !d.Undo() || string(d.Source()) != src {
		t.Fatal("undo insert failed")
	}

	if err := d.Remove("/children/0/children/0"); err != nil {
		t.Fatal(err)
	}
	wantRem := strings.Replace(src, "    <stat label=\"a > b\" value='c /> d'/>\n", "", 1)
	if got := string(d.Source()); got != wantRem {
		t.Fatalf("remove got:\n%s\nwant:\n%s", got, wantRem)
	}
}

func TestOneLineFile(t *testing.T) {
	src := `<tml version="1"><col><text>A</text><text>B</text><card title="C"/></col></tml>`
	d := open(t, src)

	if at, err := d.Insert("/children/0", 1, "<text>M</text>"); err != nil || at != "/children/0/children/1" {
		t.Fatalf("insert: at=%q err=%v", at, err)
	}
	wantIns := `<tml version="1"><col><text>A</text><text>M</text><text>B</text><card title="C"/></col></tml>`
	if got := string(d.Source()); got != wantIns {
		t.Fatalf("insert got %q, want %q", got, wantIns)
	}

	if at, err := d.Move("/children/0/children/2", "/children/0", 0); err != nil || at != "/children/0/children/0" {
		t.Fatalf("move: at=%q err=%v", at, err)
	}
	wantMove := `<tml version="1"><col><text>B</text><text>A</text><text>M</text><card title="C"/></col></tml>`
	if got := string(d.Source()); got != wantMove {
		t.Fatalf("move got %q, want %q", got, wantMove)
	}

	if at, err := d.Wrap("/children/0/children/0", "card"); err != nil || at != "/children/0/children/0" {
		t.Fatalf("wrap: at=%q err=%v", at, err)
	}
	wantWrap := `<tml version="1"><col><card><text>B</text></card><text>A</text><text>M</text><card title="C"/></col></tml>`
	if got := string(d.Source()); got != wantWrap {
		t.Fatalf("wrap got %q, want %q", got, wantWrap)
	}

	if err := d.Remove("/children/0/children/1"); err != nil {
		t.Fatal(err)
	}
	wantRem := `<tml version="1"><col><card><text>B</text></card><text>M</text><card title="C"/></col></tml>`
	if got := string(d.Source()); got != wantRem {
		t.Fatalf("remove got %q, want %q", got, wantRem)
	}

	for range 4 {
		if !d.Undo() {
			t.Fatal("expected undo")
		}
	}
	if string(d.Source()) != src {
		t.Fatalf("undo all got %q, want %q", d.Source(), src)
	}
}

func TestPartWithChildrenAttribute(t *testing.T) {
	src := "<tml version=\"1\">\n  <state>{\"nodes\": [{\"name\": \"root\", \"kids\": []}]}</state>\n  <col>\n    <tree items=\"state.nodes\" children=\"kids\"/>\n    <tree items=\"state.nodes\" children=\"sub\"></tree>\n  </col>\n</tml>\n"
	d := open(t, src)

	if err := d.Set("/children/0/children/0", "children", "items"); err != nil {
		t.Fatal(err)
	}
	wantSet := strings.Replace(src, `children="kids"`, `children="items"`, 1)
	if got := string(d.Source()); got != wantSet {
		t.Fatalf("set got:\n%s\nwant:\n%s", got, wantSet)
	}

	// Inserting a child into a part with a children attribute is refused and changes nothing.
	if _, err := d.Insert("/children/0/children/0", 0, "<text>no</text>"); err == nil {
		t.Fatal("expected error inserting into tree with children attr")
	}
	if err := d.SetText("/children/0/children/1", "no"); err == nil {
		t.Fatal("expected error setting text on tree with children attr")
	}
	if got := string(d.Source()); got != wantSet {
		t.Fatal("refused op changed document")
	}

	if err := d.Unset("/children/0/children/0", "children"); err != nil {
		t.Fatal(err)
	}
	wantUnset := strings.Replace(wantSet, ` children="items"`, "", 1)
	if got := string(d.Source()); got != wantUnset {
		t.Fatalf("unset got:\n%s\nwant:\n%s", got, wantUnset)
	}

	if at, err := d.Wrap("/children/0/children/1", "card"); err != nil || at != "/children/0/children/1" {
		t.Fatalf("wrap: at=%q err=%v", at, err)
	}
	wantWrap := strings.Replace(wantUnset, "    <tree items=\"state.nodes\" children=\"sub\"></tree>", "    <card>\n      <tree items=\"state.nodes\" children=\"sub\"></tree>\n    </card>", 1)
	if got := string(d.Source()); got != wantWrap {
		t.Fatalf("wrap got:\n%s\nwant:\n%s", got, wantWrap)
	}
}

func TestNearLimits(t *testing.T) {
	t.Run("at depth limit 32", func(t *testing.T) {
		// Depth 32: <tml> (1) + 30 <col> (2..31) + <spacer/> (32).
		var sb strings.Builder
		sb.WriteString(`<tml version="1">`)
		for range 30 {
			sb.WriteString(`<col>`)
		}
		sb.WriteString(`<spacer/>`)
		for range 30 {
			sb.WriteString(`</col>`)
		}
		sb.WriteString(`</tml>`)
		src := sb.String()
		d := open(t, src)

		leafPtr := strings.Repeat("/children/0", 31)
		parentPtr := strings.Repeat("/children/0", 30)

		// Wrapping the depth-32 leaf would hit depth 33 and must be refused.
		if _, err := d.Wrap(leafPtr, "col"); err == nil {
			t.Fatal("expected depth limit error on wrap")
		}
		if string(d.Source()) != src || d.CanUndo() {
			t.Fatal("refused wrap changed document")
		}

		// Adding a sibling at depth 32 stays within the limit.
		if _, err := d.Insert(parentPtr, 1, "<spacer/>"); err != nil {
			t.Fatalf("insert at depth 32 failed: %v", err)
		}
		want := strings.Replace(src, "<spacer/>", "<spacer/><spacer/>", 1)
		if got := string(d.Source()); got != want {
			t.Fatalf("insert at depth 32 changed unexpected bytes")
		}
		if !d.Undo() || string(d.Source()) != src {
			t.Fatal("undo at depth 32 failed")
		}
	})

	t.Run("at node limit 5000", func(t *testing.T) {
		// <tml> (1) + <col> (2) + 4998 <spacer/> = 5000 nodes.
		var sb strings.Builder
		sb.WriteString("<tml version=\"1\">\n  <col>\n")
		for range 4998 {
			sb.WriteString("    <spacer/>\n")
		}
		sb.WriteString("  </col>\n</tml>\n")
		src := sb.String()
		d := open(t, src)

		// Adding 1 node exceeds 5000 and must be refused.
		if _, err := d.Insert("/children/0", 0, "<spacer/>"); err == nil {
			t.Fatal("expected node limit error on insert")
		}
		if _, err := d.Duplicate("/children/0/children/0"); err == nil {
			t.Fatal("expected node limit error on duplicate")
		}
		if string(d.Source()) != src || d.CanUndo() {
			t.Fatal("refused op at 5000 nodes changed document")
		}

		// Editing an attribute and moving within 5000 nodes still succeed.
		if err := d.Set("/children/0/children/0", "grow", "1"); err != nil {
			t.Fatalf("set at 5000 nodes failed: %v", err)
		}
		want := strings.Replace(src, "<spacer/>", `<spacer grow="1"/>`, 1)
		if got := string(d.Source()); got != want {
			t.Fatal("set at 5000 nodes changed unexpected bytes")
		}
		if _, err := d.Move("/children/0/children/0", "/children/0", 4998); err != nil {
			t.Fatalf("move at 5000 nodes failed: %v", err)
		}
		if !d.Undo() || !d.Undo() || string(d.Source()) != src {
			t.Fatal("undo at 5000 nodes failed")
		}
	})

	t.Run("near the byte limit", func(t *testing.T) {
		prefix := "<tml version=\"1\"><text>"
		suffix := "</text></tml>"
		padLen := tml.PersonLimits().DocBytes - len(prefix) - len(suffix) - 2
		src := prefix + strings.Repeat("a", padLen) + suffix
		d := open(t, src)

		// Adding an attribute pushes past the limit and must be refused.
		if err := d.Set("/children/0", "id", "too-big"); err == nil {
			t.Fatal("expected byte limit error")
		}
		if string(d.Source()) != src || d.CanUndo() {
			t.Fatal("refused op at byte limit changed document")
		}
		// Shrinking text succeeds.
		if err := d.SetText("/children/0", "small"); err != nil {
			t.Fatalf("shrink failed: %v", err)
		}
		if got := string(d.Source()); got != prefix+"small"+suffix {
			t.Fatalf("got %q", got)
		}
		if !d.Undo() || string(d.Source()) != src {
			t.Fatal("undo at byte limit failed")
		}
	})
}
