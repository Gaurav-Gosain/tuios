package editor

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const salesCSV = "Day,Time,Cups,Money\n22 Dec,7 am,9,$27\n22 Dec,10 am,31,$98\n22 Dec,3 pm,closed,$0\n22 Dec,4 pm,8,$25\n"

func diskOptions(dir string) Options {
	return Options{
		Read: os.ReadFile,
		List: func(at string) (Folder, error) {
			if at == "" {
				at = dir
			}
			all, err := os.ReadDir(at)
			f := Folder{Name: filepath.Base(at), Up: filepath.Dir(at)}
			for _, d := range all {
				f.Files = append(f.Files, File{Name: d.Name(), Path: filepath.Join(at, d.Name()), Dir: d.IsDir()})
			}
			return f, err
		},
	}
}

func TestPasteRows(t *testing.T) {
	src := []byte(strings.Replace(string(idea2(t, "shop")), "<stat id=\"sample-1\" label=\"\" value=\"128\"", "<stat label=\"\" value=\"128\"", 1))
	e, h := host(t, Options{Source: src}, 150, 44)
	x, y := at(t, h, "Cups by hour")
	tap(h, x+4, y+6)
	h.Paste(strings.ReplaceAll(salesCSV, ",", "\t"))
	for _, s := range []string{"You pasted 4 rows.", "What stands under the bars?", "31 cups", "A look, not used yet", "4 new rows replace your 8.", "The rest of your app is above"} {
		at(t, h, s)
	}
	if _, _, ok := h.Find("3 pm says"); !ok {
		t.Fatalf("the bad row is not named:\n%s", h.Text())
	}
	for i, l := range strings.Split(h.Text(), "\n") {
		if j := strings.LastIndex(l, "closed"); j > 0 && !strings.Contains(l, "says") {
			x, y = len([]rune(l[:j])), i
		}
	}
	tap(h, x, y)
	h.Press("5", "enter")
	if _, _, ok := h.Find("3 pm says"); ok {
		t.Fatal("the row is still bad after a number is typed")
	}
	x, y = at(t, h, "$25")
	tap(h, x, y)
	if s := string(e.Source()); !strings.Contains(s, `"Money":98`) {
		t.Fatalf("money is not the height:\n%s", s)
	}
	h.Press("esc")
	if string(e.Source()) != string(src) {
		t.Fatalf("Esc does not give the old rows back:\n%s", e.Source())
	}
	h.Paste(salesCSV)
	x, y = at(t, h, "Use these 4 rows")
	tap(h, x, y)
	if e.grid == nil {
		t.Fatal("the numbers are not open after Use")
	}
	valid(t, e.Source())
	if s := string(e.Source()); !strings.Contains(s, `{"time":"3 pm","cups":"closed"}`) {
		t.Fatal(s)
	}
	h.Press("ctrl+z")
	if string(e.Source()) != string(src) {
		t.Fatalf("one undo does not give the old file back:\n%s", e.Source())
	}
}

func TestPasteInEveryPart(t *testing.T) {
	pastes := []string{salesCSV, "4\n5\n6", "milk\nbread", "a,1\nb,2\nc,3", "x\ty\tz\tw\tq\tr\ts\n1\t2\t3\t4\t5\t6\t7\n", "Task,Done\nMilk,yes\n", "\n\n", "\"a\nb", "a\n" + strings.Repeat("b,1\n", 60)}
	for _, name := range []string{"garden", "computer", "shop"} {
		src := idea2(t, name)
		for _, size := range [][2]int{{80, 24}, {150, 44}} {
			e, h := host(t, Options{Source: src}, 150, 44)
			h.Resize(size[0], size[1])
			h.Draw()
			for _, u := range e.sc.units {
				if !e.hasRows(e.doc.Root().At(u.in)) {
					continue
				}
				for i, text := range pastes {
					e.sel = u.ptr
					h.Paste(text)
					if i == 6 || i == 7 {
						h.Press("esc", "esc")
						continue
					}
					if !e.pasting() {
						t.Fatalf("%s %v %s: %q opens nothing: %s", name, size, u.kind, text, e.note)
					}
					h.Press("right", "down", "9", "enter", "left", "ctrl+z", "tab", "end", "pgup")
					h.Text()
					h.Press("enter")
					if e.pasting() {
						t.Fatalf("%s %v %s: %q: Enter does not keep it: %s", name, size, u.kind, text, e.note)
					}
					valid(t, e.Source())
					h.Press("ctrl+z", "esc")
					if string(e.Source()) != string(src) {
						t.Fatalf("%s %v %s: undo of %q leaves\n%s", name, size, u.kind, text, e.Source())
					}
				}
			}
		}
	}
}

func TestOpenAFile(t *testing.T) {
	dir := t.TempDir()
	good := strings.Replace(salesCSV, "closed", "2", 1)
	for name, text := range map[string]string{"sales.csv": good, "it's.csv": good, "bad.csv": salesCSV, "photo.png": "x"} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	src := idea2(t, "shop")
	o := diskOptions(dir)
	o.Source = src
	e, h := host(t, o, 150, 44)
	pick := func(name string) {
		t.Helper()
		x, y := at(t, h, name)
		tap(h, x, y)
	}
	x, y := at(t, h, "Cups by hour")
	tap(h, x+4, y+6)
	tap(h, x+4, y+6)
	pick("Open a file")
	if strings.Contains(h.Text(), "photo.png") {
		t.Fatal("a file that it cannot read is in the list")
	}
	pick("bad.csv")
	h.Press("enter")
	if !e.pasting() || !strings.Contains(h.Text(), "Try again") {
		t.Fatal("a file with a bad row is used")
	}
	h.Press("esc")
	pick("Open a file")
	pick("it's.csv")
	pick("Use this file")
	valid(t, e.Source())
	s := string(e.Source())
	if !strings.Contains(s, "data=\"state.it_s\"") || !strings.Contains(s, `x="Time" y="Cups"`) || e.grid.file != "it's.csv" {
		t.Fatalf("no link to the file:\n%s", s)
	}
	h.Press("7")
	if e.note == "" || string(e.Source()) != s {
		t.Fatal("a number from a file can be typed over")
	}
	pick("Fill by hand")
	if s := string(e.Source()); strings.Contains(s, "<data ") || strings.Contains(s, "_time") {
		t.Fatalf("the file is still in the app:\n%s", s)
	}
	h.Press("ctrl+z", "ctrl+z", "esc")
	if string(e.Source()) != string(src) {
		t.Fatalf("undo leaves\n%s", e.Source())
	}
	x, y = at(t, h, "Money in")
	tap(h, x, y)
	pick("Get this number from...")
	pick("A file")
	pick("sales.csv")
	x, y = at(t, h, "● All added up")
	tap(h, x+11, y-2)
	at(t, h, "Use $150")
	h.Press("enter")
	pick("Show me")
	h.Press("enter", "esc")
	valid(t, e.Source())
	if s := string(e.Source()); strings.Count(s, "<data ") != 1 || strings.Count(s, "state.sales\"") != 2 {
		t.Fatalf("one file has more than one source:\n%s", s)
	}
	o.Read = func(string) ([]byte, error) { return nil, errors.New("sales.csv is not there") }
	e.opt = o
	h.Press("ctrl+z", "ctrl+z")
	if string(e.Source()) != string(src) {
		t.Fatalf("undo leaves\n%s", e.Source())
	}
}

func TestHeaderKeepsEditedRows(t *testing.T) {
	e, h := host(t, Options{Source: idea2(t, "shop")}, 150, 44)
	x, y := at(t, h, "Cups by hour")
	tap(h, x+4, y+6)
	h.Paste("Time,Cups,Note\n7 am,5,x\n8 am,9,y\n")
	h.Press("8", "enter")
	click(t, h, "Row 1 has the names")
	click(t, h, "Row 1 is data")
	h.Press("enter")
	if e.pasting() || !strings.Contains(string(e.Source()), `{"time":"8 am","cups":8}`) {
		t.Fatalf("The correction did not survive both header changes. Got %s", e.Source())
	}
}
