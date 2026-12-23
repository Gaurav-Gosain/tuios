package edit

import (
	"bytes"
	"strings"
	"testing"

	"tuios.dev/tml"
)

const shop = `<!-- my shop -->
<tml version="1" title="Shop">
  <state>{"cups": 128, "a": [1, 2]}</state>
  <col gap="1">
    <!-- the numbers -->
    <row gap="3">
      <stat label="Cups"   value="{state.cups}"/>
      <stat label='Money' value="412"/>
    </row>

    <sparkline values="state.a" id="line"/>
    <code>
  keep
    this
</code>
    <card title="Empty"/>
  </col>
</tml>
`

func open(t testing.TB, src string) *Doc {
	t.Helper()
	d, err := Open([]byte(src))
	if err != nil {
		t.Fatal(err)
	}
	return d
}

func TestOperationsKeepTheRestOfTheText(t *testing.T) {
	const col = "/children/0"
	for _, tc := range []struct {
		name     string
		do       func(d *Doc) (string, error)
		at       string
		old, new string
	}{
		{"set", func(d *Doc) (string, error) { return "", d.Set(col+"/children/0/children/0", "label", `A "b" <c>`) }, "",
			`label="Cups"   value`, `label='A "b" &lt;c&gt;'   value`},
		{"set new", func(d *Doc) (string, error) { return "", d.Set(col+"/children/3", "pad", "1") }, "",
			`<card title="Empty"/>`, `<card title="Empty" pad="1"/>`},
		{"unset", func(d *Doc) (string, error) { return "", d.Unset(col+"/children/0", "gap") }, "",
			`<row gap="3">`, `<row>`},
		{"insert in an empty part", func(d *Doc) (string, error) { return d.Insert(col+"/children/3", 0, `<text>Hi</text>`) }, col + "/children/3/children/0",
			`<card title="Empty"/>`, "<card title=\"Empty\">\n      <text>Hi</text>\n    </card>"},
		{"insert first goes above the comment", func(d *Doc) (string, error) { return d.Insert(col, 0, `<text>Hi</text>`) }, col + "/children/0",
			"    <!-- the numbers -->", "    <text>Hi</text>\n    <!-- the numbers -->"},
		{"insert last", func(d *Doc) (string, error) { return d.Insert(col, 99, `<text>Hi</text>`) }, col + "/children/4",
			`<card title="Empty"/>`, "<card title=\"Empty\"/>\n    <text>Hi</text>"},
		{"remove takes its comment", func(d *Doc) (string, error) { return "", d.Remove(col + "/children/0") }, "",
			"    <!-- the numbers -->\n    <row gap=\"3\">\n      <stat label=\"Cups\"   value=\"{state.cups}\"/>\n      <stat label='Money' value=\"412\"/>\n    </row>\n", ""},
		{"wrap", func(d *Doc) (string, error) { return d.Wrap(col+"/children/1", "card") }, col + "/children/1",
			`    <sparkline values="state.a" id="line"/>`, "    <card>\n      <sparkline values=\"state.a\" id=\"line\"/>\n    </card>"},
		{"wrap with attributes", func(d *Doc) (string, error) { return d.Wrap(col+"/children/3", `row gap="2"`) }, col + "/children/3",
			`<card title="Empty"/>`, "<row gap=\"2\">\n      <card title=\"Empty\"/>\n    </row>"},
		{"a group is one step", func(d *Doc) (string, error) {
			return "", d.Group(func() error {
				if _, err := d.Wrap(col+"/children/3", "row"); err != nil {
					return err
				}
				_, err := d.Insert(col+"/children/3", 1, "<text>Hi</text>")
				return err
			})
		}, "",
			`    <card title="Empty"/>`, "    <row>\n      <card title=\"Empty\"/>\n      <text>Hi</text>\n    </row>"},
		{"duplicate drops the id", func(d *Doc) (string, error) { return d.Duplicate(col + "/children/1") }, col + "/children/2",
			`id="line"/>`, "id=\"line\"/>\n    <sparkline values=\"state.a\"/>"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			d := open(t, shop)
			at, err := tc.do(d)
			if err != nil {
				t.Fatal(err)
			}
			if at != tc.at {
				t.Errorf("pointer %q, want %q", at, tc.at)
			}
			want := strings.Replace(shop, tc.old, tc.new, 1)
			if got := string(d.Source()); got != want {
				t.Errorf("got:\n%s\nwant:\n%s", got, want)
			}
			if !d.Undo() || string(d.Source()) != shop {
				t.Errorf("undo gave:\n%s", d.Source())
			}
			if !d.Redo() || string(d.Source()) != want {
				t.Errorf("redo gave:\n%s", d.Source())
			}
		})
	}
}

func TestMoveCarriesTheCommentAndTheIndent(t *testing.T) {
	d := open(t, shop)
	at, err := d.Move("/children/0/children/0", "/children/0/children/3", 0)
	if err != nil {
		t.Fatal(err)
	}
	if at != "/children/0/children/2/children/0" || d.Root().At(at).Type != "row" {
		t.Errorf("the row is not at %q", at)
	}
	want := "    <card title=\"Empty\">\n      <!-- the numbers -->\n      <row gap=\"3\">\n        <stat label=\"Cups\"   value=\"{state.cups}\"/>\n        <stat label='Money' value=\"412\"/>\n      </row>\n    </card>\n"
	if !strings.Contains(string(d.Source()), want) {
		t.Errorf("got:\n%s", d.Source())
	}
	if !strings.Contains(string(d.Source()), "<code>\n  keep\n    this\n</code>") {
		t.Error("the code text changed")
	}
}

func TestRefusedOperationsChangeNothing(t *testing.T) {
	d := open(t, shop)
	for name, do := range map[string]func() error{
		"into itself":  func() error { _, err := d.Move("/children/0", "/children/0/children/0", 0); return err },
		"the root":     func() error { return d.Remove("") },
		"no such part": func() error { return d.Remove("/children/9") },
		"bad value":    func() error { return d.Set("/children/0", "gap", "wide") },
		"bad part":     func() error { _, err := d.Insert("/children/0", 0, "<nope/>"); return err },
		"two parts":    func() error { _, err := d.Insert("/children/0", 0, "<row/><row/>"); return err },
		"a group with a bad step": func() error {
			return d.Group(func() error {
				if err := d.Remove("/children/0/children/0"); err != nil {
					return err
				}
				return d.Remove("/children/9")
			})
		},
		"same id": func() error { return d.Set("/children/0", "id", "line") },
	} {
		if do() == nil {
			t.Errorf("%s: no error", name)
		}
		if string(d.Source()) != shop || d.CanUndo() {
			t.Fatalf("%s: the document changed", name)
		}
	}
}

func FuzzOperations(f *testing.F) {
	f.Add(shop, []byte{0, 1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12, 13, 14, 15})
	f.Add("<tml version=\"1\" title=\"x\"><col><row><text>a</text><text>b</text></row><card/></col></tml>", []byte{1, 5, 2, 9, 3, 1, 1, 1, 2, 2, 7, 7, 5, 4, 3, 2})
	f.Add("<col>\r\n\t<!-- a -->\r\n\t<row  ></row>\r\n\t<text>a <b>c</b> d</text><spacer /></col>", []byte{2, 3, 0, 1, 1, 2, 0, 1, 2, 2, 1, 1, 3, 2, 3, 0})
	parts := []string{"<text>New</text>", "<row/>", "<card title=\"C\">\n  <stat label=\"a\" value=\"1\"/>\n</card>", "<!-- note -->\n<code>\n a\n</code>"}
	f.Fuzz(func(t *testing.T, src string, ops []byte) {
		d, err := Open([]byte(src))
		if err != nil || len(ops) > 64 {
			return
		}
		steps := [][]byte{d.Source()}
		for i := 0; i+3 < len(ops); i += 4 {
			var ptrs []string
			d.Root().Walk(func(n *tml.Node, p string) bool {
				if !n.IsText() {
					ptrs = append(ptrs, p)
				}
				return true
			})
			a, b := ptrs[int(ops[i+1])%len(ptrs)], ptrs[int(ops[i+2])%len(ptrs)]
			k, before := int(ops[i+3])%6, d.Source()
			var at, typ string
			var err error
			switch ops[i] % 9 {
			case 0:
				at, err = d.Insert(a, k, parts[int(ops[i+2])%len(parts)])
			case 1, 2:
				typ = d.Root().At(a).Type
				at, err = d.Move(a, b, k)
			case 3:
				err = d.Remove(a)
			case 4:
				typ = d.Root().At(a).Type
				at, err = d.Duplicate(a)
			case 5:
				typ = "card"
				at, err = d.Wrap(a, "card")
			case 6:
				err = d.Set(a, []string{"gap", "id", "pad", "title", "grow", "label"}[k], string(ops[i+1:i+4]))
			case 7:
				err = d.SetText(a, string(ops[i+1:i+4]))
			case 8:
				err = d.Group(func() error {
					if _, err := d.Wrap(a, `row gap="1"`); err != nil {
						return err
					}
					if _, err := d.Insert(a, k%2, parts[k%len(parts)]); err != nil {
						return err
					}
					return d.Remove(b)
				})
			}
			if err != nil {
				if !bytes.Equal(before, d.Source()) {
					t.Fatalf("a refused operation changed the text: %v", err)
				}
				continue
			}
			if typ != "" && d.Root().At(at).Type != typ {
				t.Fatalf("op %d: %q is %q, want %q in\n%s", ops[i]%9, at, d.Root().At(at).Type, typ, d.Source())
			}
			if _, _, err := tml.Check(d.Source(), nil); err != nil {
				t.Fatalf("not valid: %v\n%s", err, d.Source())
			}
			if !bytes.Equal(before, d.Source()) {
				steps = append(steps, d.Source())
			}
		}
		for i := len(steps) - 2; i >= 0; i-- {
			if !d.Undo() || !bytes.Equal(d.Source(), steps[i]) {
				t.Fatalf("undo to step %d gave\n%s\nwant\n%s", i, d.Source(), steps[i])
			}
		}
		if d.Undo() {
			t.Fatal("undo has more steps than operations")
		}
		for i := 1; i < len(steps); i++ {
			if !d.Redo() || !bytes.Equal(d.Source(), steps[i]) {
				t.Fatalf("redo to step %d", i)
			}
		}
	})
}

func TestAmendJoinsTheLastStep(t *testing.T) {
	src := `<tml version="1"><text>a</text></tml>`
	d, err := Open([]byte(src))
	if err != nil {
		t.Fatal(err)
	}
	set := func(v string) func() error { return func() error { return d.Set("", "title", v) } }
	if err := d.SetText("/children/0", "b"); err != nil {
		t.Fatal(err)
	}
	if err := d.Amend(set("One")); err != nil {
		t.Fatal(err)
	}
	both := string(d.Source())
	if err := d.Amend(func() error { _ = set("Two")(); return ErrNoPart }); err == nil || string(d.Source()) != both {
		t.Errorf("a failed change stays: %s", d.Source())
	}
	if !d.Undo() || string(d.Source()) != src || d.CanUndo() {
		t.Errorf("one undo gives %s", d.Source())
	}
	if !d.Redo() || string(d.Source()) != both {
		t.Errorf("redo gives %s", d.Source())
	}
	for d.Undo() {
	}
	if err := d.Amend(set("One")); err != nil || !d.Undo() || string(d.Source()) != src {
		t.Errorf("with no step: %v, %s", err, d.Source())
	}
}
