package transcriptview

import (
	"cmp"
	"slices"
	"strings"
	"time"

	"github.com/Gaurav-Gosain/tuios/internal/plural"
	"github.com/Gaurav-Gosain/tuios/internal/sortx"
)

// Matches holds explicit search counts. A missing count differs from zero.
type Matches struct {
	Places *int `json:"places,omitempty"`
	Files  *int `json:"files,omitempty"`
	Web    *int `json:"web,omitempty"`
}

// Event contains only information the harness supplied. ResumeAt is in Unix milliseconds.
type Event struct {
	Limit    bool   `json:"limit,omitzero"`
	ResumeAt int64  `json:"resume_at,omitzero"`
	Next     string `json:"next,omitempty"`
	Before   *int   `json:"tokens_before,omitempty"`
	After    *int   `json:"tokens_after,omitempty"`
}

// Exchange is one question in a tool call. ID joins a separately recorded answer.
type Exchange struct {
	ID       string   `json:"id,omitempty"`
	Question string   `json:"question,omitempty"`
	Options  []string `json:"options,omitempty"`
	Answer   string   `json:"answer,omitempty"`
}

// Helper describes a helper at the time of a recorded update.
type Helper struct {
	ID         string `json:"id,omitempty"`
	Name       string `json:"name,omitempty"`
	LastStep   string `json:"last_step,omitempty"`
	State      string `json:"state,omitempty"`
	DurationMS int64  `json:"duration_ms,omitzero"`
	Steps      int    `json:"steps,omitzero"`
}

func compact(summary string, info jobj) Entry {
	return Entry{Kind: KindCompact, Role: RoleAssistant, raw: rawText(summary), Event: &Event{
		Before: number(cmp.Or(info["tokensBefore"], info["preTokens"], info["originalTokenCount"], info["preCompactionTokens"], info["tokens_before"])),
		After:  number(cmp.Or(info["tokensAfter"], info["postTokens"], info["newTokenCount"], info["postCompactionTokens"], info["tokens_after"])),
	}}
}

func harnessError(text string, info jobj) Entry {
	e := Entry{Role: RoleAssistant, Kind: KindError, raw: rawText(text)}
	ev := Event{Next: info.str("next_action", "nextAction", "retryMessage")}
	switch info.str("errorType", "code", "error", "type") {
	case "rate_limit", "rate_limit_error", "usage_limit_reached", "usage_limit", "quota_exceeded":
		ev.Limit = true
	}
	if v := info.obj("codex_error_info").obj("usage_limit_exceeded"); v != nil {
		ev.Limit = true
		info = v
	}
	ev.ResumeAt = parseAt(info.str("resets_at", "resetsAt", "retryAt", "resetTime"))
	if n := number(cmp.Or(info["resets_at"], info["resetsAt"], info["retryAt"])); n != nil && *n > 0 {
		ev.ResumeAt = int64(*n)
		if ev.ResumeAt < 1e11 {
			ev.ResumeAt *= 1000
		}
	}
	if strings.Contains(strings.ToLower(text), "rate limit reached") || strings.Contains(strings.ToLower(text), "usage limit reached") {
		ev.Limit = true
	}
	if ev.Limit && ev.ResumeAt != 0 {
		e.Kind = KindLimit
	}
	if ev != (Event{}) {
		e.Event = &ev
	}
	return e
}

// EventWords describes an event without supplying missing times or counts.
func EventWords(e *Entry) string {
	text := e.Text
	if e.Kind == KindCompact {
		text = "Context compacted"
		if ev := e.Event; ev != nil && ev.Before != nil {
			text += ", " + itoa(*ev.Before)
			if ev.After != nil {
				text += " to " + itoa(*ev.After)
			}
			text += " tokens"
		}
		if e.Text != "" {
			text += "\n" + e.Text
		}
	}
	if ev := e.Event; ev != nil {
		if ev.ResumeAt > 0 {
			text += "\nResumes at " + time.UnixMilli(ev.ResumeAt).UTC().Format("15:04 UTC, 2 Jan") + "."
		}
		if ev.Next != "" {
			text += "\n" + ev.Next
		}
	}
	return strings.TrimSpace(text)
}

func toolDetails(e *Entry, name string, a jobj) {
	switch ToolAction(name, false) {
	case ActionQuestion:
		questions := a.list("questions")
		if len(questions) == 0 {
			questions = []any{map[string]any(a)}
		}
		for _, v := range questions[:min(len(questions), 16)] {
			q := asObj(v)
			x := Exchange{ID: q.str("id"), Question: q.str("question", "prompt")}
			if x.Question == "" {
				continue
			}
			for _, o := range q.list("options") {
				label, _ := o.(string)
				if label = cmp.Or(label, asObj(o).str("label", "value")); label != "" {
					x.Options = append(x.Options, label)
				}
				if len(x.Options) == 16 {
					break
				}
			}
			e.Questions = append(e.Questions, x)
		}
		if len(e.Questions) > 0 {
			e.raw.target = e.Questions[0].Question
		}
	case ActionHelper:
		e.Helper = &Helper{Name: a.str("name", "task_name", "nickname", "subagent_type", "agent_type")}
		e.raw.target = cmp.Or(a.str("description", "task_name", "objective", "prompt", "message"), e.raw.target)
	case ActionWait:
		e.raw.target = a.str("target", "task_id", "agent_id", "name")
		if ids := a.list("ids"); len(ids) > 0 {
			e.raw.target = plural.CountAs(len(ids), "helper", "helpers")
		}
	case ActionWeb:
		e.raw.target = a.str("url", "URL", "query", "Query", "search_term", "search_query")
		if queries := a.list("queries"); len(queries) > 0 && e.raw.target == "" {
			e.raw.target, _ = queries[0].(string)
		}
	case ActionSearch:
		e.raw.target = cmp.Or(a.str("pattern", "query", "search_term"), e.raw.target)
	}
}

func answers(values jobj) []Exchange {
	var out []Exchange
	for k, v := range values {
		answer, _ := v.(string)
		for _, s := range asObj(v).list("answers") {
			if a, ok := s.(string); ok {
				answer += a + "\n"
			}
		}
		if answer != "" {
			out = append(out, Exchange{ID: k, Answer: strings.TrimSpace(answer)})
		}
		if len(out) == 16 {
			break
		}
	}
	sortx.SortFunc(out, func(a, b Exchange) int { return strings.Compare(a.ID, b.ID) })
	return out
}

func (r *reader) cleanDetails(e *Entry) {
	clean := func(s string) string { v, _ := r.clean(oneLine(s), targetMax); return v }
	if ev := e.Event; ev != nil {
		ev.Next = clean(ev.Next)
	}
	if h := e.Helper; h != nil {
		h.ID, h.Name, h.LastStep, h.State = clean(h.ID), clean(h.Name), clean(h.LastStep), clean(h.State)
	}
	for i := range e.Questions {
		x := &e.Questions[i]
		x.ID, x.Question, x.Answer = clean(x.ID), clean(x.Question), clean(x.Answer)
		for j := range x.Options {
			x.Options[j] = clean(x.Options[j])
		}
	}
}

// JoinResult pairs a call with its result. They can arrive on different pages.
func JoinResult(call Entry, result *Entry) Entry {
	if result == nil {
		return call
	}
	if result.Kind == KindToolResult && result.Status != "" {
		call.Status = result.Status
	}
	call.Created = call.Created || result.Created
	if result.Diff != nil && (call.Diff == nil || call.Diff.File == result.Diff.File) {
		call.Diff = result.Diff
	}
	if len(call.Questions) > 0 && result.Status == StatusOK {
		call.Questions = slices.Clone(call.Questions)
		for i := range call.Questions {
			x := &call.Questions[i]
			for _, a := range result.Questions {
				if a.ID == x.Question || x.ID != "" && a.ID == x.ID {
					x.Answer = a.Answer
					break
				}
			}
		}
	}
	if ToolAction(call.Tool, false) == ActionHelper {
		h := mergeHelper(call.Helper, result.Helper)
		if h.DurationMS == 0 && call.At > 0 && result.At > call.At && (h.State == "completed" || h.State == "failed" || h.State == "errored") {
			h.DurationMS = result.At - call.At
		}
		call.Helper = h
	}
	return call
}

// HelperLog joins a helper's updates to its original call. A later wait can
// have its own tool ID while still naming the same helper.
type HelperLog struct {
	owner  map[string]string
	latest map[string]Entry
}

// Record takes one entry in transcript order and returns the affected call ID.
func (log *HelperLog) Record(e *Entry) string {
	if e.Helper == nil || (e.Kind != KindHelper && e.Kind != KindToolResult) {
		return ""
	}
	if log.owner == nil {
		log.owner = map[string]string{}
		log.latest = map[string]Entry{}
	}
	key := e.ToolID
	if id := e.Helper.ID; id != "" {
		if call := log.owner[id]; call != "" {
			key = call
		} else if key != "" {
			log.owner[id] = key
		}
	}
	if key == "" {
		return ""
	}
	prev := log.latest[key]
	merged := mergeHelper(prev.Helper, e.Helper)
	log.latest[key] = Entry{ID: e.ID, Kind: KindHelper, Helper: merged, At: e.At}
	return key
}

// Apply adds the latest recorded state to a helper call.
func (log *HelperLog) Apply(call Entry) Entry {
	if progress, ok := log.latest[call.ToolID]; ok {
		return JoinResult(call, &progress)
	}
	return call
}

func mergeHelper(base, update *Helper) *Helper {
	h := Helper{}
	if base != nil {
		h = *base
	}
	if u := update; u != nil {
		h.Name, h.ID, h.State = cmp.Or(u.Name, h.Name), cmp.Or(u.ID, h.ID), cmp.Or(u.State, h.State)
		h.LastStep, h.Steps, h.DurationMS = cmp.Or(u.LastStep, h.LastStep), max(h.Steps, u.Steps), cmp.Or(u.DurationMS, h.DurationMS)
	}
	return &h
}
