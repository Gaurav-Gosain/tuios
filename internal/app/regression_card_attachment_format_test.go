package app

import (
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"

	"github.com/Gaurav-Gosain/tuios/internal/session"
)

func TestBoardPreviewUsesTheFormatOfEachAttachment(t *testing.T) {
	m := inboxOS(t, zeroSettle())
	l := m.cockpitLook()
	files := make(map[string]*kbFile)
	m.Inbox.ck.kb.pv.files.m = files
	render := func(name, kind string) string {
		a := session.TaskAttachment{Name: name, Kind: kind, Hash: "same"}
		key := kbFileKey(a)
		if files[key] == nil {
			f := kbFileFrom(kind, []byte("# Results\n"), kbFile{})
			files[key] = &f
		}
		var b strings.Builder
		for _, line := range m.ckAttachmentBody(l, a, 60) {
			b.WriteString(ckSegsText(line.segs))
			b.WriteString(ansi.Strip(line.raw))
		}
		return b.String()
	}
	if s := render("plan.md", session.AttachMarkdown); !strings.Contains(s, "Results") || strings.Contains(s, "# Results") {
		t.Fatalf("Expected a heading. Got %q.", s)
	}
	if s := render("plan.txt", session.AttachText); !strings.Contains(s, "# Results") {
		t.Fatalf("Expected the original text. Got %q.", s)
	}
}
