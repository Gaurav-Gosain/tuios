package app

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/Gaurav-Gosain/tuios/internal/session"
)

func TestQuickLookChecksTheFileBeforeUsingTheLastRun(t *testing.T) {
	for _, changed := range []bool{false, true} {
		m := &OS{Width: 120, Height: 40}
		a := quickLookTarget{name: "a.txt", path: "/a.txt"}
		b := quickLookTarget{name: "b.log", path: "/b.log"}
		q := &m.quickLook
		q.open, q.target = true, a
		q.res = &quickLookResult{target: a, kind: "text", firstLine: 1, size: 3, mtime: 1}
		q.view = quickLookViewRun + "plain"
		m.DaemonClient = &session.TUIClient{}
		m.transfers.call = func(verb string, params map[string]any, _ time.Duration) (json.RawMessage, error) {
			if verb != "file-preview-run" || params["path"] != a.path {
				t.Fatalf("Unexpected preview request. Got %s %v.", verb, params)
			}
			return json.Marshal(session.PreviewRunReply{Previewers: []string{"plain"}, Run: &session.PreviewRun{Name: "plain", Output: "text", Data: []byte("old")}})
		}
		m.applyQuickLookRun(m.quickLookRunRead()().(quickLookRunMsg))
		run := q.quickLookRunShown()
		if run == nil || run.warn || len(q.runKept) != 1 {
			t.Fatal("Quick Look did not keep the original preview.")
		}
		m.quickLookShow(b)
		m.applyQuickLook(quickLookMsg{res: &quickLookResult{target: b, kind: "text"}})
		m.quickLookShow(a)
		current := &quickLookResult{target: a, kind: "text", firstLine: 1, size: 3, mtime: 1, previewers: []string{"plain"}}
		if changed {
			current.mtime++
		}
		m.applyQuickLook(quickLookMsg{res: current})
		cmd := m.quickLookRunRead()
		if changed {
			if cmd == nil || q.quickLookRunShown() != nil {
				t.Fatal("Quick Look showed old output for a changed file.")
			}
			q.quickLookRunEnd()
		} else if cmd != nil || q.quickLookRunShown() != run {
			t.Fatal("Quick Look did not reuse the unchanged file.")
		}
	}
}
