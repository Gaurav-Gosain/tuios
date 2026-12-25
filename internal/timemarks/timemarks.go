// Package timemarks turns the time marks of a pane (OSC 133 command marks
// and agent turn marks, each with the time the daemon recorded it) into the
// labels the time marks view and tuios time-marks show.
package timemarks

import (
	"fmt"
	"strconv"
	"time"

	"github.com/Gaurav-Gosain/tuios/internal/sortx"
	"tuios.dev/vt"
)

// Mark is one mark as the time-marks verb returns it.
type Mark struct {
	Type string `json:"type"`
	Row  int    `json:"row"`
	At   int64  `json:"at"`
	Exit *int   `json:"exit,omitempty"`
}

// Label is the text shown on one row of a pane.
type Label struct {
	Row  int
	At   int64
	Text string
}

// Labels turns marks into labels. A shell command gets one label on its
// prompt line: the time it started, how long it ran and its exit code. A
// prompt where no command ran gets none. An agent turn gets a label where it
// started and one where it finished. shift is added to every row. A client
// uses it to move daemon rows to its own rows, as it may hold less scrollback.
func Labels(marks []Mark, shift int) []Label {
	var out []Label
	prompt, started, running := -1, int64(0), -1
	var turnAt int64
	for _, mk := range marks {
		switch vt.SemanticMarkerType(firstByte(mk.Type)) {
		case vt.MarkerPromptStart:
			prompt, started, running = mk.Row, 0, -1
		case vt.MarkerCommandExecuted:
			if prompt < 0 {
				prompt = mk.Row
			}
			started, running = mk.At, len(out)
			out = append(out, Label{Row: prompt + shift, At: mk.At, Text: Clock(mk.At) + " · running"})
		case vt.MarkerCommandFinished:
			if prompt < 0 || started == 0 || running < 0 {
				continue
			}
			text := Clock(started) + " · " + Span(time.Duration(mk.At-started)*time.Millisecond)
			if mk.Exit != nil {
				text += " · exit " + strconv.Itoa(*mk.Exit)
			}
			out[running].Text = text
			prompt, started, running = -1, 0, -1
		case vt.MarkerAgentPrompt:
			turnAt = mk.At
			out = append(out, Label{Row: mk.Row + shift, At: mk.At, Text: Clock(mk.At) + " · prompt"})
		case vt.MarkerAgentDone:
			text := Clock(mk.At) + " · done"
			if turnAt > 0 && mk.At >= turnAt {
				text += " · " + Span(time.Duration(mk.At-turnAt)*time.Millisecond)
			}
			turnAt = 0
			out = append(out, Label{Row: mk.Row + shift, At: mk.At, Text: text})
		}
	}
	sortx.SortStableFunc(out, func(a, b Label) int { return a.Row - b.Row })
	kept := out[:0]
	for _, l := range out {
		if l.Row < 0 {
			continue
		}
		if n := len(kept); n > 0 && kept[n-1].Row == l.Row {
			if l.At >= kept[n-1].At {
				kept[n-1] = l
			}
			continue
		}
		kept = append(kept, l)
	}
	return kept
}

// FromMarkers turns an emulator's markers into Marks.
func FromMarkers(all []vt.SemanticMarker) []Mark {
	out := make([]Mark, 0, len(all))
	for _, m := range all {
		r := Mark{Type: string(rune(m.Type)), Row: m.AbsLine, At: m.At}
		if m.Type == vt.MarkerCommandFinished && m.ExitCode >= 0 {
			exit := m.ExitCode
			r.Exit = &exit
		}
		out = append(out, r)
	}
	return out
}

func firstByte(s string) byte {
	if s == "" {
		return 0
	}
	return s[0]
}

// Clock is the time of day of a unix millisecond time, as 15:04:05.
func Clock(atMilli int64) string {
	return time.UnixMilli(atMilli).Format("15:04:05")
}

// Span is a short duration: 2.3s, 42s, 3m 12s, 1h 4m.
func Span(d time.Duration) string {
	switch {
	case d < 0:
		return "0s"
	case d < 10*time.Second:
		return strconv.FormatFloat(d.Seconds(), 'f', 1, 64) + "s"
	case d < time.Minute:
		return strconv.Itoa(int(d.Seconds())) + "s"
	case d < time.Hour:
		return fmt.Sprintf("%dm %ds", int(d.Minutes()), int(d.Seconds())%60)
	default:
		return fmt.Sprintf("%dh %dm", int(d.Hours()), int(d.Minutes())%60)
	}
}

// Full is the date and time with how long ago it was:
// "Wed 10 Dec 14:32:05 (3 min ago)".
func Full(atMilli int64, now time.Time) string {
	at := time.UnixMilli(atMilli)
	return at.Format("Mon 2 Jan 15:04:05") + " (" + ago(now.Sub(at)) + ")"
}

func ago(d time.Duration) string {
	switch {
	case d < time.Minute:
		return "just now"
	case d < time.Hour:
		return strconv.Itoa(int(d.Minutes())) + " min ago"
	case d < 48*time.Hour:
		return strconv.Itoa(int(d.Hours())) + " h ago"
	default:
		return strconv.Itoa(int(d.Hours()/24)) + " days ago"
	}
}
