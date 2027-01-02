package app

import (
	"io"
	"os"
	"os/exec"
	"strconv"

	tea "charm.land/bubbletea/v2"
	"github.com/Gaurav-Gosain/tuios/internal/termio"
	"github.com/Gaurav-Gosain/tuios/internal/ttymode"
	"github.com/charmbracelet/colorprofile"
	"github.com/charmbracelet/x/term"
)

// UseScreen gives this client a screen that writes to out. environ is the
// client terminal's environment, profile its colour profile, and o how its
// output is carried. The program must take WithOwnScreen(true).
func (m *OS) UseScreen(out io.Writer, environ []string, profile colorprofile.Profile, o termio.Output) {
	m.screen = termio.New(out, environ, profile, o)
}

// HostInput is the reader between the client's terminal and Bubble Tea. It
// stops reading while another program has the terminal, and names the
// terminal that program reads.
type HostInput interface {
	Pause()
	PauseForQuit()
	Resume()
	Pasting() bool
	Rest() []byte
	Drained(mode int) bool
	Source() *os.File
}

type readEnder interface{ EndRead() }

type pasteTokens interface {
	EnablePasteTokens()
	ResolvePaste(string) string
}

// UseHostInput makes h the reader of the client's terminal.
func (m *OS) UseHostInput(h HostInput) {
	m.hostInput = h
	if p, ok := h.(pasteTokens); ok {
		p.EnablePasteTokens()
	}
}

type stringConsole struct {
	file     *os.File
	saved    ttymode.Mode
	released bool
}

// UseStringConsole keeps Bubble Tea's renderer and lets the window pass its
// terminal and unread keys to the next build.
func (m *OS) UseStringConsole(file *os.File, given *termio.Handed) bool {
	saved := ttymode.Get(file)
	if saved == "" {
		return false
	}
	if _, err := term.MakeRaw(file.Fd()); err != nil {
		return false
	}
	if given != nil {
		if given.Mode != "" {
			saved = given.Mode
		}
		drawn := given.Drawn
		given.Drawn = func() { go m.frameRate.program.Send(stringWindowDrawnMsg{drawn}) }
		m.PostRenderWriter.handed = given
	}
	m.PostRenderWriter.mapNewline = true
	m.stringConsole = &stringConsole{file: file, saved: saved}
	return true
}

func (m *OS) releaseScreen() {
	if c := m.stringConsole; c != nil {
		c.released = true
		c.saved.Set(c.file)
	} else {
		m.screen.Release()
	}
	if m.hostInput != nil {
		m.hostInput.Pause()
	}
	if e, ok := m.hostInput.(readEnder); ok {
		e.EndRead()
	}
}

const clearKittyPlacements = "\x1b_Ga=d,d=A,q=2\x1b\\"

func (m *OS) lendScreen() (mode ttymode.Mode, clear []byte, ok bool) {
	if m.PostRenderWriter == nil {
		return "", nil, false
	}
	if c := m.stringConsole; c != nil && !c.released {
		mode = c.saved
	} else if m.screen == nil {
		return "", nil, false
	} else if mode, ok = m.screen.Lend(); !ok {
		return "", nil, false
	}
	m.PostRenderWriter.Mute(true)
	if m.hostCaps().KittyGraphics {
		clear = []byte(clearKittyPlacements)
	}
	return mode, clear, true
}

func (m *OS) takeLentScreen() {
	if m.PostRenderWriter == nil {
		return
	}
	m.PostRenderWriter.Mute(false)
	if m.screen != nil {
		m.screen.TakeBack()
	}
	m.MarkAllDirty()
	m.renderSkipped = false
}

// CloseScreen puts the client's terminal back once its program has ended.
func (m *OS) CloseScreen() {
	if c := m.stringConsole; c != nil {
		c.saved.Set(c.file)
	}
	if m.screen != nil {
		m.takeLentScreen()
		m.screen.Close()
	}
}

func (m *OS) screenFrame() viewContent {
	canvas, frame := m.composeFrameParts()
	m.recordPaint(func() string {
		if canvas != nil {
			return canvas.Render()
		}
		return frame
	})
	changed := false
	if canvas != nil {
		rows := m.frameRows
		if m.frameRowsAll {
			rows = nil
		}
		changed = m.screen.FrameRows(&canvas.Buffer, rows)
		m.frameRowsAll = false
		clear(m.frameRows)
		frame = ""
	} else {
		changed = m.screen.FrameRows(m.textFrame(frame), nil)
	}
	m.themeFx.lastText, m.themeFx.drawn = frame, true
	if changed {
		m.screenSeq++
	}
	return viewContent("\x00frame" + strconv.FormatUint(m.screenSeq, 10))
}

type (
	screenReleaseMsg     struct{}
	stringWindowDrawnMsg struct{ drawn func() }
	screenBackMsg        struct{ inner tea.Msg }
)

func (m *OS) execProcess(c *exec.Cmd, done tea.ExecCallback) tea.Cmd {
	if m.hostInput != nil && c.Stdin == nil {
		if f := m.hostInput.Source(); f != nil {
			c.Stdin = f
		}
	}
	if m.screen == nil && m.stringConsole == nil {
		return tea.ExecProcess(c, done)
	}
	return tea.Sequence(
		func() tea.Msg { return screenReleaseMsg{} },
		tea.ExecProcess(c, func(err error) tea.Msg { return screenBackMsg{inner: done(err)} }),
	)
}

func (m *OS) takeScreenBack() {
	if c := m.stringConsole; c != nil && c.released {
		_, _ = term.MakeRaw(c.file.Fd())
		c.released = false
	}
	if m.hostInput != nil {
		m.resumeInput()
	}
	if m.screen == nil {
		return
	}
	m.screen.Restore()
	m.MarkAllDirty()
	m.renderSkipped = false
}

// WatchScreenResize sends the console's new size to send whenever the
// terminal is resized, and returns what stops it. A client with no screen
// leaves this to Bubble Tea's renderer.
func (m *OS) WatchScreenResize(send func(tea.Msg)) (stop func()) {
	if m.screen == nil {
		return func() {}
	}
	return m.screen.WatchResize(send)
}
