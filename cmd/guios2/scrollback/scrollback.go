// Package scrollback provides a modal scrollback browser that fetches full
// terminal history from the daemon via capture-pane, filters lines live, and
// copies output to the clipboard.
package scrollback

import (
	"encoding/json"
	"fmt"
	"strconv"
	"strings"

	s "github.com/Gaurav-Gosain/mygo/v2/style"
	"github.com/Gaurav-Gosain/mygo/v2/ui"

	"github.com/Gaurav-Gosain/tuios/cmd/guios2/theme"
)

// Options connects the scrollback browser to the daemon store and notifications.
type Options struct {
	Capture func(session, pane string, commands, lines int, done func(json.RawMessage, error))
	Notify  func(text string)
	Mono    string
}

// Line is one numbered line of captured scrollback.
type Line struct {
	Num  int
	Text string
}

// Browser holds the live state of the scrollback modal.
type Browser struct {
	o       Options
	ctx     *ui.Context
	Open    *ui.Signal[bool]
	Title   *ui.Signal[string]
	Session *ui.Signal[string]
	Pane    *ui.Signal[string]
	Query   *ui.Signal[string]
	Lines   *ui.Signal[[]Line]
	Loading *ui.Signal[bool]
	Err     *ui.Signal[string]
}

// New creates a closed scrollback browser.
func New(o Options) *Browser {
	if o.Mono == "" {
		o.Mono = "JetBrainsMono Nerd Font Mono"
	}
	return &Browser{
		o:       o,
		Open:    ui.NewSignal(false),
		Title:   ui.NewSignal(""),
		Session: ui.NewSignal(""),
		Pane:    ui.NewSignal(""),
		Query:   ui.NewSignal(""),
		Lines:   ui.NewSignalFunc[[]Line](nil, func(a, b []Line) bool { return false }),
		Loading: ui.NewSignal(false),
		Err:     ui.NewSignal(""),
	}
}

// Show opens the browser for session/pane and loads up to 5000 lines of
// scrollback history.
func (b *Browser) Show(session, pane, title string) {
	if title == "" {
		title = pane
	}
	b.Session.Set(session)
	b.Pane.Set(pane)
	b.Title.Set(title)
	b.Query.Set("")
	b.Open.Set(true)
	b.Reload()
}

// Close hides the scrollback modal.
func (b *Browser) Close() {
	b.Open.Set(false)
}

// Reload fetches fresh scrollback from the daemon for the current pane.
func (b *Browser) Reload() {
	if b.o.Capture == nil {
		b.Err.Set("Scrollback capture is not connected.")
		return
	}
	sess := b.Session.Peek()
	pane := b.Pane.Peek()
	if sess == "" || pane == "" {
		b.Err.Set("No pane is selected.")
		return
	}
	ctx := b.ctx
	b.Loading.Set(true)
	b.Err.Set("")
	b.o.Capture(sess, pane, 200, 5000, func(raw json.RawMessage, err error) {
		apply := func() {
			b.Loading.Set(false)
			if err != nil {
				b.Err.Set(err.Error())
				b.Lines.Set(nil)
				return
			}
			b.Err.Set("")
			b.Lines.Set(ParseLines(raw))
		}
		if ctx != nil {
			ctx.Post(apply)
			return
		}
		apply()
	})
}

// ParseLines extracts numbered lines from a capture-pane JSON payload.
func ParseLines(raw json.RawMessage) []Line {
	var env struct {
		Content string `json:"content"`
		Text    string `json:"text"`
	}
	text := ""
	if err := json.Unmarshal(raw, &env); err == nil {
		text = env.Content
		if text == "" {
			text = env.Text
		}
	}
	if text == "" && len(raw) > 0 && raw[0] != '{' {
		text = string(raw)
	}
	if text == "" {
		return nil
	}
	text = strings.ReplaceAll(text, "\r\n", "\n")
	rawLines := strings.Split(text, "\n")
	for len(rawLines) > 0 && rawLines[len(rawLines)-1] == "" {
		rawLines = rawLines[:len(rawLines)-1]
	}
	out := make([]Line, len(rawLines))
	for i, l := range rawLines {
		out[i] = Line{Num: i + 1, Text: l}
	}
	return out
}

// Filtered returns the lines matching Query (case-insensitive substring).
func (b *Browser) Filtered() []Line {
	lines := b.Lines.Get()
	q := strings.ToLower(strings.TrimSpace(b.Query.Get()))
	if q == "" {
		return lines
	}
	out := make([]Line, 0, len(lines))
	for _, l := range lines {
		if strings.Contains(strings.ToLower(l.Text), q) {
			out = append(out, l)
		}
	}
	return out
}

// FilteredText joins all currently visible lines with newlines.
func (b *Browser) FilteredText() string {
	lines := b.Filtered()
	parts := make([]string, len(lines))
	for i, l := range lines {
		parts[i] = l.Text
	}
	return strings.Join(parts, "\n")
}

// View renders the scrollback overlay when open.
func (b *Browser) View() {
	b.ctx = ui.Current()
	ui.Show(b.Open.Get, func() {
		ui.Box().Style(s.Position(s.Absolute), s.Left(0), s.Top(0), s.Right(0), s.Bottom(0),
			s.Background(s.RGBA(0, 0, 0, 0.56)), s.Align(s.Center), s.Justify(s.Center), s.ZIndex(42)).
			OnKey(func(ev ui.KeyEvent) bool {
				if ev.Mods == 0 && ev.Key == ui.KeyEscape {
					b.Close()
					return true
				}
				return false
			}).
			Children(func() {
				ui.Column().Style(s.Width(s.Percent(84)), s.Height(s.Percent(82)), s.MaxWidth(1160), s.MaxHeight(780),
					s.Radius(theme.PaneRadius), s.Background(theme.Pane), s.BorderWidth(1), s.BorderColor(theme.Line2),
					s.Overflow(s.Clip)).Label("Scrollback browser").Children(func() {
					b.header()
					b.body()
				})
			})
	})
}

func (b *Browser) header() {
	ui.Row().Style(s.Direction(s.Horizontal), s.Height(46), s.Padding(0, 14), s.Gap(8), s.Align(s.Center),
		s.Background(theme.PaneHdr), s.BorderWidth(0, 0, 1, 0), s.BorderColor(theme.Line), s.NoShrink(true)).Children(func() {
		ui.Text(func() string {
			t := b.Title.Get()
			if t == "" {
				return "Scrollback"
			}
			return "Scrollback · " + t
		}).Style(s.FontSize(13.5), s.FontWeight(s.Semibold), s.TextColor(theme.Text), s.NoShrink(true))
		ui.TextInputBase(b.Query).Placeholder("Search scrollback…").
			Style(s.Grow(1), s.MinWidth(0), s.Height(28), s.Padding(0, 10), s.Radius(6),
				s.Background(theme.Well), s.BorderWidth(1), s.BorderColor(theme.Line2),
				s.FontSize(12.5), s.TextColor(theme.Text))
		ui.Text(func() string {
			all := b.Lines.Get()
			vis := b.Filtered()
			if strings.TrimSpace(b.Query.Get()) == "" {
				return fmt.Sprintf("%d lines", len(all))
			}
			return fmt.Sprintf("%d / %d", len(vis), len(all))
		}).Style(s.FontSize(12), s.TextColor(theme.Text3), s.NoShrink(true))
		ui.ButtonBase().Style(btnStyle, s.Background(theme.Fill), s.BorderColor(theme.Line2), s.TextColor(theme.Text)).
			Label("Copy scrollback").
			OnClick(func() {
				text := b.FilteredText()
				if b.ctx != nil {
					b.ctx.WriteClipboard(text)
				}
				if b.o.Notify != nil {
					b.o.Notify("Copied scrollback.")
				}
			}).Children(func() { ui.Text("Copy") })
		ui.ButtonBase().Style(btnStyle, s.Background(theme.Fill), s.BorderColor(theme.Line2), s.TextColor(theme.Text)).
			Label("Refresh scrollback").OnClick(b.Reload).
			Children(func() { ui.Text("Refresh") })
		ui.ButtonBase().Style(btnStyle, s.Background(theme.Fill), s.BorderColor(theme.Line2), s.TextColor(theme.Text2)).
			Label("Close scrollback").OnClick(b.Close).
			Children(func() { ui.Text("Close") })
	})
}

func (b *Browser) body() {
	ui.ScrollView().Style(s.Grow(1), s.Width(s.Fill), s.MinHeight(0), s.Background(theme.Well)).Children(func() {
		ui.Dynamic(func() {
			if b.Loading.Get() {
				ui.Column().Style(s.Padding(28), s.Align(s.Center), s.Gap(8)).Children(func() {
					ui.Spinner()
					ui.Text("Loading scrollback…").Style(s.FontSize(13), s.TextColor(theme.Text3))
				})
				return
			}
			if errMsg := b.Err.Get(); errMsg != "" {
				ui.Text(errMsg).Style(s.Padding(20), s.FontSize(13), s.TextColor(theme.Err))
				return
			}
			vis := b.Filtered()
			if len(vis) == 0 {
				ui.Text("No matching scrollback lines.").Style(s.Padding(24), s.FontSize(13), s.TextColor(theme.Text3))
				return
			}
			ui.Column().Style(s.Padding(10, 14), s.Gap(1), s.Width(s.Fill)).Children(func() {
				for _, ln := range vis {
					ui.Row().Style(s.Direction(s.Horizontal), s.Gap(10), s.Width(s.Fill), s.Align(s.Start)).Children(func() {
						ui.Text(strconv.Itoa(ln.Num)).Style(s.Width(44), s.Font(b.o.Mono), s.FontSize(11.5),
							s.TextColor(theme.Text4), s.NoShrink(true))
						ui.Text(ln.Text).Style(s.Font(b.o.Mono), s.FontSize(12), s.LineHeight(1.4),
							s.TextColor(theme.Text), s.Grow(1), s.MinWidth(0))
					})
				}
			})
		})
	})
}

var btnStyle = s.Of(
	s.Height(28), s.Padding(0, 10), s.Radius(6),
	s.BorderWidth(1), s.FontSize(12), s.FontWeight(s.Medium),
	s.Align(s.Center), s.Justify(s.Center), s.Cursor(s.CursorPointer), s.NoShrink(true),
)
