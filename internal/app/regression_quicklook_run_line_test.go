package app

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/Gaurav-Gosain/tuios/internal/session"
)

func TestQuickLookPreviewerUsesTheCurrentTopLine(t *testing.T) {
	m := &OS{Width: 120, Height: 40, DaemonClient: &session.TUIClient{}}
	target := quickLookTarget{name: "story.txt", path: "/story.txt"}
	q := &m.quickLook
	q.open, q.target = true, target
	m.applyQuickLook(quickLookMsg{res: &quickLookResult{target: target, kind: "text", firstLine: 1, lines: make([]string, 200), previewers: []string{"position"}}})
	var line int
	m.transfers.call = func(_ string, params map[string]any, _ time.Duration) (json.RawMessage, error) {
		line = params["line"].(int)
		return json.Marshal(session.PreviewRunReply{Previewers: []string{"position"}, Run: &session.PreviewRun{Name: "position", Output: "text", Data: []byte("line")}})
	}
	m.applyQuickLookRun(m.quickLookRunRead()().(quickLookRunMsg))
	if line != 1 || m.quickLookRunRead() != nil {
		t.Fatal("The first line did not keep its preview.")
	}
	m.QuickLookNextView()
	m.QuickLookScroll(10)
	q.details = &quickLookDetails{target: target}
	m.QuickLookNextView()
	m.QuickLookNextView()
	if q.view != quickLookViewRun+"position" || q.scroll != 10 {
		t.Fatal("The preview did not return to the requested line.")
	}
	cmd := m.quickLookRunRead()
	if cmd == nil || q.quickLookRunShown() != nil {
		t.Fatal("Quick Look reused the preview from line 1.")
	}
	m.applyQuickLookRun(cmd().(quickLookRunMsg))
	if line != 11 || m.quickLookRunRead() != nil {
		t.Fatalf("Expected a single request for line 11. Got line %d.", line)
	}
	q.run = nil
	if m.quickLookRunRead() != nil || q.quickLookRunShown() == nil {
		t.Fatal("Quick Look did not reuse the saved preview of line 11.")
	}
}
