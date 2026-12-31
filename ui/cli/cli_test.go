package cli

import (
	"bufio"
	"bytes"
	"strings"
	"testing"
	"time"

	"tuios.dev/ui"
)

func TestReadTableReadsCSVTSVAndJSON(t *testing.T) {
	cases := []struct {
		name, in string
		head     []string
		rows     int
	}{
		{"csv", "pod,cpu\napi,120\nweb,45\n", []string{"pod", "cpu"}, 2},
		{"tsv", "pod\tcpu\napi\t120\n", []string{"pod", "cpu"}, 1},
		{"json objects", `[{"pod":"api","cpu":120},{"pod":"web","mem":64}]`, []string{"cpu", "pod", "mem"}, 2},
		{"json lists", `[["api",120],["web",45]]`, []string{"", ""}, 2},
	}
	for _, c := range cases {
		head, body, err := readTable([]byte(c.in), "")
		if err != nil {
			t.Fatalf("%s: %v", c.name, err)
		}
		if strings.Join(head, ",") != strings.Join(c.head, ",") || len(body) != c.rows {
			t.Fatalf("%s: head %q and %d rows, want %q and %d", c.name, head, len(body), c.head, c.rows)
		}
	}
	if compareCells("9", "10") >= 0 || compareCells("b", "A") <= 0 {
		t.Fatal("cells do not sort numbers by value and text without case")
	}
}

func TestReadNumbersKeepsLabels(t *testing.T) {
	labels, values := readNumbers(bufio.NewScanner(strings.NewReader("mon 12\ntue 18.5\nnot a number\n")))
	if len(values) != 2 || values[1] != 18.5 || labels[0] != "mon" {
		t.Fatalf("labels %q values %v", labels, values)
	}
	labels, values = readNumbers(bufio.NewScanner(strings.NewReader("1, 2, 3\n4\n")))
	if labels != nil || len(values) != 4 {
		t.Fatalf("labels %q values %v", labels, values)
	}
}

func TestChooseFiltersMarksAndAnswers(t *testing.T) {
	c := &chooser{items: []string{"main", "feature/kit", "fix/table"}, multi: true, chosen: make([]bool, 3)}
	c.refilter()
	f := ui.NewFrame(40, 6, themer("")(nil))
	draw := func() string {
		f.Begin(time.Now())
		c.draw(f)
		f.End()
		return f.Buf.String()
	}
	for _, k := range []string{"k", "i", "t"} {
		c.update(ui.Key(k))
	}
	if got := draw(); !strings.Contains(got, "feature/kit") || strings.Contains(got, "main") || !strings.Contains(got, "1 of 3") {
		t.Fatalf("after typing kit:\n%s", got)
	}
	c.update(ui.Key("tab"))
	if done, stop := c.update(ui.Key("enter")); !done || !stop || !c.chosen[1] || c.chosen[0] {
		t.Fatalf("enter gave done %v stop %v chosen %v", done, stop, c.chosen)
	}
	if done, stop := (&chooser{items: []string{"a"}, chosen: []bool{false}}).update(ui.Key("esc")); done || !stop {
		t.Fatal("esc does not cancel")
	}
}

func TestChartPrintsPlainTextToAFile(t *testing.T) {
	var out, errs bytes.Buffer
	code := Main("kit", []string{"chart", "--kind", "bar", "--height", "3"}, IO{In: strings.NewReader("a 1\nb 2\nc 3\n"), Out: &out, Err: &errs})
	if code != OK || !strings.Contains(out.String(), "a ") || strings.Contains(out.String(), "\x1b") {
		t.Fatalf("status %d, out %q, errors %q", code, out.String(), errs.String())
	}
	if code := Main("kit", []string{"nope"}, IO{Out: &out, Err: &errs}); code != Usage {
		t.Fatalf("an unknown command gave status %d", code)
	}
}

func TestChartRejectsPartialInput(t *testing.T) {
	var out, errs bytes.Buffer
	data := "1\n2\n" + strings.Repeat("3 ", bufio.MaxScanTokenSize) + "\n4\n"
	code := Main("kit", []string{"chart"}, IO{In: strings.NewReader(data), Out: &out, Err: &errs})
	if code != Usage || out.Len() > 0 || errs.Len() == 0 {
		t.Fatalf("status %d, output %q, error %q", code, out.String(), errs.String())
	}
}
