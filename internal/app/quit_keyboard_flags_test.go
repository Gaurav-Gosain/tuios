package app

import (
	"bytes"
	"os"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/Gaurav-Gosain/tuios/internal/termio"
	"github.com/charmbracelet/colorprofile"
	"github.com/charmbracelet/x/ansi"
)

func quitFlagsOS(t *testing.T) *OS {
	t.Helper()
	m := newTestOS(newTestWindow(t, "quit-flags-0001", 60, 20))
	m.Mode = TerminalMode
	return m
}

func TestQuitCmdKeepsTheKeyboardFlagsOfTheLastFrame(t *testing.T) {
	m := quitFlagsOS(t)
	resting := m.keyboardEnhancements()
	m.ShowQuitMenu = true
	menu := m.keyboardEnhancements()
	if menu == resting {
		t.Fatal("setup: the quit menu being open must change what the view asks the host for")
	}
	m.ShowQuitMenu = false
	if got := m.keyboardEnhancements(); got != resting {
		t.Fatalf("setup: closing the menu on a client that is not quitting must change the flags back, got %+v want %+v", got, resting)
	}

	m.ShowQuitMenu = true
	if got := m.keyboardEnhancements(); got != menu {
		t.Fatalf("setup: the frame drawn with the menu open asks for %+v, want %+v", got, menu)
	}
	m.ShowQuitMenu = false
	if cmd := m.QuitCmd(); cmd == nil {
		t.Fatal("QuitCmd returned no command")
	}
	if got := m.keyboardEnhancements(); got != menu {
		t.Errorf("after the quit the view asks for %+v, want the last frame's %+v, so no query is sent", got, menu)
	}
}

type closingInput struct {
	HostInput
	paused bool
}

func (i *closingInput) Source() *os.File      { return os.Stdin }
func (i *closingInput) PauseForQuit()         { i.paused = true }
func (i *closingInput) Drained(mode int) bool { return i.paused && mode == 123 }

func TestDetachKeyboardReply(t *testing.T) {
	for _, which := range []string{"late", "silent", "answered"} {
		t.Run(which, func(t *testing.T) {
			m := quitFlagsOS(t)
			var out bytes.Buffer
			m.UseScreen(&out, nil, colorprofile.TrueColor, termio.Output{Raw: true})
			defer m.CloseScreen()
			in := new(closingInput)
			m.UseHostInput(in)
			for _, prefix := range []bool{false, true} {
				m.PrefixActive = prefix
				m.screen.Flush(tea.View{KeyboardEnhancements: m.keyboardEnhancements()}, true)
				m.screen.Commit()
			}
			m.PrefixActive = false
			m.NoteKeyboardEnhancements(tea.KeyboardEnhancementsMsg{Flags: 5})
			if which == "answered" {
				m.NoteKeyboardEnhancements(tea.KeyboardEnhancementsMsg{Flags: 29})
			}
			cmd := m.QuitCmd()
			m.screen.Sync()
			if !bytes.Contains(out.Bytes(), []byte(ansi.PopKittyKeyboard(1))) || bytes.Contains(out.Bytes(), []byte(ansi.ResetModeAltScreenSaveCursor)) {
				t.Fatalf("restore the keyboard while the pane still owns input: %q", out.String())
			}
			switch which {
			case "late":
				if in.paused {
					t.Fatal("reader paused before the reply")
				}
				_, _ = m.update(tea.KeyboardEnhancementsMsg{Flags: 29})
			case "silent":
				if cmd == nil {
					t.Fatal("no timeout")
				}
				start := time.Now()
				msg := cmd()
				if time.Since(start) > time.Second {
					t.Fatal("keyboard wait too long")
				}
				_, _ = m.update(msg)
			}
			if !in.paused {
				t.Fatal("input still running")
			}
			if m.noteInputDrained(42) != nil {
				t.Fatal("unrelated report ended input")
			}
			quit := m.noteInputDrained(123)
			if quit == nil {
				t.Fatal("no quit after last key")
			}
			if _, ok := quit().(tea.QuitMsg); !ok {
				t.Fatal("did not quit")
			}
			m.CloseScreen()
			if bytes.Count(out.Bytes(), []byte(ansi.PopKittyKeyboard(1))) != 1 || bytes.Count(out.Bytes(), []byte(ansi.RequestKittyKeyboard)) != 2 {
				t.Fatalf("unexpected keyboard sequence: %q", out.String())
			}
		})
	}
}
