package agentchart

import (
	"encoding/json"
	"fmt"
	"math"
	"os"
	"strings"
	"testing"
	"unicode"
	"unicode/utf8"
)

type realCall struct {
	Name   string          `json:"name"`
	Input  json.RawMessage `json:"input"`
	Result string          `json:"result"`
}

func realCalls(t testing.TB) map[string]realCall {
	t.Helper()
	b, err := os.ReadFile("testdata/calls.json")
	if err != nil {
		t.Fatal(err)
	}
	var list []realCall
	if err := json.Unmarshal(b, &list); err != nil {
		t.Fatal(err)
	}
	out := map[string]realCall{}
	for _, c := range list {
		out[c.Name] = c
	}
	return out
}

func show(c *Chart) string {
	if c == nil {
		return "none"
	}
	return c.Form + " " + c.Table()
}

// TestRealCalls reads calls that Claude Code made, one of each form, and the
// same calls without their data.
func TestRealCalls(t *testing.T) {
	calls := realCalls(t)
	for name, want := range map[string]struct {
		form            string
		x, series, mark int
		cell            string
	}{
		"folders":               {Bars, 20, 1, 0, "media library\t280\n"},
		"ci-compare":            {Bars, 4, 2, 0, "End-to-end without the one hung test\t17.33\t9.25"},
		"commits-line":          {Line, 8, 3, 1, "2026-12-22\t142\t37\t28\n"},
		"commits-columns":       {Columns, 8, 3, 0, "2026-12-18\t33\t69\t17\n"},
		"commits-sparks":        {Sparks, 8, 5, 0, "name\tfix\tfeat\ttest\tperf\tother\n"},
		"ci-bars":               {Bars, 9, 1, 0, "End-to-end\t73.2\n"},
		"commits-share":         {Share, 5, 1, 0, "fix\t442\nfeat\t238\n"},
		"ci-compare-no-data":    {Bars, 8, 1, 0, "CI, wait trial\t11\n"},
		"commits-line-no-data":  {Summary, 3, 3, 0, "\t33\t61\t142"},
		"commits-share-no-data": {Share, 5, 1, 0, "perf\t56"},
	} {
		c := calls[name]
		ask, drew := FromCall(c.Input, nil), FromResult(c.Result, nil)
		if (ask == nil) != strings.HasSuffix(name, "-no-data") {
			t.Errorf("%s: the call gave %s", name, show(ask))
		}
		if drew == nil {
			t.Fatalf("%s: the result cannot be read", name)
		}
		got := Pick(ask, drew)
		if got.Form != want.form || len(got.X) != want.x || len(got.Series) != want.series || len(got.Marks) != want.mark || got.Skipped > 0 || len(got.Notes) > 0 {
			t.Errorf("%s: form %s, %d x, %d series, %d marks, %d skipped, notes %q", name, got.Form, len(got.X), len(got.Series), len(got.Marks), got.Skipped, got.Notes)
		}
		if !strings.Contains(got.Table(), want.cell) {
			t.Errorf("%s: no %q in\n%s", name, want.cell, got.Table())
		}
	}
	if Pick(FromCall(calls["ci-bars"].Input, nil), nil) != nil {
		t.Error("a call that the tool refused gives a chart")
	}
}

// TestCallsThatCannotBeRead holds calls that leave a choice open, or are
// broken. None gives a chart.
func TestCallsThatCannotBeRead(t *testing.T) {
	for name, in := range map[string]string{
		"not JSON":            `{"data":`,
		"no data":             `{"x":"a","y":["b"]}`,
		"null data":           `{"data":null,"x":"a","y":["b"]}`,
		"an id":               `{"data":"toolu_01","x":"a","y":["b"]}`,
		"an object":           `{"data":{"a":1},"x":"a","y":["b"]}`,
		"a list of numbers":   `{"data":[1,2],"x":"a","y":["b"]}`,
		"an empty list":       `{"data":[],"x":"a","y":["b"]}`,
		"a header alone":      `{"data":"a,b","x":"a","y":["b"]}`,
		"a wrong column":      `{"data":"a,b\nx,1","x":"a","y":["c"]}`,
		"one column twice":    `{"data":"a,b,b\nx,1,2","x":"a","y":["b"]}`,
		"x and y the same":    `{"data":"a,b\nx,1","x":"b","y":["b"]}`,
		"a long row":          `{"data":"a,b\nx,1,234","x":"a","y":["b"]}`,
		"two rows for a name": `{"data":"a,b\nx,1\nx,2","x":"a","y":["b"]}`,
		"no number at all":    `{"data":"a,b\nx,one","x":"a","y":["b"]}`,
		"two names, no x":     `{"data":"a,b,c\nx,y,1"}`,
		"an unknown form":     `{"data":"a,b\nx,1","x":"a","y":["b"],"form":"pie"}`,
		"a share below zero":  `{"data":"a,b\nx,1\ny,-1","x":"a","y":["b"],"form":"share"}`,
		"a share of nothing":  `{"data":"a,b\nx,0","x":"a","y":["b"],"form":"share"}`,
		"y is no list":        `{"data":"a,b\nx,1","x":"a","y":"b"}`,
		"a broken pipe table": `{"data":"| a | b |\n|---|---|\n| x |","x":"a","y":["b"]}`,
		"too many rows":       `{"data":"a,b` + strings.Repeat(`\na,1`, MaxPoints+1) + `","x":"a","y":["b"],"combine":"sum"}`,
		"too many bytes":      `{"data":"a,b\nx,` + strings.Repeat("1", 2*MaxBytes) + `","x":"a","y":["b"]}`,
	} {
		if c := FromCall([]byte(in), nil); c != nil {
			t.Errorf("%s: gave %s", name, show(c))
		}
	}
	for name, in := range map[string]string{
		"other text":       "ok",
		"a refusal":        "Not drawn. The columns are: a, b.",
		"no rows":          `bar chart "x" · from CSV`,
		"mixed units":      "bar chart · from CSV\n- a: 2min\n- b: 7ms",
		"no value":         "bar chart · from CSV\n- a: many",
		"no colon":         "bar chart · from CSV\n- a",
		"half a summary":   "line chart · from CSV\n- a: max 3 · last 1",
		"an unended title": `bar chart "x · from CSV`,
	} {
		if c := FromResult(in, nil); c != nil {
			t.Errorf("%s: gave %s", name, show(c))
		}
	}
}

// TestReadsEveryTable reads one table in each shape the tool takes.
func TestReadsEveryTable(t *testing.T) {
	for name, data := range map[string]string{
		"records":      `[{"k":"a","n":1},{"k":"b","n":"2.50"}]`,
		"JSON as text": `"[{\"k\":\"a\",\"n\":1},{\"k\":\"b\",\"n\":2.5}]"`,
		"CSV":          `"k,n\na,1\nb,2.5"`,
		"CSV, CRLF":    `"k,n\r\na,1\r\nb,2.5\r\n"`,
		"semicolons":   `"k;n\na;1\nb;2.5"`,
		"TSV":          `"k\tn\na\t1\nb\t2.5"`,
		"Markdown":     `"| k | n |\n| :-- | --: |\n| a | 1 |\n| b | 2.5 |"`,
		"SQL":          `" k | n \n---+---\n a | 1 \n b | 2.5"`,
	} {
		for _, cols := range []string{"", `,"x":"k","y":["n"]`, `,"x":"k"`, `,"y":["n"]`} {
			got := show(FromCall([]byte(`{"data":`+data+cols+`}`), nil))
			if got != "bars name\tn\na\t1\nb\t2.5" {
				t.Errorf("%s with %q: got %q", name, cols, got)
			}
		}
	}
}

// TestNumbers says which cells are numbers.
func TestNumbers(t *testing.T) {
	for in, want := range map[string]string{
		"12": "12", "-1.5": "-1.5", "−3": "-3", "+4": "4", " 7 ": "7", ".5": "0.5", "1,234.5": "1234.5", "3e4": "30000", "1e-3": "0.001",
		"$12,400": "12400 $", "-$5": "-5 $", "$-5": "-5 $", "12%": "12 %", "3.4 ms": "3.4 ms", "9GB": "9 GB", "5 µs": "5 µs",
		"": "no", "-": "no", ".": "no", "n/a": "no", "NaN": "no", "Inf": "no", "1.000,50": "no", "1,23": "no", "12,3456": "no", ",5": "no", "1.2.3": "no",
		"2026-12-16": "no", "0x10": "no", "1_000": "no", "1 2": "no", "$5 USD": "no", "1e999": "no", "12 per day": "no", "٣": "no", "true": "no",
	} {
		got := "no"
		if v, unit, ok := number(in); ok {
			got = strings.TrimSpace(fmt.Sprint(v, " ", unit))
		}
		if got != want {
			t.Errorf("number(%q) = %s, want %s", in, got, want)
		}
	}
}

// TestCountsWhatItLeavesOut checks that a cell with no number, a cell with
// another unit and a bar past the limit are counted.
func TestCountsWhatItLeavesOut(t *testing.T) {
	c := FromCall([]byte(`{"data":"k,n\na,1ms\nb,2s\nc,n/a\nd,\ne,5\nf,3ms","x":"k","y":["n"]}`), nil)
	if c == nil || c.Unit != "ms" || c.Skipped != 3 || len(c.X) != 6 {
		t.Fatalf("got %+v", c)
	}
	var b strings.Builder
	for i := range 60 {
		fmt.Fprintf(&b, `\nn%d,%d`, i, i)
	}
	c = FromCall([]byte(`{"data":"k,n`+b.String()+`","x":"k","y":["n"]}`), nil)
	if len(c.X) != 60 {
		t.Fatalf("got %d bars", len(c.X))
	}
	if g, more := c.Draw(100, 20, false); !more || strings.Contains(g.String(), "n20") {
		t.Fatalf("a chart of 60 bars in 20 rows leaves out nothing: %v", more)
	}
	for _, form := range []string{Bars, Share} {
		if c = FromCall([]byte(`{"data":"k,n`+b.String()+`","x":"k","y":["n"],"top":3,"form":"`+form+`"}`), nil); c != nil {
			t.Fatalf("a call for the largest three gives all of them: %s", show(c))
		}
	}
	c = FromCall([]byte(`{"data":"k,n\n2026-01-01,0\n2026-01-02,10","x":"k","y":["n"],"form":"line","log":true}`), nil)
	if c.Skipped != 1 || c.Series[0].Values[0] != nil {
		t.Fatalf("a zero on a log scale is drawn: %s", show(c))
	}
}

// TestTimes checks the order and the names of times.
func TestTimes(t *testing.T) {
	for data, want := range map[string]string{
		`2026-01-03,3\n2026-01-01,1`:                          "Jan 1,Jan 3",
		`2026-01-01,1\n2026-02-01,1`:                          "Jan 1,Feb 1",
		`2025,1\n2026,1`:                                      "2025-01-01,2026-01-01",
		`2026-01-01T10:00:00Z,1\n2026-01-01T11:30:00+01:00,1`: "10:00,10:30",
		`1767225600,1\n1767225601,1`:                          "00:00:00,00:00:01",
		`2025-12-31,1\n2026-01-02,1`:                          "Dec 31,Jan 2",
		`2026-01-01 23:00,1\n2026-01-02 01:00,1`:              "23:00,01:00",
	} {
		c := FromCall([]byte(`{"data":"t,n\n`+data+`","x":"t","y":["n"],"form":"line"}`), nil)
		if c == nil || strings.Join(c.X, ",") != want {
			t.Errorf("%s: got %q\n%s", data, c.X, show(c))
		}
	}
	c := FromCall([]byte(`{"data":"t,n\nweek 1,1\nweek 2,2","x":"t","y":["n"],"form":"line"}`), nil)
	if c.At != nil || len(c.Notes) != 1 {
		t.Fatalf("times that cannot be read are not said: %+v", c)
	}
	if got := Pick(c, FromResult("bar chart · n · from CSV\n- week 1: 1\n- week 2: 2", nil)); got.Form != Bars || len(got.Notes) != 0 || len(got.X) != 2 || *got.Series[0].Values[1] != 2 {
		t.Fatalf("names that the tool drew as bars: %+v", got)
	}
}

// TestHostileText checks that no name can carry a control character, a change
// of direction, a second line or a secret past the caller's cleaner.
func TestHostileText(t *testing.T) {
	bad := "a\xe2\x80\xaeb\a\x1b[31mred\xe2\x81\xa6\nnext\xe2\x80\x8b" + strings.Repeat("\xcc\x81", 50) + strings.Repeat("w", 500)
	quoted, err := json.Marshal(bad)
	if err != nil {
		t.Fatal(err)
	}
	in := fmt.Sprintf(`{"data":[{"k":%s,"n":1}],"x":"k","y":["n"],"title":%s,"unit":%s}`, quoted, quoted, quoted)
	clean := func(s string) string { return strings.ReplaceAll(s, "next", "[redacted]") }
	c := FromCall([]byte(in), clean)
	if c == nil {
		t.Fatal("no chart")
	}
	line := strings.ReplaceAll(bad, "\n", " ")
	drew := FromResult("bar chart \""+line+"\" · from CSV\n- "+line+": 1", clean)
	if drew == nil {
		t.Fatal("no chart from the result")
	}
	for _, s := range []string{c.Title, c.Unit, c.X[0], drew.Title, drew.X[0]} {
		if !utf8.ValidString(s) || utf8.RuneCountInString(s) > nameMax+1 || strings.Contains(s, "next") {
			t.Errorf("not cleaned: %q", s)
		}
		for _, r := range s {
			if unicode.IsControl(r) || unicode.Is(unicode.Cf, r) {
				t.Errorf("%q holds %U", s, r)
			}
		}
	}
	if IsCall("Bash") || IsCall("easel__chart") || !IsCall("mcp__easel__chart") || !IsCall("mcp__plugin_easel_easel__chart") {
		t.Error("IsCall")
	}
}

// FuzzCharts reads any call and any result. What comes back holds only
// numbers, has the same count of values in each series, and can be sent.
func FuzzCharts(f *testing.F) {
	for _, c := range realCalls(f) {
		f.Add([]byte(c.Input), c.Result)
	}
	f.Add([]byte(`{"data":"t;n\n1;2","form":"columns","top":-1,"combine":"mean"}`), "share bar · from x\n- a: 0")
	f.Fuzz(func(t *testing.T, in []byte, text string) {
		ask, drew := FromCall(in, nil), FromResult(text, nil)
		for _, c := range []*Chart{ask, drew, Pick(ask, drew)} {
			if c == nil {
				continue
			}
			if len(c.X) == 0 || len(c.Series) == 0 || c.At != nil && len(c.At) != len(c.X) || len(c.X)*len(c.Series) > 2*MaxPoints {
				t.Fatalf("a chart of %d by %d with %d times", len(c.X), len(c.Series), len(c.At))
			}
			for _, s := range c.Series {
				if len(s.Values) != len(c.X) {
					t.Fatal("a series has another count of values")
				}
				for _, v := range s.Values {
					if v != nil && (math.IsNaN(*v) || math.IsInf(*v, 0)) {
						t.Fatal("a value is no number")
					}
				}
			}
			if _, err := json.Marshal(c); err != nil {
				t.Fatal(err)
			}
			if !c.OK() {
				t.Fatalf("a chart that is not whole: %+v", c)
			}
			c.Table()
			for _, w := range [...]int{0, 9, 56, 120} {
				if g, _ := c.Draw(w, 20, w == 9); len(g.Cells) != g.W*g.H || g.H == 0 {
					t.Fatalf("a grid of %d by %d with %d cells", g.W, g.H, len(g.Cells))
				}
			}
		}
	})
}

// TestAForeignChartIsChecked holds charts that another machine could send and
// that would not draw.
func TestAForeignChartIsChecked(t *testing.T) {
	for name, in := range map[string]string{
		"nothing":             `{}`,
		"no values":           `{"form":"line","x":["a"],"series":[{"values":[null]}]}`,
		"a short series":      `{"form":"line","x":["a","b"],"series":[{"values":[1]}]}`,
		"a mark, no time":     `{"form":"line","x":["a"],"series":[{"values":[1]}],"marks":[{"at":1}]}`,
		"a mark outside":      `{"form":"line","x":["a"],"at":[5],"series":[{"values":[1]}],"marks":[{"at":1}]}`,
		"times back":          `{"form":"line","x":["a","b"],"at":[5,1],"series":[{"values":[1,2]}]}`,
		"a time past the end": `{"form":"line","x":["a","b"],"at":[1,9000000000000000000],"series":[{"values":[1,2]}]}`,
		"zero on a log":       `{"form":"line","log":true,"x":["a"],"series":[{"values":[0]}]}`,
		"a share below zero":  `{"form":"share","x":["a","b"],"series":[{"values":[3,-1]}]}`,
	} {
		var c Chart
		if err := json.Unmarshal([]byte(in), &c); err != nil {
			t.Fatal(err)
		}
		if c.OK() {
			t.Errorf("%s passes", name)
		}
	}
}

// TestAChartOverTimeKeepsItsLogScale: a call that names no form and has times
// on x becomes a line, and keeps the log scale it asks for. Bars have none.
func TestAChartOverTimeKeepsItsLogScale(t *testing.T) {
	for x, want := range map[string]struct {
		form string
		log  bool
	}{
		"2026-12-01,1\\n2026-12-02,1000\\n2026-12-03,20": {Line, true},
		"left,1\\nright,1000":                            {Bars, false},
	} {
		c := FromCall([]byte(`{"data":"when,n\n`+x+`","x":"when","y":["n"],"log":true}`), nil)
		if c == nil || c.Form != want.form || c.Log != want.log {
			t.Errorf("%s: %+v", x, c)
		}
	}
}
