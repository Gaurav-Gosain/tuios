package app

import (
	"io"
	"strings"
	"testing"
	"time"

	bt "charm.land/bubbletea/v2"

	"tuios.dev/ui"
	"tuios.dev/ui/hit"
	"tuios.dev/ui/uitest"
)

// TestMediaViewerTakesTheWheel turns the wheel over the image viewer on a
// media page that scrolls. The viewer must zoom, and the page must stay put.
//
// NEGATIVE CONTROL: with the page scroll handling the wheel before the
// panels, the page scrolls and the readout still shows the fit.
func TestMediaViewerTakesTheWheel(t *testing.T) {
	ti := ThemeIndex("tokyonight")
	m := New(120, 30)
	m.Show(PageIndex("media"), ti, 0)
	h := uitest.New(m.UI(), 120, 30, Fitted(ti, 0))
	h.Now = ShotTime
	h.Draw()
	r, ok := h.Part(hit.Key("gallery.viewer"))
	if !ok {
		t.Fatalf("the media page shows no image viewer:\n%s", h.Text())
	}
	if !strings.Contains(h.Screen()[r.Rect.Y+r.Rect.H-2], "Fit") {
		t.Fatalf("the viewer does not start at the fit:\n%s", h.Text())
	}
	x, y := r.Rect.X+r.Rect.W/2, r.Rect.Y+r.Rect.H/2
	for range 3 {
		h.Wheel(x, y, -1)
	}
	h.Advance(time.Second)
	after, ok := h.Part(hit.Key("gallery.viewer"))
	if !ok || after.Rect != r.Rect {
		t.Fatalf("ASSERTION: the wheel over the viewer moved the page: %+v, was %+v", after.Rect, r.Rect)
	}
	if row := h.Screen()[r.Rect.Y+r.Rect.H-2]; strings.Contains(row, "Fit") || !strings.Contains(row, "%") {
		t.Fatalf("ASSERTION: the wheel over the viewer did not zoom it: %q", strings.TrimSpace(row))
	}
}

type fallbackRun struct {
	*Model
	reply bt.Msg
	other int
	begun time.Time
	at    time.Duration
	stop  time.Duration
}

type fallbackStop struct{}

func blocks(m *Model) (n int) {
	for _, r := range m.View().Content {
		if strings.ContainsRune("▀▄▌▐▖▗▘▝▚▞▙▛▜▟", r) {
			n++
		}
	}
	return n
}

func (r *fallbackRun) Init() bt.Cmd {
	r.begun = time.Now()
	cmds := []bt.Cmd{r.Model.Init(), bt.Tick(r.stop, func(time.Time) bt.Msg { return fallbackStop{} })}
	if r.reply != nil {
		cmds = append(cmds, func() bt.Msg { return r.reply })
	}
	return bt.Batch(cmds...)
}

func (r *fallbackRun) Update(msg bt.Msg) (bt.Model, bt.Cmd) {
	if _, ok := msg.(fallbackStop); ok {
		return r, bt.Quit
	}
	if _, ok := msg.(bt.ImageSupportMsg); ok && r.reply == nil {
		return r, nil
	}
	_, cmd := r.Model.Update(msg)
	if r.at == 0 && blocks(r.Model) > r.other+200 {
		r.at = time.Since(r.begun)
	}
	return r, cmd
}

// TestTerminalWithoutPixelsShowsBlockPictures opens the media page on a
// terminal that says it has no pictures, and on one that never replies. The
// first gets block pictures at the reply. The second gets the empty places
// and then block pictures after picturesWait. Bubble Tea's own answer for it is
// held back, as it comes later than that.
func TestTerminalWithoutPixelsShowsBlockPictures(t *testing.T) {
	t.Setenv("TMUX", "")
	pixels := New(120, 40)
	pixels.Open("media")
	pixels.Update(bt.ImageSupportMsg{Protocol: bt.ImageProtocolKitty, CellWidth: 10, CellHeight: 20})
	for _, c := range []struct {
		name  string
		reply bt.Msg
		from  time.Duration
	}{
		{"no pixels", bt.ImageSupportMsg{Protocol: bt.ImageProtocolHalfBlocks, CellWidth: 10, CellHeight: 20}, 0},
		{"no reply", nil, picturesWait},
	} {
		t.Run(c.name, func(t *testing.T) {
			m := New(120, 40)
			m.Open("media")
			r := &fallbackRun{Model: m, reply: c.reply, other: blocks(pixels), stop: 900 * time.Millisecond}
			p := bt.NewProgram(r, bt.WithInput(nil), bt.WithOutput(io.Discard), bt.WithWindowSize(120, 40),
				bt.WithEnvironment([]string{"TERM=xterm-256color", "COLORTERM=truecolor"}))
			if _, err := p.Run(); err != nil {
				t.Fatal(err)
			}
			if r.at == 0 {
				t.Fatal("ASSERTION: the page shows no block pictures")
			}
			if r.at < c.from {
				t.Fatalf("ASSERTION: block pictures came after %v, want the empty places for %v first", r.at, c.from)
			}
			if m.host.Frame.Graphics != ui.GraphicsCells {
				t.Fatal("ASSERTION: the frame still waits for pixels")
			}
		})
	}
}
