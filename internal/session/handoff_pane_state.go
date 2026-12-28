package session

import (
	"cmp"
	"slices"
	"time"

	"github.com/Gaurav-Gosain/tuios/internal/ring"
	"github.com/Gaurav-Gosain/tuios/internal/sortx"
	"tuios.dev/progstatus"
	"tuios.dev/vt"
	"tuios.dev/vt/snapshot"
)

const handoffHistoryRows = 1000

type handoffLive struct {
	Title      string
	IconName   string
	Place      handoffPlace
	Marks      []vt.SemanticMarker
	Shell      shellRecord
	ProgStatus []progstatus.Record
	Resume     *handoffResume
	Line       handoffLine
	Offered    *SavedProgram
	Pictures   kittyReplayRecord

	OutputSeq   int64
	Ring        []byte
	ResizeMarks []resizeMark
	VTResizes   int64
	LastOutput  int64

	HumanKeyAt, HumanDraftAt int64
	OwnText, OwnTextAt       int64
	KeptDraft                *keptDraft

	vtSeq int64
}

type handoffPlace struct {
	Cwd, Branch   string
	Announced     bool
	ElsewhereHost string
	ElsewhereDir  string
}

func (p *PTY) handoffCapture() (*TerminalState, handoffLive) {
	state := p.handoffScreen()
	live := handoffLive{Title: p.Title(), IconName: p.IconName(), Place: p.place.handoffState(), ProgStatus: p.progStatus.Records(), Resume: p.resume.handoffState(), Line: p.line.handoffState(), Offered: p.offered.Load(), Pictures: p.kittyReplay.handoffState()}
	sortx.SortFunc(live.ProgStatus, func(a, b progstatus.Record) int { return cmp.Compare(a.Seq, b.Seq) })

	dropped, origin := 0, 0
	if state != nil {
		dropped = state.ScrollbackLen - min(state.ScrollbackLen, handoffHistoryRows)
	}
	if p.marks != nil {
		origin = p.marks.Trimmed()
		for _, m := range p.marks.All() {
			if m.AbsLine -= dropped; m.AbsLine >= 0 {
				live.Marks = append(live.Marks, m)
			}
		}
	}
	live.Shell = p.shell.handoffState(
		func(row int) int { return row - dropped },
		func(row int) int { return row - origin - dropped },
	)

	p.outputMu.RLock()
	live.OutputSeq = p.outputSeq
	live.Ring = p.output.AppendTo(nil, 0, p.output.Len())
	live.ResizeMarks = slices.Clone(p.resizeMarks)
	p.outputMu.RUnlock()
	p.terminalMu.RLock()
	live.VTResizes = p.vtResizes
	p.terminalMu.RUnlock()
	live.LastOutput = p.lastOutput.Load()
	live.HumanKeyAt, live.HumanDraftAt = p.humanKeyAt.Load(), p.humanDraftAt.Load()
	live.OwnText, live.OwnTextAt = p.ownText.Load(), p.ownTextAt.Load()
	live.KeptDraft = p.keptDraft.Load()
	return state, live
}

func (p *PTY) handoffScreen() *TerminalState {
	p.terminalMu.RLock()
	if p.terminal == nil {
		p.terminalMu.RUnlock()
		return nil
	}
	state, finish := snapshot.CapturePacked(p.terminal, p.terminal.Width(), p.terminal.Height(), handoffHistoryRows, 0)
	state.Seq = p.vtSeq
	p.terminalMu.RUnlock()
	finish()
	return state
}

func (p *PTY) restoreLive(live handoffLive) {
	if live.Title != "" {
		title := live.Title
		p.title.Store(&title)
	}
	if live.IconName != "" {
		p.setIconName(live.IconName)
	}
	p.place.restore(live.Place)
	if p.marks != nil {
		for _, m := range live.Marks {
			p.marks.Add(m)
		}
	}
	p.shell.restore(live.Shell)
	p.resume = restoreResume(live.Resume)
	p.line.restore(live.Line, time.Now())
	p.offered.Store(live.Offered)
	p.kittyReplay.restore(live.Pictures)
	p.statusSeen = true
	for _, r := range live.ProgStatus {
		p.progStatus.ApplyFrom(progstatus.Report{
			State: r.State, ID: r.ID, Kind: r.Kind, Progress: r.Progress, App: r.App, Title: r.Title, Msg: r.Msg,
		}, r.At, r.Group)
	}

	p.outputSeq = live.OutputSeq
	p.output = ring.NewBytes(outputRingMax)
	p.output.Write(live.Ring)
	p.resizeMarks = live.ResizeMarks
	p.vtSeq = live.vtSeq
	p.vtResizes = live.VTResizes
	p.lastOutput.Store(live.LastOutput)
	p.humanKeyAt.Store(live.HumanKeyAt)
	p.humanDraftAt.Store(live.HumanDraftAt)
	p.ownText.Store(live.OwnText)
	p.ownTextAt.Store(live.OwnTextAt)
	p.keptDraft.Store(live.KeptDraft)
}

func (r *placeRecord) handoffState() handoffPlace {
	host, dir := r.ElsewhereReport()
	return handoffPlace{Cwd: r.Cwd(), Branch: r.Branch(), Announced: r.announced.Load(), ElsewhereHost: host, ElsewhereDir: dir}
}

func (r *placeRecord) restore(h handoffPlace) {
	if h.Cwd != "" {
		cwd := h.Cwd
		r.cwd.Store(&cwd)
	}
	branch := h.Branch
	r.branch.Store(&branch)
	r.announced.Store(h.Announced)
	if h.ElsewhereHost != "" {
		r.elsewhere.Store(&elsewhereReport{host: h.ElsewhereHost, dir: h.ElsewhereDir})
	}
}

func (t *shellTrack) handoffState(plain, origin func(int) int) shellRecord {
	t.mu.Lock()
	defer t.mu.Unlock()
	h := t.shellRecord
	h.StartedLine, h.PromptLine, h.ExpectingLine = plain(h.StartedLine), plain(h.PromptLine), plain(h.ExpectingLine)
	h.PromptTop, h.StartedPrompt = origin(h.PromptTop), origin(h.StartedPrompt)
	h.LastExitZero = exitZero(h.LastExit)
	h.History = slices.Clone(h.History)
	for i := range h.History {
		c := &h.History[i]
		c.PromptOrigin, c.ExitZero = origin(c.PromptOrigin), exitZero(c.Exit)
	}
	return h
}

func exitZero(code *int) bool { return code != nil && *code == 0 }

func restoreExitCode(code *int, zero bool) *int {
	if code == nil && zero {
		return new(0)
	}
	return code
}

func (t *shellTrack) restore(h shellRecord) {
	t.mu.Lock()
	defer t.mu.Unlock()
	h.LastExit = restoreExitCode(h.LastExit, h.LastExitZero)
	for i := range h.History {
		c := &h.History[i]
		c.Exit = restoreExitCode(c.Exit, c.ExitZero)
	}
	t.shellRecord = h
}
