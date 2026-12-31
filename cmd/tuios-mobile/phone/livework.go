package phone

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"slices"
	"strings"

	"github.com/Gaurav-Gosain/tuios/cmd/tuios-mobile/livecard"
	"github.com/Gaurav-Gosain/tuios/internal/appui"
	dc "github.com/Gaurav-Gosain/tuios/internal/daemonclient"
	"github.com/Gaurav-Gosain/tuios/internal/transcriptview"
)

// Work is what the conversation of an agent says about its turn now, or about
// its last one.
type Work struct {
	// Known is set once the app read the conversation, or knows that it
	// cannot.
	Known bool
	// Start is when the turn began, unix milliseconds, or 0.
	Start int64
	// Say is the last text of the agent in the turn, as one or two sentences.
	Say     string
	Plan    *livecard.Plan
	Changes *livecard.Changes
	// Thinks is set while the last thing in the conversation is a thought.
	Thinks bool
	// Cut says that the turn began before what the app has read.
	Cut bool
}

const sayLeast = 16

// WorkOf reads c. resting says that the agent does not work.
func WorkOf(c *appui.Conversation, resting bool) Work {
	w := Work{Known: true}
	turns := c.Turns(resting)
	if len(turns) == 0 {
		return w
	}
	t := turns[len(turns)-1]
	in := c.Entries[t.Start:t.End]
	begins := in[0].Role == transcriptview.RoleUser && in[0].Kind == transcriptview.KindText
	w.Cut = !begins && c.Older() != ""
	if begins {
		w.Start = t.StartAt
	}
	w.Thinks = in[len(in)-1].Kind == transcriptview.KindThinking
	if t.Answer >= 0 {
		w.Say = spoken(c.Entries[t.Answer].Text)
	}
	if !w.Cut {
		w.Changes = changesOf(in)
	}
	for i := len(c.Entries) - 1; i >= 0; i-- {
		if e := &c.Entries[i]; e.Kind == transcriptview.KindTodos {
			if p := planOf(e.Todos); i >= t.Start || p.done < p.all {
				w.Plan = p.card()
			}
			break
		}
	}
	return w
}

func (p planNow) card() *livecard.Plan {
	if p.all == 0 {
		return nil
	}
	out := &livecard.Plan{Done: p.done, At: p.now + 1, Total: p.all}
	if p.done < p.all {
		out.Now = p.words
	}
	return out
}

func changesOf(in []appui.Entry) *livecard.Changes {
	ok := map[string]bool{}
	for i := range in {
		if e := &in[i]; e.Kind == transcriptview.KindToolResult && e.Status == transcriptview.StatusOK {
			ok[e.ToolID] = true
		}
	}
	var out livecard.Changes
	files := map[string]bool{}
	for i := range in {
		e := &in[i]
		if e.Kind != transcriptview.KindToolCall || e.Diff == nil || !ok[e.ToolID] && e.Status != transcriptview.StatusOK {
			continue
		}
		files[e.Diff.File] = true
		out.Added += e.Diff.Added
		out.Removed += e.Diff.Removed
	}
	if out.Files = len(files); out.Files == 0 {
		return nil
	}
	return &out
}

var marks = strings.NewReplacer("**", "", "__", "", "`", "")

func spoken(md string) string {
	var said []string
	var fence string
	if strings.Contains(md, "\r") {
		md = strings.ReplaceAll(strings.ReplaceAll(md, "\r\n", "\n"), "\r", "\n")
	}
	for l := range strings.Lines(md) {
		l = strings.TrimSpace(l)
		if fence != "" {
			if strings.HasPrefix(l, fence) && strings.Trim(l, fence[:1]) == "" {
				fence = ""
			}
			continue
		}
		if strings.HasPrefix(l, "```") || strings.HasPrefix(l, "~~~") {
			if len(said) > 0 {
				break
			}
			fence = l[:len(l)-len(strings.TrimLeft(l, l[:1]))]
			continue
		}
		if l == "" || strings.HasPrefix(l, "|") || strings.Trim(l, "-*_ ") == "" {
			if len(said) > 0 {
				break
			}
			continue
		}
		title := strings.HasPrefix(l, "#")
		if l = marks.Replace(unlink(strings.TrimLeft(l, "#>*- "))); l != "" {
			said = append(said, l)
		}
		if title {
			break
		}
	}
	all := livecard.Clean(strings.Join(said, " "))
	first := livecard.FirstSentence(all)
	if len([]rune(first)) < sayLeast {
		if next := livecard.FirstSentence(all[len(first):]); next != "" {
			first += " " + next
		}
	}
	return first
}

func unlink(s string) string {
	for {
		at := strings.Index(s, "](")
		if at < 0 {
			return s
		}
		open, end := strings.LastIndexByte(s[:at], '['), strings.IndexByte(s[at:], ')')
		if open < 0 || end < 0 {
			return s
		}
		s = strings.TrimSuffix(s[:open], "!") + s[open+1:at] + s[at+end+1:]
	}
}

func stepOf(f followed, w Work) *livecard.Step {
	if f.needs() || f.stale || f.r.State != dc.AgentWorking {
		return nil
	}
	now, _ := f.r.Agent.Meta[appui.MetaNow].(string)
	if tool, target, _ := strings.Cut(now, ": "); strings.TrimSpace(tool) != "" {
		return toolStep(strings.TrimSpace(tool), strings.TrimSpace(target))
	}
	if w.Thinks {
		return &livecard.Step{Kind: livecard.Think, Word: "Thinking"}
	}
	if words := f.step(); words != "" {
		return &livecard.Step{Kind: livecard.Other, Text: words}
	}
	return nil
}

func toolStep(tool, target string) *livecard.Step {
	s := &livecard.Step{Kind: livecard.Other, Word: toolName(tool), Text: target}
	switch transcriptview.ActivityKind(tool) {
	case transcriptview.ActivityEditing:
		s.Kind, s.Word, s.Text = livecard.Edit, "Edit", baseName(target)
	case transcriptview.ActivityReading:
		s.Kind, s.Word = livecard.Read, "Read"
		if !strings.Contains(target, "://") {
			s.Text = baseName(target)
		}
	case transcriptview.ActivityRunning:
		s.Kind, s.Word = livecard.Run, "Run"
	case transcriptview.ActivitySearching:
		s.Kind, s.Word = livecard.Search, "Search"
	}
	return s
}

func baseName(p string) string { return p[strings.LastIndexAny(strings.TrimRight(p, "/\\"), "/\\")+1:] }

// AskOf is the question of r as the live card shows it. p and cut are as in
// AlertFor. The card answers only what a notification on the lock screen may
// answer too, and never allows what it does not show.
func AskOf(r Row, p *dc.Prompt, cut bool, rule LockRule, rights Rights) *livecard.Ask {
	it := r.Item
	if it == nil {
		return nil
	}
	ask := &livecard.Ask{ID: AskID(r, p), Kind: it.Kind, Short: kindWords(it), Risky: risky(it)}
	if it.Kind != dc.AttentionApproval {
		ask.Words = it.Summary
		if p != nil && it.Kind == dc.AttentionQuestion && strings.TrimSpace(p.Message) != "" {
			ask.Words = p.Message
		}
		return ask
	}
	title, subject := Decision(it)
	tool, _ := toolOf(it)
	ask.Words, ask.Shell = title, toolKinds[strings.ToLower(tool)] == toolCommand
	whole := false
	if ask.Command, whole = livecard.WholeCommand(subject); !whole {
		ask.Part = livecard.PartOf(subject)
	}
	al := AlertFor(r, p, cut).HeldTo(r.Machine, rights)
	if rule.Show != LockFull {
		return ask
	}
	ask.Unlocked = rule.Allow
	for _, x := range al.Actions {
		switch {
		case x.ID == alertDeny:
			ask.May = append(ask.May, livecard.Deny)
		case x.ID == alertAllow && whole && !ask.Risky:
			ask.May = append(ask.May, livecard.Allow)
		}
	}
	slices.Sort(ask.May)
	return ask
}

// AskID names a question and all that an answer to it is for: the machine, the
// run of its daemon, the pane, and what it asks. When one of them changes, it is
// another question.
func AskID(r Row, p *dc.Prompt) string {
	it := r.Item
	prompt := ""
	if p != nil {
		prompt = p.PromptID
	}
	data, _ := json.Marshal([]any{r.Machine, r.Daemon, it.Session, it.Window, it.ID, it.RequestID, it.Kind, it.Summary, it.PlanSHA, strings.Join(it.Risk, "\x00"), prompt})
	sum := sha256.Sum256(data)
	return base64.RawURLEncoding.EncodeToString(sum[:16])
}
