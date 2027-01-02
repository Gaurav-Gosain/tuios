package main

import (
	"strings"
	"testing"

	"github.com/Gaurav-Gosain/tuios/internal/review"
	"tuios.dev/ui/hit"
)

func TestRexPlan(t *testing.T) {
	for _, w := range []int{40, 80, 160} {
		v := testInbox(w, 24)
		d := &rexDocument{Line: 2}
		v.doc = d
		d.loadPlan("# Route\n- [ ] Check tide\n\n| Day | Depth |\n| --- | --- |\n| Fri | 10 |\n\n## Check\n```go\nreturn true\n```")
		d.Notes = []rexComment{{Note: review.Note{Line: 2, Quote: d.lines[1], Text: "Check depth"}, Receipt: "test"}}
		v.draw()
		if !strings.Contains(v.frame.Buf.String(), "Sent") {
			t.Fatal(v.frame.Buf.String())
		}
		v.ackNote("other")
		if d.Notes[0].Read {
			t.Fatal("Wrong receipt")
		}
		v.ackNote("test")
		if !strings.Contains(v.frame.Buf.String(), "Read") {
			t.Fatal("Missing acknowledgment")
		}
		d.loadPlan("# Route\n\n- [ ] Check tide\n## Check")
		if d.Line != 3 {
			t.Fatal("The note did not follow the line")
		}
		d.loadPlan("# Route\n\n- [x] Check depth\n## Check")
		v.draw()
		if !strings.Contains(v.frame.Buf.String(), "Changed") {
			t.Fatal(v.frame.Buf.String())
		}
		v.move("forward", rexCaller{})
		if d.Line != 4 {
			t.Fatal("The next heading is on line 4")
		}
		for _, r := range v.frame.Hits.Regions() {
			if r.Kind == hit.Row && r.ID == 0 && r.Index > len(d.lines) {
				t.Fatal("Invalid source row")
			}
		}
	}
}

func BenchmarkRexPlan(b *testing.B) {
	v := testInbox(80, 24)
	v.doc = &rexDocument{Line: 1}
	v.doc.loadPlan(strings.Repeat("# Route\n- [ ] Check tide\n\n| Day | Depth |\n| --- | --- |\n| Fri | 10 |\n\n## Check\n```go\nreturn true\n```\n", 4))
	for b.Loop() {
		v.move("forward", rexCaller{})
	}
}
