package phone

import (
	"path"
	"regexp"
	"strings"

	s "github.com/Gaurav-Gosain/mygo/v2/style"
	"github.com/Gaurav-Gosain/mygo/v2/ui"
	"github.com/Gaurav-Gosain/tuios/internal/transcriptview"
	"github.com/Gaurav-Gosain/tuios/voice"
)

var identifier = regexp.MustCompile(`\b[A-Za-z][A-Za-z0-9_]*[A-Z_][A-Za-z0-9_]*\b`)

func (a *App) localNames(t *talk) ([]string, string) {
	r := t.r
	names := []string{r.Title, r.Session}
	dir := ""
	if m := a.machineOf(r.Machine); m != nil {
		for _, ag := range m.State.Agents {
			if ag.Host != "" {
				continue
			}
			if ag.Session == r.Session && ag.Window == r.Window {
				dir = ag.Cwd
			}
			if len(names) < 48 {
				names = append(names, ag.Name, ag.Session)
			}
		}
		for _, session := range m.State.Sessions {
			if len(names) >= 64 {
				break
			}
			names = append(names, session.Name)
		}
	}
	if a.form != nil {
		if log := a.form.logs[r.key()]; log != nil {
			names = append(names, log.started.Branch)
		}
	}
	entries := t.conv.Entries
	for i := len(entries) - 1; i >= max(0, len(entries)-128) && len(names) < 160; i-- {
		e := &entries[i]
		if e.Diff == nil {
			if transcriptview.ToolAction(e.Tool, false) == transcriptview.ActionRead && e.Target != "" {
				names = append(names, path.Base(e.Target))
			}
			continue
		}
		names = append(names, path.Base(e.Diff.File))
		for _, h := range e.Diff.Hunks {
			for _, line := range h.Lines {
				if line.Op != "+" || len(line.Text) > 1024 {
					continue
				}
				names = append(names, identifier.FindAllString(line.Text, 8)...)
				if len(names) >= 160 {
					return names, dir
				}
			}
		}
	}
	return names, dir
}

func (a *App) recordingNames(t *talk) func() voice.Vocabulary {
	local, dir := a.localNames(t)
	extra := make(chan []string, 1)
	if read := a.Hooks.Speech.ProjectNames; read != nil {
		machine := t.r.Machine
		go func() { extra <- read(machine, dir) }()
	}
	return func() voice.Vocabulary {
		select {
		case names := <-extra:
			local = append(local, names...)
		default:
		}
		return voice.NewVocabulary(local...)
	}
}

type voiceReview struct {
	parts  []voice.Part
	draft  *ui.Signal[string]
	prefix string
}

func (v *voiceReview) text() string {
	var b strings.Builder
	for _, p := range v.parts {
		if p.Suggestion != "" {
			b.WriteString(p.Suggestion)
		} else {
			b.WriteString(p.Heard)
		}
	}
	return b.String()
}

func (a *App) reviewWords(run *voiceRun, parts []voice.Part) bool {
	for _, p := range parts {
		if p.Suggestion == "" {
			continue
		}
		review := &voiceReview{parts: parts, draft: run.draft}
		text := review.text()
		run.done(text)
		run.done = nil
		review.prefix = strings.TrimSuffix(run.draft.Peek(), text)
		a.speech.review.Set(review)
		a.speech.reviewOpen.Set(true)
		return true
	}
	return false
}

func (a *App) correctionSheet() {
	st := &a.speech
	st.review = ui.NewSignal[*voiceReview](nil)
	st.reviewOpen = ui.NewSignal(false)
	ui.Watch(st.reviewOpen.Get, func(on, was bool) {
		if was && !on {
			st.review.Set(nil)
		}
	})
	a.sheet(st.reviewOpen, "Check dictation", .85, func() {
		ui.DynamicOn(st.review.Get, func(v *voiceReview) {
			if v == nil {
				return
			}
			var spans []ui.Span
			for _, p := range v.parts {
				if p.Suggestion == "" {
					spans = append(spans, ui.Span{Text: p.Heard})
					continue
				}
				spans = append(spans, ui.Span{Text: p.Suggestion, Style: s.Of(s.TextColor(tone.Accent), s.FontWeight(700))})
			}
			ui.Spans(spans).Style(face(font.Line), s.TextColor(tone.Text))
			button("Done", lookMain, func() { st.reviewOpen.Set(false) })
			for i, p := range v.parts {
				if p.Suggestion == "" {
					continue
				}
				label := p.Suggestion
				if label == "\n" {
					label = "Line break"
				}
				button(label+" · Restore “"+strings.TrimSpace(p.Heard)+"”", lookPlain, func() {
					if v.draft.Peek() != v.prefix+v.text() {
						st.reviewOpen.Set(false)
						return
					}
					next := *v
					next.parts = append([]voice.Part(nil), v.parts...)
					next.parts[i].Suggestion = ""
					next.draft.Set(next.prefix + next.text())
					a.keepDrafts()
					st.review.Set(&next)
				})
			}
		})
	})
}
