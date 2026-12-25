package app

import (
	"context"
	"errors"
	"fmt"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/Gaurav-Gosain/tuios/internal/config"
	"github.com/Gaurav-Gosain/tuios/internal/plural"
	"github.com/Gaurav-Gosain/tuios/internal/terminal"
)

// CopyReadTimeout is how long a copy may wait for the lines that only the
// daemon holds. It is for the whole copy.
const CopyReadTimeout = 10 * time.Second

// CopySource is selected text that is not all in the client yet.
type CopySource interface {
	// Len is how many lines the daemon has to send.
	Len() int
	// Text waits for the lines and returns all of the selected text. It does
	// not run on the update loop.
	Text(ctx context.Context) (string, error)
}

// CopyRead is a copy that waits for lines from the daemon.
type CopyRead struct {
	Sources []CopySource
	// Then gets the text of each source, on the update loop.
	Then func(texts []string) tea.Cmd
	// Unchanged ends the message of a copy that did not finish. Empty says
	// that the clipboard is unchanged.
	Unchanged string
	// Failed, when set, runs when the copy does not finish.
	Failed func()
	// Keys says that Esc stops the copy, because the pane is in copy mode.
	Keys bool
}

// CopyReadMsg ends the read of a CopyRead.
type CopyReadMsg struct {
	seq   uint64
	texts []string
	err   error
}

type runningCopyRead struct {
	CopyRead
	seq    uint64
	cancel context.CancelFunc
}

// ReadCopy reads the sources in the background and then runs r.Then. A read
// that fails, or that CancelPendingCopy stops, copies nothing and says so.
func (m *OS) ReadCopy(r CopyRead) tea.Cmd {
	m.CancelPendingCopy()
	if r.Unchanged == "" {
		r.Unchanged = "The clipboard is unchanged."
	}
	lines := 0
	for _, s := range r.Sources {
		lines += s.Len()
	}
	note := fmt.Sprintf("Reading %s from the daemon.", plural.Count(lines, "line"))
	if r.Keys {
		note += " Press Esc to stop."
	}
	m.ShowNotification(note, "info", m.Settings.NotificationDuration)
	ctx, cancel := context.WithTimeout(context.Background(), CopyReadTimeout)
	m.copyReadSeq++
	seq := m.copyReadSeq
	m.copyRead = &runningCopyRead{CopyRead: r, seq: seq, cancel: cancel}
	return func() tea.Msg {
		defer cancel()
		texts := make([]string, len(r.Sources))
		for i, s := range r.Sources {
			text, err := s.Text(ctx)
			if err != nil {
				return CopyReadMsg{seq: seq, err: err}
			}
			texts[i] = text
		}
		return CopyReadMsg{seq: seq, texts: texts}
	}
}

// CopyReading reports whether a copy waits for lines from the daemon.
func (m *OS) CopyReading() bool { return m.copyRead != nil }

func (m *OS) stopCopyRead() {
	r := m.copyRead
	if r == nil {
		return
	}
	r.cancel()
	m.endCopyRead("Stopped the copy.", "info")
}

func (m *OS) endCopyRead(why, kind string) {
	r := m.copyRead
	m.copyRead = nil
	m.ShowNotification(why+" "+r.Unchanged, kind, m.Settings.NotificationDuration)
	if r.Failed != nil {
		r.Failed()
	}
}

func (m *OS) handleCopyRead(msg CopyReadMsg) tea.Cmd {
	r := m.copyRead
	switch {
	case r == nil || r.seq != msg.seq:
		return nil
	case errors.Is(msg.err, terminal.ErrHistoryGone):
		m.endCopyRead("The daemon no longer holds all of the selected lines.", "warning")
		return nil
	case errors.Is(msg.err, context.DeadlineExceeded):
		m.endCopyRead(fmt.Sprintf("The daemon did not send the selected lines in %d seconds.", int(CopyReadTimeout/time.Second)), "warning")
		return nil
	case msg.err != nil:
		m.endCopyRead(fmt.Sprintf("tuios could not read the selected lines: %v.", msg.err), "warning")
		return nil
	}
	m.copyRead = nil
	return r.Then(msg.texts)
}

// ReadMultiCopy is YankMultiCopy, or PipeMultiCopy with a pipe, for panes
// whose text the daemon holds in part. reads holds the source of a pane under
// its index in panes. The format is the one of now, and multi copy mode may
// end before the text is there.
func (m *OS) ReadMultiCopy(panes []MultiCopyPane, reads map[int]CopySource, skipped int, pipe *config.CopyPipeBinding) tea.Cmd {
	mc := m.MultiCopy
	if mc == nil {
		return nil
	}
	format := mc.Format
	m.flashMultiCopy(panes)
	r := multiCopyRead(panes, reads, func(panes []MultiCopyPane) tea.Cmd {
		return m.writeMultiCopy(format, panes, skipped, pipe)
	})
	r.Keys = true
	return m.ReadCopy(r)
}

// ReadMultiCopySave opens the path prompt of OpenMultiCopySave for panes whose
// text the daemon holds in part. The prompt takes a path meanwhile, and writes
// no file before the text is there.
func (m *OS) ReadMultiCopySave(panes []MultiCopyPane, reads map[int]CopySource) tea.Cmd {
	m.OpenMultiCopySave(panes)
	if m.MultiCopy == nil || m.MultiCopy.Save == nil {
		return nil
	}
	save := m.MultiCopy.Save
	r := multiCopyRead(panes, reads, func(panes []MultiCopyPane) tea.Cmd {
		save.Panes, save.reading, save.Err = panes, false, ""
		return nil
	})
	r.Unchanged = "Nothing was written."
	r.Failed = func() {
		if m.MultiCopy != nil && m.MultiCopy.Save == save {
			m.MultiCopy.Save = nil
		}
	}
	cmd := m.ReadCopy(r)
	save.reading = true
	return cmd
}

func multiCopyRead(panes []MultiCopyPane, reads map[int]CopySource, then func([]MultiCopyPane) tea.Cmd) CopyRead {
	var r CopyRead
	var at []int
	for i := range panes {
		if s := reads[i]; s != nil {
			r.Sources, at = append(r.Sources, s), append(at, i)
		}
	}
	r.Then = func(texts []string) tea.Cmd {
		for i, text := range texts {
			panes[at[i]].Lines = multiCopyLines(text)
		}
		return then(panes)
	}
	return r
}
