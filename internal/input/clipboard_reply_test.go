package input

import (
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/Gaurav-Gosain/tuios/internal/app"
)

// A clipboard reply that answers no request of tuios is somebody else's
// (a pane that asked the host terminal itself, or the terminal replaying one)
// and must not be typed into the focused pane.
func TestUnrequestedClipboardReplyIsDropped(t *testing.T) {
	o, sent := pasteHarness(t, false)

	_, _ = HandleInput(tea.ClipboardMsg{Content: "rm -rf ~\n", Selection: 'c'}, o)

	if got := sent.String(); got != "" {
		t.Fatalf("an unrequested clipboard reply reached the pane: %q", got)
	}
	if o.ClipboardContent == "rm -rf ~\n" {
		t.Fatalf("an unrequested clipboard reply was stored as the clipboard")
	}
}

// A reply to tuios's own read request is still pasted, once.
func TestRequestedClipboardReplyIsPasted(t *testing.T) {
	o, sent := pasteHarness(t, false)

	_ = o.RequestHostPaste()
	_, _ = HandleInput(tea.ClipboardMsg{Content: "echo hi", Selection: 'c'}, o)
	if got := sent.String(); got != "echo hi" {
		t.Fatalf("PTY received %q, want the requested clipboard text", got)
	}

	_, _ = HandleInput(tea.ClipboardMsg{Content: "echo again", Selection: 'c'}, o)
	if got := sent.String(); got != "echo hi" {
		t.Fatalf("a second reply to one request reached the pane: %q", got)
	}
}

func TestBinaryClipboard(t *testing.T) {
	const png = "\x89PNG\r\n\x1a\n\x00\x00\x00\rIHDR"
	for _, tc := range []struct {
		msg     tea.Msg
		picture bool
	}{
		{tea.ClipboardMsg{Content: png}, true},
		{tea.PasteMsg{Content: png}, true},
		{tea.ClipboardMsg{Content: "raw\x00bytes"}, false},
		{tea.PasteMsg{Content: "raw\x00bytes"}, false},
	} {
		o, sent := pasteHarness(t, false)
		o.Windows[0].ID = "pane"
		o.SetImagePasteSeams(nil, nil, func(data []byte) (string, error) {
			if string(data) != png {
				t.Fatalf("saved %q", data)
			}
			return "/paste/test.png", nil
		})
		_ = o.RequestHostPaste()
		_, cmd := HandleInput(tc.msg, o)
		if sent.Len() != 0 || o.ClipboardContent != "" {
			t.Errorf("binary paste reached the pane or clipboard: %q", sent.String())
		}
		if tc.picture {
			if cmd == nil {
				t.Fatal("no picture paste")
			}
			o.Update(cmd())
			if got := sent.String(); got != "/paste/test.png" {
				t.Fatalf("picture path: %q", got)
			}
		}
	}
}

func TestTextWithOddBytesIsPasted(t *testing.T) {
	for text, want := range map[string]string{
		"caf\xe9 au lait":                    "caf� au lait",
		"BM\xfc a line longer than a header": "BM� a line longer than a header",
		"cut \xe2\x82":                       "cut ��",
		"\xff\xfe":                           "��",
	} {
		for _, msg := range []tea.Msg{tea.PasteMsg{Content: text}, tea.ClipboardMsg{Content: text}} {
			o, sent := pasteHarness(t, false)
			_ = o.RequestHostPaste()
			_, _ = HandleInput(msg, o)
			if got := sent.String(); got != want {
				t.Errorf("%T: pasted %q, want %q", msg, got, want)
			}
		}
	}
}

func TestPictureFromARemoteClipboard(t *testing.T) {
	const png = "\x89PNG\r\n\x1a\n\x00\x00\x00\rIHDR"
	for name, set := range map[string]func(*app.OS){
		"remote":  func(o *app.OS) { o.RemoteClient = true },
		"browser": func(o *app.OS) { o.BrowserClient = true },
		"program": func(o *app.OS) { o.ProcessingRemoteKeys = true },
	} {
		t.Run(name, func(t *testing.T) {
			o, sent := pasteHarness(t, false)
			o.Windows[0].ID = "pane"
			o.SetImagePasteSeams(nil, nil, func([]byte) (string, error) { return "/paste/test.png", nil })
			set(o)
			_, cmd := HandleInput(tea.PasteMsg{Content: png}, o)
			if name == "program" {
				if cmd != nil || sent.Len() != 0 || len(o.Notifications) == 0 {
					t.Fatalf("a program pasted a picture, or there is no notice: %q", sent.String())
				}
				return
			}
			if cmd == nil {
				t.Fatal("the picture was dropped")
			}
			o.Update(cmd())
			if got := sent.String(); got != "/paste/test.png" {
				t.Fatalf("picture path: %q", got)
			}
		})
	}
}
