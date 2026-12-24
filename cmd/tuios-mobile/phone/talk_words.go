package phone

import (
	"strings"
	"time"

	"github.com/Gaurav-Gosain/tuios/internal/appui"
	"github.com/Gaurav-Gosain/tuios/internal/transcriptview"
)

// This file is the only place where the app takes the words of a step from
// transcriptview. The terminal shows the same words.

// said is a text in two parts: the first tells what kind of thing happened, and
// the second to what.
type said struct{ verb, object string }

func (w said) String() string { return strings.TrimSpace(w.verb + " " + w.object) }

var longVerbs = []string{"Searched the web for ", "Searching the web for ", "Search the web for ", "Searched for ", "Searching for ", "Search for ", "Waited for ", "Waiting for ", "Asked you ", "Asking you ", "Started a helper ", "Starting a helper "}

func cutVerb(words string) said {
	for _, v := range longVerbs {
		if rest, ok := strings.CutPrefix(words, v); ok {
			return said{strings.TrimSpace(v), rest}
		}
	}
	verb, object, _ := strings.Cut(words, " ")
	return said{verb, object}
}

// stepsSaid are the words of equal steps in a row.
func stepsSaid(steps []appui.Step, when transcriptview.StepTime) said {
	st := &steps[0]
	w := cutVerb(oneLine(transcriptview.StepWords(&st.Entry, when), 240))
	n := len(steps)
	switch {
	case st.Kind == transcriptview.KindThinking || n == 1:
	case stepAction(st) == transcriptview.ActionRead:
		w = cutVerb((&appui.Block{Steps: steps}).Summary())
	default:
		w.object += ", " + itoa(n) + " times"
	}
	return w
}

// stepsResult is what the steps gave, short enough for the end of their line.
func stepsResult(steps []appui.Step) string {
	if len(steps) == 1 {
		return transcriptview.StepResult(&steps[0].Entry, steps[0].Result)
	}
	if steps[0].Diff == nil {
		return ""
	}
	return changedResult(steps)
}

// changedResult is how many lines the steps added and removed.
func changedResult(steps []appui.Step) string {
	_, added, removed := changedFiles(steps)
	return transcriptview.StepResult(&appui.Entry{Kind: transcriptview.KindToolCall, Status: transcriptview.StatusOK, Diff: &transcriptview.Diff{Added: added, Removed: removed}}, nil)
}

// workSaid are the words of a whole turn.
func workSaid(w *turnWork, now time.Time) said {
	sum := (&appui.Block{Steps: w.steps}).Summary()
	end, verb := w.end, "Worked "
	if w.works {
		end, verb = now.UnixMilli(), "Working "
	}
	d := transcriptview.Duration(w.start, end)
	if d == "" {
		return said{sum, ""}
	}
	if w.works {
		return said{verb + d, plural(len(w.steps), "step", "steps")}
	}
	return said{verb + d, strings.ToLower(sum[:1]) + sum[1:]}
}

// firstError is the line that says why a step failed.
func firstError(st *appui.Step) string {
	if st.Result == nil {
		return ""
	}
	for l := range strings.Lines(transcriptview.FailureOutput(st.Result.Text)) {
		if l = strings.TrimSpace(l); l != "" {
			return oneLine(l, 200)
		}
	}
	return ""
}

// ended says how a command ended: "Exit 1 after 1.2 s".
func ended(st *appui.Step) string {
	r := st.Result
	if r == nil {
		return ""
	}
	out := ""
	if r.ExitCode != nil {
		out = "Exit " + itoa(*r.ExitCode)
	}
	ms := r.DurationMS
	if ms == 0 && st.At > 0 {
		ms = r.At - st.At
	}
	if d := transcriptview.Duration(1, 1+ms); d != "" {
		if out == "" {
			return "Took " + d
		}
		return out + " after " + d
	}
	return out
}
