package phone

import (
	"strings"
	"time"

	"github.com/Gaurav-Gosain/tuios/internal/appui"
	"github.com/Gaurav-Gosain/tuios/internal/transcriptview"
)

type said struct{ verb, object string }

func (w said) String() string { return strings.TrimSpace(w.verb + " " + w.object) }

func stepsSaid(steps []appui.Step, when transcriptview.StepTime) said {
	if verb, object, _ := transcriptview.GroupParts(steps); verb != "" {
		return said{verb, oneLine(object, 240)}
	}
	verb, object := transcriptview.StepParts(&steps[0].Entry, when)
	return said{verb, oneLine(object, 240)}
}

func stepsResult(steps []appui.Step) string {
	if len(steps) > 1 {
		_, _, result := transcriptview.GroupParts(steps)
		return result
	}
	return transcriptview.StepResult(&steps[0].Entry, steps[0].Result)
}

func changedResult(steps []appui.Step) string {
	_, added, removed := changedFiles(steps)
	return transcriptview.StepResult(&appui.Entry{Kind: transcriptview.KindToolCall, Status: transcriptview.StatusOK, Diff: &transcriptview.Diff{Added: added, Removed: removed}}, nil)
}

func workSaid(w *turnWork, now time.Time) said {
	label, result := transcriptview.TurnParts(&w.turn, now.UnixMilli())
	return said{label, result}
}

func firstError(st *appui.Step) string {
	if st.Result == nil {
		return ""
	}
	return oneLine(transcriptview.FailureLine(st.Result.Text), 200)
}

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
