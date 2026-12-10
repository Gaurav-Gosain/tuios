package app

import (
	"bytes"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	uv "github.com/charmbracelet/ultraviolet"
)

const overlongSGR = "\x1b[" + "1;1;1;1;1;1;1;1;1;1;1;1;1;1;1;1;1;1;1;1;1;1;1;1;1;1;1;1;1;1;1;1;1;1;1;1;1;1;1;1" + "m"

type overlongViewModel struct{ body string }

func (m overlongViewModel) Init() tea.Cmd { return nil }

func (m overlongViewModel) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	if _, ok := msg.(tea.WindowSizeMsg); ok {
		return m, tea.Quit
	}
	return m, nil
}

func (m overlongViewModel) View() tea.View { return tea.NewView(m.body) }

// TestOverlongEscapeSequencesDoNotPanic sends a CSI sequence with more
// parameters than the ANSI parser holds (32) through each place tuios decodes
// text. Before x/ansi v0.11.10 such a sequence indexed past the parser's
// parameter array and panicked: text decoded into cells, the host damage
// tracker and Bubble Tea's renderer all failed. Pane output did not, because
// the emulator parses it with its own parser and the frame re-encodes cells.
func TestOverlongEscapeSequencesDoNotPanic(t *testing.T) {
	if n := strings.Count(overlongSGR, ";") + 1; n <= 32 {
		t.Fatalf("the sequence has %d parameters, it needs more than 32", n)
	}
	line := "before " + overlongSGR + "HOSTILE\x1b[0m after"

	t.Run("pane output", func(t *testing.T) {
		win := newTestWindow(t, "overlong-0001", 60, 10)
		m := newTestOS(win)
		win.LockIO()
		_, _ = win.Terminal.Write([]byte(line + "\r\n\x1b]2;" + overlongSGR + "title\x07"))
		win.UnlockIO()
		win.MarkContentDirty()
		out := m.renderTerminal(win, true, false)
		if !strings.Contains(out, "HOSTILE") {
			t.Fatalf("the pane lost the text after the sequence: %q", out)
		}
		buf := uv.NewScreenBuffer(60, 10)
		uv.NewStyledString(out).Draw(buf, buf.Bounds())
		var d hostDamage
		d.resize(60, 10)
		d.feed([]byte(out))
	})

	t.Run("text decoded into cells", func(t *testing.T) {
		buf := uv.NewScreenBuffer(60, 2)
		uv.NewStyledString(line).Draw(buf, buf.Bounds())
		if got := buf.Line(0).String(); !strings.Contains(got, "HOSTILE") {
			t.Fatalf("the cells lost the text after the sequence: %q", got)
		}
	})

	t.Run("host damage", func(t *testing.T) {
		var d hostDamage
		d.resize(60, 10)
		d.feed([]byte(line))
	})

	t.Run("bubble tea renderer", func(t *testing.T) {
		var out bytes.Buffer
		p := tea.NewProgram(overlongViewModel{body: line},
			tea.WithInput(nil), tea.WithOutput(&out),
			tea.WithWindowSize(60, 10), tea.WithoutSignalHandler())
		if _, err := p.Run(); err != nil {
			t.Fatalf("the program failed on the view: %v", err)
		}
		if !strings.Contains(out.String(), "HOSTILE") {
			t.Fatalf("the renderer did not draw the text after the sequence: %q", out.String())
		}
	})
}
