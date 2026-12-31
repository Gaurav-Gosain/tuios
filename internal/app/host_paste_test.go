package app

import (
	"io"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/Gaurav-Gosain/tuios/internal/hostinput"
)

func TestLargePasteThroughUpdate(t *testing.T) {
	m := newTestOS(newTestWindow(t, "paste", 60, 14))
	src, send := io.Pipe()
	defer send.Close()
	in, err := hostinput.NewPipe(src, hostinput.DefaultLimits)
	if err != nil {
		t.Fatal(err)
	}
	defer in.Close()
	m.UseHostInput(in)
	text := strings.Repeat("abc🙂", 3000)
	go func() {
		_, _ = io.WriteString(send, "\x1b[200~"+text+"\x1b[201~")
		_ = send.Close()
	}()
	wire, err := io.ReadAll(in.File())
	if err != nil {
		t.Fatal(err)
	}
	if len(wire) > 128 {
		t.Fatal("the decoder received the full paste")
	}
	token := strings.TrimSuffix(strings.TrimPrefix(string(wire), "\x1b[200~"), "\x1b[201~")
	defer SetInputHandler(getInputHandler())
	var got string
	SetInputHandler(func(msg tea.Msg, o *OS) (tea.Model, tea.Cmd) {
		if p, ok := msg.(tea.PasteMsg); ok {
			got = p.Content
		}
		return o, nil
	})
	m.Update(tea.PasteMsg{Content: token})
	if got != text {
		t.Fatalf("received %d paste bytes, want %d", len(got), len(text))
	}
}
