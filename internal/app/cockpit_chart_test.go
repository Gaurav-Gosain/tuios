package app

import (
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"testing"

	"github.com/Gaurav-Gosain/tuios/internal/agentchart"
	"github.com/Gaurav-Gosain/tuios/internal/chromekit"
)

func chartTestCalls(t testing.TB) (names []string, charts map[string]*agentchart.Chart) {
	t.Helper()
	b, err := os.ReadFile("../agentchart/testdata/calls.json")
	if err != nil {
		t.Fatal(err)
	}
	var list []struct {
		Name   string          `json:"name"`
		Input  json.RawMessage `json:"input"`
		Result string          `json:"result"`
	}
	if err := json.Unmarshal(b, &list); err != nil {
		t.Fatal(err)
	}
	charts = map[string]*agentchart.Chart{}
	for _, c := range list {
		names = append(names, c.Name)
		charts[c.Name] = agentchart.Pick(agentchart.FromCall(c.Input, nil), agentchart.FromResult(c.Result, nil))
	}
	var days strings.Builder
	for i := range 300 {
		fmt.Fprintf(&days, "\\n%d,%d", 1767225600+86400*i, i%37)
	}
	for name, in := range map[string]string{
		"negative":     `{"data":"k,n\nfirst,-5\nsecond,10\nthird,0\nfourth,","x":"k","y":["n"],"unit":"$"}`,
		"one point":    `{"data":"t,n\n2026-01-01,5","x":"t","y":["n"],"form":"line"}`,
		"flat":         `{"data":"t,n\n2026-01-01,0\n2026-01-02,0","x":"t","y":["n"],"form":"columns"}`,
		"gaps":         `{"data":"t,a,b\n2026-01-01,5,\n2026-01-02,,900\n2026-01-09,7,1000\n2026-01-10,x,1100","x":"t","y":["a","b"],"form":"line"}`,
		"apart":        `{"data":"t,a,b\n2026-01-01,5,2\n2026-01-02,3,900\n2026-01-09,7,1000","x":"t","y":["a","b"],"form":"columns"}`,
		"days":         `{"data":"t,n` + days.String() + `","x":"t","y":["n"],"form":"columns"}`,
		"spark days":   `{"data":"t,n` + days.String() + `","x":"t","y":["n"],"form":"sparks"}`,
		"log":          `{"data":"t,n\n2026-01-01,1\n2026-01-02,1000\n2026-01-03,50","x":"t","y":["n"],"form":"line","log":true,"marks":[{"at":"2026-01-02","label":"deploy"},{"at":"2026-01-03"}]}`,
		"minus months": `{"data":"t,n\n2026-01-01,-4\n2026-02-01,9","x":"t","y":["n"],"form":"columns"}`,
		"wide names":   `{"data":"k,n\n漢字漢字漢字漢字漢字漢字漢字漢字漢字漢字漢字漢字,3\né👩‍👩‍👧,4","x":"k","y":["n"],"form":"share"}`,
	} {
		in = strings.ReplaceAll(in, "\\\\n", "\\n")
		names = append(names, name)
		charts[name] = agentchart.FromCall([]byte(in), nil)
	}
	return names, charts
}

func chartTestText(ls []ckLine) string {
	var b strings.Builder
	for _, ln := range ls {
		b.WriteString(strings.Repeat(" ", ln.indent))
		for _, s := range ln.segs {
			b.WriteString(s.t)
		}
		for _, s := range ln.right {
			b.WriteString("  ")
			b.WriteString(strings.TrimSpace(s.t))
		}
		b.WriteByte('\n')
	}
	return b.String()
}

// TestChartsFitAndKeepTheirWords draws each form at each width, with symbols
// and in ASCII. No line is wider than the view, no line has a ground but the
// marks, and each name and value is there as text.
func TestChartsFitAndKeepTheirWords(t *testing.T) {
	m, _ := benchDiffThreadT(t)
	names, charts := chartTestCalls(t)
	for _, name := range names {
		t.Run(name, func(t *testing.T) {
			c := charts[name]
			if c == nil {
				t.Fatalf("%s: no chart", name)
			}
			for _, ascii := range []bool{false, true} {
				l := m.cockpitLook()
				l.ascii = ascii
				for width := 4; width <= 210; width++ {
					ls := ckChartLines(l, c, "e/0", width, false)
					text := chartTestText(ls)
					if ascii == (width == 56 || width == 96) && (width == 56 || width == 96 || width == 196) && os.Getenv("TUIOS_CHART_DUMP") != "" {
						t.Logf("%s %d\n%s", name, width, text)
					}
					ink := false
					for i, ln := range ls {
						if w := ln.indent + ckWidth(ln.segs...); w > max(width, 12) {
							t.Fatalf("%s at %d: line %d is %d wide\n%s", name, width, i, w, text)
						}
						if ln.bg != nil || ln.bar != "" {
							t.Fatalf("%s at %d: line %d has a ground", name, width, i)
						}
						for _, s := range ln.segs {
							ink = ink || s.fg != nil && strings.TrimSpace(s.t) != ""
							if ascii && name != "wide names" && strings.IndexFunc(s.t, func(r rune) bool { return r > 0x7e }) >= 0 {
								t.Fatalf("%s at %d: %q in ASCII", name, width, s.t)
							}
						}
					}
					if !ink {
						t.Fatalf("%s at %d draws nothing", name, width)
					}
					if width < 56 {
						continue
					}
					flat := strings.Join(strings.Fields(text), " ")
					for word := range strings.SplitSeq(map[string]string{
						"ci-compare":           "Whole push, wait|before|trial|19.93 min|9.25 min|End-to-end without the one hung test",
						"commits-line":         "142 fixes|last 61|max 142|feat|Dec 16|Dec 23",
						"commits-columns":      "last 61|min 33|max 142|last 14|Dec 16|Dec 23|207|81",
						"commits-sparks":       "other|perf|last 19|max 165",
						"ci-bars":              "SDKs and mixed|73.2 min|3.2 min",
						"commits-share":        "560 39.1%|56 3.9%|perf",
						"commits-line-no-data": "min|last|max|33|61|142|The call has no points.",
						"negative":             "-$5|$10|no value",
						"gaps":                 "1 cell is not a number|own scale",
						"log":                  "Jan 2|deploy|1,000|logarithmic",
						"apart":                "own scale",
					}[name], "|") {
						if !strings.Contains(flat, word) {
							t.Fatalf("%s at %d: no %q\n%s", name, width, word, text)
						}
					}
				}
			}
		})
	}
}

// TestColumnsThatAddUpStand checks a stack: each column has its total above
// it, and its parts from the first series up, each as high as its share.
func TestColumnsThatAddUpStand(t *testing.T) {
	c := agentchart.FromCall([]byte(`{"data":"d,kind,n\n2026-01-01,a,60\n2026-01-01,b,40\n2026-01-02,a,10\n2026-01-02,b,90","x":"d","y":["n"],"by":["kind"],"combine":"sum","form":"columns"}`), nil)
	if c == nil || !c.Stacked {
		t.Fatalf("the call gives no stack: %+v", c)
	}
	g, _ := c.Draw(60, 20, true)
	parts := map[string]int{}
	for y := range g.H {
		if f := strings.Fields(strings.Split(g.String(), "\n")[y]); len(f) == 2 && strings.Trim(f[0]+f[1], "*+") == "" {
			parts[f[0][:1]+f[1][:1]]++
		} else if len(f) == 2 && f[0] == "100" && f[1] == "100" {
			parts["total"]++
		}
	}
	if parts["total"] != 1 || parts["**"] != 1 || parts["*+"] != 7 || parts["++"] != 5 {
		t.Fatalf("rows of each kind: %v\n%s", parts, g)
	}
}

// TestLineHasItsDatesAndEvents checks that a line chart with room names each
// day, and draws an event as a line at its day with the text under the date.
func TestLineHasItsDatesAndEvents(t *testing.T) {
	_, charts := chartTestCalls(t)
	for w := 60; w <= 200; w++ {
		for _, ascii := range []bool{false, true} {
			g, _ := charts["commits-line"].Draw(w, 20, ascii)
			rows := strings.Split(g.String(), "\n")
			event, peak := -1, ""
			for _, row := range rows[2:13] {
				curve := string([]rune(row)[8:])
				if at := strings.IndexAny(curve, "│|"); at >= 0 {
					event = len([]rune(curve[:at]))
				}
				if peak == "" && strings.Trim(curve, " │|") != "" {
					peak = curve
				}
			}
			if on := []rune(peak); event < 0 || strings.ContainsRune(" │|", on[event]) {
				t.Fatalf("at %d the event at %d is not under the peak\n%s", w, event+8, g)
			}
		}
	}
	g, _ := charts["commits-line"].Draw(120, 20, false)
	rows := strings.Split(g.String(), "\n")
	bars, dates, label := map[int]int{}, -1, -1
	for y, row := range rows {
		cells := []rune(row)
		for x := 10; x < len(cells); x++ {
			if cells[x] == '│' {
				bars[x]++
			}
		}
		if strings.Contains(row, "Dec 16") {
			dates = y
			for day := 16; day <= 23; day++ {
				if !strings.Contains(row, fmt.Sprintf("Dec %d", day)) {
					t.Errorf("no Dec %d in %q", day, row)
				}
			}
		}
		if at := strings.Index(row, "142 fixes"); at >= 0 {
			label = at
			if y != dates+1 {
				t.Errorf("the event is in row %d and the dates in row %d", y, dates)
			}
		}
	}
	if len(bars) != 1 {
		t.Fatalf("event lines at %v\n%s", bars, g)
	}
	for x := range bars {
		if day := strings.Index(rows[dates], "Dec 22"); x < day || x > day+6 || x < label || x > label+9 {
			t.Fatalf("the event line is at %d, its date at %d, its text at %d\n%s", x, day, label, g)
		}
	}
}

// TestLinesDifferWithoutColor draws a line chart for a terminal with 16 colors
// or none. Each line has its own mark there, and its name has the same mark.
func TestLinesDifferWithoutColor(t *testing.T) {
	m, _ := benchDiffThreadT(t)
	_, charts := chartTestCalls(t)
	l := m.cockpitLook()
	l.pal.Depth = chromekit.Depth16
	text := chartTestText(ckChartLines(l, charts["commits-line"], "e/0", 120, false))
	for _, word := range []string{"* fix", "+ feat", "o test", "***", "+++", "ooo"} {
		if !strings.Contains(text, word) {
			t.Fatalf("no %q in\n%s", word, text)
		}
	}
}

// TestChartCopiesItsTable copies a chart from the thread, as code and as
// Markdown. Both give the table that the agent sent, not the drawing.
func TestChartCopiesItsTable(t *testing.T) {
	m, th := benchDiffThreadT(t)
	_, charts := chartTestCalls(t)
	c := charts["ci-bars"]
	th.entries = []threadEntry{{ID: "c1", Role: "assistant", Kind: "tool_call", Tool: "mcp__easel__chart", ToolID: "u1", Status: "ok", Chart: c}, {ID: "r1", Role: "tool", Kind: "tool_result", ToolID: "u1", Status: "ok", Chart: c}}
	th.gen++
	m.renderInbox()
	got, key := m.cockpitCodeLowest(false)
	if key == "" || got.code[key].text != c.Table() {
		t.Fatalf("the chart on screen has no table to copy: key %q\n%s", key, chartTestText(th.lines))
	}
	if !m.CockpitCopyStart() {
		t.Fatal("copy mode does not start")
	}
	want := "```\n" + c.Table() + "\n```"
	if md := m.CockpitCopyMarkdown(0, 1<<10); md != want {
		t.Fatalf("Markdown is\n%s\nwant\n%s", md, want)
	}
	if !strings.Contains(c.Table(), "End-to-end\t73.2") {
		t.Fatalf("the table is\n%s", c.Table())
	}
}

// BenchmarkChartLines draws the widest real chart once, as a card that the
// thread does not have yet.
func BenchmarkChartLines(b *testing.B) {
	m, _ := benchDiffThreadT(b)
	_, charts := chartTestCalls(b)
	l := m.cockpitLook()
	for b.Loop() {
		ckChartLines(l, charts["commits-line"], "e/0", 200, false)
	}
}
