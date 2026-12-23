package app

import (
	"io"
	"os"
	"os/exec"
	"strconv"

	tea "charm.land/bubbletea/v2"
	"github.com/Gaurav-Gosain/tuios/internal/termio"
	"github.com/charmbracelet/colorprofile"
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
	Resume()
	Held() bool
	Source() *os.File
}

// UseHostInput makes h the reader of the client's terminal.
func (m *OS) UseHostInput(h HostInput) { m.hostInput = h }

func (m *OS) releaseScreen() {
	m.screen.Release()
	if m.hostInput != nil {
		m.hostInput.Pause()
	}
}

const clearKittyPlacements = "\x1b_Ga=d,d=A,q=2\x1b\\"

// HandOverScreen stops the client's screen and leaves the terminal as it is,
// for the build that replaces this one. It is nil when there is no screen to
// hand over.
func (m *OS) HandOverScreen() *termio.Handed {
	if m.screen == nil {
		return nil
	}
	h := m.screen.HandOver()
	if h != nil && m.hostCaps().KittyGraphics {
		h.Clear = []byte(clearKittyPlacements)
	}
	return h
}

// RestoreConsole puts the mode of the client's terminal back as it was before
// tuios took it, for an exit that cannot wait for CloseScreen.
func (m *OS) RestoreConsole() {
	if m.screen != nil {
		m.screen.RestoreConsole()
	}
}

// CloseScreen puts the client's terminal back once its program has ended.
func (m *OS) CloseScreen() {
	if m.screen != nil {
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
		m.screen.Sideways(m.wsSlide.running())
		changed = m.screen.FrameRows(&canvas.Buffer, rows)
		m.frameRowsAll = false
		clear(m.frameRows)
		frame = ""
	} else {
		m.screen.Sideways(m.wsSlide.running())
		changed = m.screen.FrameRows(m.textFrame(frame), nil)
	}
	m.themeFx.lastText, m.themeFx.drawn = frame, true
	if changed {
		m.screenSeq++
	}
	return viewContent("\x00frame" + strconv.FormatUint(m.screenSeq, 10))
}

type (
	screenReleaseMsg struct{}
	screenBackMsg    struct{ inner tea.Msg }
)

func (m *OS) execProcess(c *exec.Cmd, done tea.ExecCallback) tea.Cmd {
	if m.hostInput != nil && c.Stdin == nil {
		if f := m.hostInput.Source(); f != nil {
			c.Stdin = f
		}
	}
	if m.screen == nil {
		return tea.ExecProcess(c, done)
	}
	return tea.Sequence(
		func() tea.Msg { return screenReleaseMsg{} },
		tea.ExecProcess(c, func(err error) tea.Msg { return screenBackMsg{inner: done(err)} }),
	)
}

func (m *OS) takeScreenBack() {
	if m.hostInput != nil {
		m.hostInput.Resume()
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
