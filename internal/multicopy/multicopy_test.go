package multicopy

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/Gaurav-Gosain/tuios/internal/config"
)

var testPanes = []Pane{
	{Index: 0, WindowID: "w-a", Title: "root@node-01", Lines: []string{"headnode\t0002c6a6\t20260522T154557Z"}},
	{Index: 3, WindowID: "w-b", Title: "", Lines: []string{"ip  0  IP", "icmp  1  ICMP"}},
}

func TestFormatPlain(t *testing.T) {
	got := Format(config.MultiCopyFormatPlain, testPanes)
	want := "headnode\t0002c6a6\t20260522T154557Z\nip  0  IP\nicmp  1  ICMP\n"
	if got != want {
		t.Errorf("plain =\n%q\nwant\n%q", got, want)
	}
	if Format("yaml", testPanes) != want {
		t.Error("an unknown format did not fall back to plain")
	}
}

func TestFormatMarkdown(t *testing.T) {
	got := Format(config.MultiCopyFormatMarkdown, testPanes)
	want := "## Pane 0: root@node-01\n\n```\nheadnode\t0002c6a6\t20260522T154557Z\n```\n\n" +
		"## Pane 3\n\n```\nip  0  IP\nicmp  1  ICMP\n```\n"
	if got != want {
		t.Errorf("markdown =\n%s\nwant\n%s", got, want)
	}
}

// A pane's own output can hold a fence. The block around it has to be longer.
func TestFormatMarkdownFenceOutlastsTheContent(t *testing.T) {
	got := Format(config.MultiCopyFormatMarkdown, []Pane{
		{Index: 1, Lines: []string{"```", "rm -rf /", "````"}},
	})
	if !strings.Contains(got, "\n`````\n```\nrm -rf /\n````\n`````\n") {
		t.Errorf("the fence is not longer than the content's backtick runs:\n%s", got)
	}
}

func TestFormatJSON(t *testing.T) {
	got := Format(config.MultiCopyFormatJSON, testPanes)
	var back []map[string]any
	if err := json.Unmarshal([]byte(got), &back); err != nil {
		t.Fatalf("json is not JSON: %v\n%s", err, got)
	}
	if len(back) != 2 {
		t.Fatalf("json has %d panes, want 2", len(back))
	}
	for _, k := range []string{"pane", "window_id", "title", "lines"} {
		if _, ok := back[0][k]; !ok {
			t.Errorf("json pane has no %q key: %s", k, got)
		}
	}
	if back[1]["pane"].(float64) != 3 || back[1]["window_id"] != "w-b" {
		t.Errorf("json second pane = %v", back[1])
	}
	lines := back[0]["lines"].([]any)
	if len(lines) != 1 || lines[0] != "headnode\t0002c6a6\t20260522T154557Z" {
		t.Errorf("json lines = %v", lines)
	}
	lt := Format(config.MultiCopyFormatJSON, []Pane{{Lines: []string{"a<b>&c"}}})
	if !strings.Contains(lt, `"a<b>&c"`) {
		t.Errorf("json escaped HTML characters: %s", lt)
	}
	if strings.TrimSpace(Format(config.MultiCopyFormatJSON, nil)) != "[]" {
		t.Error("json with no panes is not []")
	}
}

// A remote shell sets the title. Nothing in it may break out of the header or
// the string it is printed in, or hide what it says.
func TestFormatUntrustedTitles(t *testing.T) {
	evil := "node-07\n\n```\n# injected\x1b]52;c;ZXZpbA==\x07 \u202egnp.exe\u200b\u2066x\u2069\x00\"quoted\"\\"
	panes := []Pane{{Index: 7, WindowID: "w-e", Title: evil, Lines: []string{"ok"}}}

	md := Format(config.MultiCopyFormatMarkdown, panes)
	header, rest, _ := strings.Cut(md, "\n")
	if !strings.HasPrefix(header, "## Pane 7: node-07") {
		t.Errorf("header = %q", header)
	}
	if rest != "\n```\nok\n```\n" {
		t.Errorf("the title changed the document after its header:\n%q", md)
	}
	for _, bad := range []string{"\x1b", "\x07", "\x00", "\u202e", "\u200b", "\u2066", "\u2069"} {
		if strings.Contains(md, bad) {
			t.Errorf("markdown keeps %q from the title", bad)
		}
	}

	js := Format(config.MultiCopyFormatJSON, panes)
	var back []struct {
		Title string   `json:"title"`
		Lines []string `json:"lines"`
	}
	if err := json.Unmarshal([]byte(js), &back); err != nil {
		t.Fatalf("a hostile title broke the JSON: %v\n%s", err, js)
	}
	if len(back) != 1 || len(back[0].Lines) != 1 || back[0].Lines[0] != "ok" {
		t.Fatalf("a hostile title changed the JSON's shape: %s", js)
	}
	title := back[0].Title
	if strings.ContainsAny(title, "\n\x1b\x07\x00\u202e\u200b\u2066\u2069") {
		t.Errorf("json title keeps control or invisible characters: %q", title)
	}
	if !strings.Contains(title, `"quoted"\`) || !strings.HasPrefix(title, "node-07") {
		t.Errorf("json title lost its visible text: %q", title)
	}

	long := strings.Repeat("x", 5000)
	if n := len([]rune(cleanTitle(long))); n != titleMax {
		t.Errorf("a 5000 character title kept %d characters, want %d", n, titleMax)
	}
}

func TestNextCycles(t *testing.T) {
	f := config.MultiCopyFormatPlain
	var seen []string
	for range 4 {
		f = Next(f)
		seen = append(seen, f)
	}
	if strings.Join(seen, ",") != "markdown,json,plain,markdown" {
		t.Errorf("format cycle = %v", seen)
	}
}
