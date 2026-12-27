package app

import (
	"image/color"
	"slices"
	"strconv"
	"strings"

	"github.com/Gaurav-Gosain/tuios/internal/chromekit"
	"github.com/Gaurav-Gosain/tuios/internal/review"
	"github.com/charmbracelet/x/ansi"
)

type reviewReceiver struct {
	to     string
	name   string
	origin int
}

func (m *OS) reviewAgentReceiver(a reviewAuthorInfo) (string, bool) {
	r := &m.review
	if r.diff == nil || a.Kind != "agent" || a.Pane == "" {
		return "", false
	}
	if a.Pane == r.diff.Window {
		return "", true
	}
	if a.Session != "" && a.Session != r.diff.Session || m.windowByID(a.Pane) == nil {
		return "", false
	}
	return a.Pane, true
}

func (m *OS) reviewReceivers() []reviewReceiver {
	r := &m.review
	out := []reviewReceiver{{to: "", name: m.reviewReceiverName(""), origin: m.reviewPaneOrigin()}}
	if r.diff != nil {
		for i, a := range r.diff.Authors {
			to, ok := m.reviewAgentReceiver(a)
			if !ok || to == "" {
				continue
			}
			dup := false
			for _, x := range out {
				if x.to == to {
					dup = true
					break
				}
			}
			if dup {
				continue
			}
			out = append(out, reviewReceiver{to: to, name: reviewText(a.Agent), origin: i + 1})
		}
	}
	return append(out, reviewReceiver{to: review.NoteToPerson, name: "you"})
}

func (m *OS) reviewPaneOrigin() int {
	r := &m.review
	if r.diff == nil {
		return 0
	}
	for i, a := range r.diff.Authors {
		if a.Kind == "agent" && a.Pane == r.diff.Window {
			return i + 1
		}
	}
	return 0
}

func (m *OS) reviewReceiverName(to string) string {
	r := &m.review
	switch {
	case to == review.NoteToPerson:
		return "you"
	case to == "":
		if o := m.reviewPaneOrigin(); o > 0 {
			return reviewText(r.diff.Authors[o-1].Agent)
		}
		return r.who
	}
	if r.diff != nil {
		for _, a := range r.diff.Authors {
			if a.Kind == "agent" && a.Pane == to {
				return reviewText(a.Agent)
			}
		}
	}
	if w := m.windowByID(to); w != nil {
		if name := printableTitle(m.railTitleShown(w)); name != "" {
			return name
		}
	}
	return shortWindowLabel(to)
}

func (m *OS) reviewReceiverInk(to string, pal *chromekit.Palette) color.Color {
	for _, rc := range m.reviewReceivers() {
		if rc.to == to && rc.origin > 0 {
			return m.review.reviewAuthorInk(rc.origin, pal)
		}
	}
	if to == review.NoteToPerson {
		return pal.Warning
	}
	return pal.AccentBright
}

func (m *OS) reviewDefaultReceiver(h review.Hunk, lineIdx int) string {
	origin, unsure := 0, false
	if lineIdx >= 0 && lineIdx < len(h.Lines) && h.Lines[lineIdx].Op != review.OpContext {
		origin, unsure = h.Lines[lineIdx].Origin, h.Lines[lineIdx].Unsure
	}
	if origin == 0 {
		origin, _ = reviewMainOrigin(h.Lines)
		unsure = reviewHunkUnsure(h, origin)
	}
	a, ok := m.review.reviewAuthorOf(origin)
	switch {
	case !ok:
		return ""
	case a.Kind != "agent":
		if unsure || !m.reviewAgentsKnown() {
			return ""
		}
		return review.NoteToPerson
	}
	to, _ := m.reviewAgentReceiver(a)
	return to
}

func (m *OS) reviewAgentsKnown() bool {
	r := &m.review
	if r.diff == nil {
		return false
	}
	for _, a := range r.diff.Authors {
		if a.Kind == "agent" {
			return true
		}
	}
	return false
}

// ReviewEditorAt is @ in an editor. In the note editor with nothing typed
// yet it gives the note to the next receiver and reports true. Anywhere else
// @ is text.
func (m *OS) ReviewEditorAt() bool {
	ed := m.review.editor
	if ed == nil || ed.kind != reviewEditNote || ed.draft != "" {
		return false
	}
	m.reviewNextReceiver()
	return true
}

func (m *OS) reviewNextReceiver() {
	ed := m.review.editor
	if ed == nil || ed.saving || ed.kind != reviewEditNote {
		return
	}
	if m.ProcessingRemoteKeys {
		ed.automated = true
	}
	rs := m.reviewReceivers()
	i := -1
	for idx, x := range rs {
		if x.to == ed.to {
			i = idx
			break
		}
	}
	ed.to = rs[(i+1)%len(rs)].to
	ed.toChanged = true
}

func (m *OS) reviewEditorWords(ed *reviewEditor) (lead, name, rest string) {
	hunk := ""
	if ed.noteID == "" && ed.hunk != "" {
		hunk = " (hunk)"
	}
	lead, name, rest = reviewBar()+" you → ", m.reviewReceiverName(ed.to), hunk+": "
	if ed.to == review.NoteToPerson {
		rest = hunk + ", not sent: "
	}
	return lead, name, rest
}

func (m *OS) reviewEditorLabel(ed *reviewEditor, pal *chromekit.Palette, bg color.Color) []reviewSeg {
	lead, name, rest := m.reviewEditorWords(ed)
	return []reviewSeg{
		{chromekit.Readable(pal.AccentBright, bg), lead, true},
		{chromekit.Readable(m.reviewReceiverInk(ed.to, pal), bg), name, true},
		{chromekit.Readable(pal.AccentBright, bg), rest, true},
	}
}

func (m *OS) reviewEditorNameAt(dx, width int) bool {
	r := &m.review
	ed := r.editor
	e := r.currentFile()
	if ed == nil || ed.kind != reviewEditNote || e == nil {
		return false
	}
	indent := reviewNoteIndent(e.file, m.reviewSplitOn(width))
	lead, name, _ := m.reviewEditorWords(ed)
	at := indent + ansi.StringWidth(lead)
	return dx >= at && dx < at+ansi.StringWidth(name)
}

func (m *OS) reviewNoteTo(n review.Note) string {
	switch n.To {
	case "":
		return ""
	case review.NoteToPerson:
		return " for you, not sent"
	}
	return " to " + m.reviewReceiverName(n.To)
}

type reviewSendCount struct {
	to, name string
	n        int
}

func (m *OS) reviewSendCounts() []reviewSendCount {
	var out []reviewSendCount
	var keys []string
	for _, n := range m.review.notes {
		if n.SentAt != 0 || n.To == review.NoteToPerson {
			continue
		}
		i := slices.Index(keys, n.To)
		if i < 0 {
			keys = append(keys, n.To)
			out = append(out, reviewSendCount{to: n.To, name: m.reviewReceiverName(n.To)})
			i = len(out) - 1
		}
		out[i].n++
	}
	return out
}

func (m *OS) reviewSendWords() string {
	counts := m.reviewSendCounts()
	total := 0
	for _, c := range counts {
		total += c.n
	}
	switch len(counts) {
	case 0:
		return ""
	case 1:
		if counts[0].to != "" {
			return "send " + reviewCount(total, "note") + " to " + counts[0].name
		}
		return "send " + reviewCount(total, "note")
	case 2:
		parts := make([]string, len(counts))
		for i, c := range counts {
			parts[i] = strconv.Itoa(c.n) + " to " + c.name
		}
		return "send " + strings.Join(parts, ", ")
	}
	return "send " + reviewCount(total, "note") + " to " + strconv.Itoa(len(counts)) + " agents"
}
