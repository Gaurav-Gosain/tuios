package app

import (
	"encoding/json"
	"testing"
	"time"
)

func TestQuickLookPathUsesTheRequestedSourceLine(t *testing.T) {
	for _, name := range []string{"notes.md", "rows.csv", "rows.tsv", "options.json"} {
		m := &OS{}
		m.transfers.call = func(verb string, p map[string]any, _ time.Duration) (json.RawMessage, error) {
			if verb != "file-preview" || p["format"] == true {
				t.Fatalf("An addressed line requested formatted text for %s.", name)
			}
			text := "first\nsecond\nthird\n"
			switch name {
			case "rows.csv":
				text = "A,B\n1,2\n3,4\n"
			case "rows.tsv":
				text = "A\tB\n1\t2\n3\t4\n"
			case "options.json":
				text = "[\n1,2,\n3]\n"
			}
			return json.Marshal(map[string]any{"kind": "text", "text": text, "previewers": []string{"other"}})
		}
		cmd := m.OpenQuickLookPathOn("build", "/proj/"+name, 2, false)
		m.applyQuickLook(cmd().(quickLookMsg))
		ql := &m.quickLook
		if ql.res.kind != "text" || ql.quickLookOffMain() || ql.scroll != 1 || ql.cur.line != 1 {
			t.Fatalf("Quick Look missed line two in %s.", name)
		}
		m.QuickLookParent()
		if ql.target.source || ql.wantLine != 0 {
			t.Fatal("The parent inherited a source location.")
		}
	}
	for _, line := range []int{0, 2} {
		m := &OS{}
		m.OpenQuickLookPath("notes.md", line, false)
		raw, _ := json.Marshal(map[string]any{"kind": "text", "text": "# notes\ncontent\n"})
		result := quickLookDecode(m.quickLook.target, raw, nil, false)
		m.applyQuickLook(quickLookMsg{res: result})
		if line == 0 && result.kind != "markdown" || line == 2 && (result.kind != "text" || m.quickLook.cur.line != 1) {
			t.Fatalf("The local preview has the wrong view for line %d.", line)
		}
	}
}
