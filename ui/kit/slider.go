package kit

import (
	"math"
	"strconv"

	"tuios.dev/cell"
	"tuios.dev/ui"
	"tuios.dev/ui/hit"
	"tuios.dev/ui/token"
)

var (
	sliderTrack = ui.DefineSlot("slider.track", ui.Spec{Fg: ui.Border, Bg: ui.Fill})
	sliderFill  = ui.DefineSlot("slider.fill", ui.Spec{Fg: ui.Text, Bg: ui.Fill, Tone: ui.Accent})
	sliderThumb = ui.DefineSlot("slider.thumb", ui.Spec{Fg: ui.Text, Bg: ui.Fill, Tone: ui.Accent})
	sliderFocus = ui.DefineSlot("slider.thumb.focused", ui.Spec{Fg: ui.Ring, Bg: ui.Fill, Attrs: cell.Bold})
	sliderValue = ui.DefineSlot("slider.value", ui.Spec{Fg: ui.Ink, Bg: ui.Fill})
)

// Slider picks a number between Min and Max on a track. Left and right
// move it by Step, page up and page down by ten steps, home and end to the
// ends. A press on the track jumps there, and a drag follows the pointer.
// The wheel over the track moves it by Step.
type Slider struct {
	// ID is the hit id of the track.
	ID hit.ID
	// Min and Max are the ends. Max at or below Min draws an empty track.
	Min, Max float64
	// Step is the smallest move. Zero means a hundredth of the range.
	Step float64
	// Value is the current number. Update keeps it in range and on a step.
	Value float64
	// Format draws the value at the right end. Nil draws no value.
	Format func(float64) string
	// Focused draws the thumb in the focus colour.
	Focused bool
	// Disabled draws the slider faint and ignores input.
	Disabled bool
	// Name is the ref an agent reads the slider by.
	Name string

	track   cell.Rect
	drag    bool
	fmtOK   bool
	fmtVal  float64
	fmtMin  float64
	fmtMax  float64
	fmtText string
	fmtW    int
}

func (s *Slider) step() float64 {
	if s.Step > 0 {
		return s.Step
	}
	return (s.Max - s.Min) / 100
}

func (s *Slider) set(v float64) ui.Action {
	if s.Max <= s.Min {
		return ui.Action{Kind: ui.Handled}
	}
	st := s.step()
	v = s.Min + math.Round((v-s.Min)/st)*st
	v = min(max(v, s.Min), s.Max)
	if v == s.Value {
		return ui.Action{Kind: ui.Handled}
	}
	s.Value = v
	return ui.Action{Kind: ui.Change, Text: s.text()}
}

func (s *Slider) text() string {
	if s.Format == nil {
		return strconv.FormatFloat(s.Value, 'f', -1, 64)
	}
	return s.Format(s.Value)
}

func (s *Slider) at(x int) float64 {
	if s.track.W <= 1 {
		return s.Min
	}
	k := float64(x-s.track.X) / float64(s.track.W-1)
	return s.Min + min(max(k, 0), 1)*(s.Max-s.Min)
}

// Update handles one event. Change carries the value in Text, formatted
// by Format when it is set.
func (s *Slider) Update(ev ui.Event) ui.Action {
	if s.Disabled {
		return ui.Action{}
	}
	switch ev.Kind {
	case ui.KeyEvent:
		switch ev.Key {
		case "right", "l", "up":
			return s.set(s.Value + s.step())
		case "left", "h", "down":
			return s.set(s.Value - s.step())
		case "pgup":
			return s.set(s.Value + 10*s.step())
		case "pgdown":
			return s.set(s.Value - 10*s.step())
		case "home":
			return s.set(s.Min)
		case "end":
			return s.set(s.Max)
		}
	case ui.MouseEvent:
		m := ev.Mouse
		over := inside(cell.Rect{X: s.track.X - 1, Y: s.track.Y, W: s.track.W + 2, H: 1}, m.X, m.Y)
		switch {
		case m.Action == ui.Press && m.Button == ui.Left && over:
			s.drag = true
			s.set(s.at(m.X))
			return ui.Action{Kind: ui.Change, Text: s.text()}
		case m.Action == ui.Motion && s.drag:
			return s.set(s.at(m.X))
		case m.Action == ui.Release && s.drag:
			s.drag = false
			return ui.Action{Kind: ui.Handled}
		case m.Action == ui.Wheel && over:
			switch m.Button {
			case ui.WheelUp, ui.WheelRight:
				return s.set(s.Value + s.step())
			case ui.WheelDown, ui.WheelLeft:
				return s.set(s.Value - s.step())
			}
		}
	}
	return ui.Action{}
}

// Draw draws the track on the first row of r. When Format is set, the
// value goes at the right, in room for the wider of the two ends, so
// sliders in a column line up.
func (s *Slider) Draw(f *ui.Frame, r cell.Rect) {
	r.H = 1
	var st token.State
	if s.Disabled {
		st = token.Disabled
	}
	tw := r.W
	if s.Format != nil {
		if !s.fmtOK || s.Value != s.fmtVal || s.Min != s.fmtMin || s.Max != s.fmtMax {
			label := s.Format(s.Value)
			s.fmtW = max(ui.Width(label), ui.Width(s.Format(s.Min)), ui.Width(s.Format(s.Max)))
			s.fmtText = label
			s.fmtVal, s.fmtMin, s.fmtMax, s.fmtOK = s.Value, s.Min, s.Max, true
		}
		n := f.TextR(r.X+r.W, r.Y, s.fmtText, f.Style(sliderValue, st))
		if s.Focused && !s.Disabled {
			focusRing(f, cell.Rect{X: r.X + r.W - n, Y: r.Y, W: n, H: 1})
		}
		tw = r.W - s.fmtW - 2
	}
	tw = max(tw, 2)
	s.track = cell.Rect{X: r.X, Y: r.Y, W: tw, H: 1}
	f.Region(hit.Region{Rect: s.track, ID: s.ID, Kind: hit.Area, Cursor: hit.CursorPointer, Focusable: !s.Disabled})
	k := 0.0
	if s.Max > s.Min {
		k = min(max((s.Value-s.Min)/(s.Max-s.Min), 0), 1)
	}
	thumb := r.X + int(k*float64(tw-1)+0.5)
	fill, track := f.Style(sliderFill, st), f.Style(sliderTrack, st)
	if s.Disabled {
		fill = track
	}
	for x := r.X; x < r.X+tw; x++ {
		c := track
		if x < thumb {
			c = fill
		}
		f.Set(x, r.Y, f.Glyph.Thin, c)
	}
	ts := sliderThumb
	if s.Focused && !s.Disabled {
		ts = sliderFocus
	}
	mark := '\uf111'
	if f.Glyph != &ui.NerdGlyphs {
		mark = 'O'
	}
	f.Set(thumb, r.Y, mark, f.Style(ts, st))
	if f.Reporting() {
		nd := ui.Node{ID: s.ID, Name: s.Name, Kind: "slider", Label: s.Name, Value: s.text(), Rect: s.track, Acts: ui.CanSelect, Cursor: -1, Prev: "left", Next: "right"}
		if s.Focused {
			nd.Flags |= ui.NodeFocused
		}
		if s.Disabled {
			nd.Flags |= ui.NodeDisabled
			nd.Acts = 0
		}
		f.Report(&nd)
	}
}
