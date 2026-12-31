// Package scrollback provides a modal scrollback browser that fetches full
// terminal history from the daemon via capture-pane, highlights search hits in
// place across thousands of rows, and copies output to the clipboard.
package scrollback

import (
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
	"time"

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
	o           Options
	ctx         *ui.Context
	Open        *ui.Signal[bool]
	Title       *ui.Signal[string]
	Session     *ui.Signal[string]
	Pane        *ui.Signal[string]
	Query       *ui.Signal[string]
	MatchesOnly *ui.Signal[bool]
	ActiveHit   *ui.Signal[int]
	Lines       *ui.Signal[[]Line]
	Loading     *ui.Signal[bool]
	Err         *ui.Signal[string]
	copied      *ui.Signal[bool]
	copiedSeq   uint64
	listEl      *ui.ListElement[int, int]
	pendingRow  int
}

// New creates a closed scrollback browser.
func New(o Options) *Browser {
	if o.Mono == "" {
		o.Mono = "JetBrainsMono Nerd Font Mono"
	}
	return &Browser{
		o:           o,
		Open:        ui.NewSignal(false),
		Title:       ui.NewSignal(""),
		Session:     ui.NewSignal(""),
		Pane:        ui.NewSignal(""),
		Query:       ui.NewSignal(""),
		MatchesOnly: ui.NewSignal(false),
		ActiveHit:   ui.NewSignal(0),
		Lines:       ui.NewSignalFunc[[]Line](nil, func(a, b []Line) bool { return false }),
		Loading:     ui.NewSignal(false),
		Err:         ui.NewSignal(""),
		copied:      ui.NewSignal(false),
		pendingRow:  -1,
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
	b.MatchesOnly.Set(false)
	b.ActiveHit.Set(-1)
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
		b.Err.Set("Scrollback is not connected. Select a live pane and try again.")
		return
	}
	sess := b.Session.Peek()
	pane := b.Pane.Peek()
	if sess == "" || pane == "" {
		b.Err.Set("No pane is selected. Focus a pane and open Scrollback again.")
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
			lines := ParseLines(raw)
			b.Lines.Set(lines)
			if strings.TrimSpace(b.Query.Peek()) != "" {
				b.JumpToLastHit()
			} else if len(lines) > 0 {
				b.ActiveHit.Set(-1)
				b.scrollToRow(len(lines) - 1)
			}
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

// HitCount counts total substring occurrences of Query across all lines.
func (b *Browser) HitCount() int {
	q := strings.ToLower(strings.TrimSpace(b.Query.Get()))
	if q == "" {
		return 0
	}
	total := 0
	for _, l := range b.Lines.Get() {
		total += strings.Count(strings.ToLower(l.Text), q)
	}
	return total
}

// HitRowIndices returns the 0-based indices into Lines that contain Query.
func (b *Browser) HitRowIndices() []int {
	q := strings.ToLower(strings.TrimSpace(b.Query.Get()))
	if q == "" {
		return nil
	}
	var idx []int
	for i, l := range b.Lines.Get() {
		if strings.Contains(strings.ToLower(l.Text), q) {
			idx = append(idx, i)
		}
	}
	return idx
}

// StepHit moves the active hit cursor forward or backward and scrolls to it.
func (b *Browser) StepHit(delta int) {
	hits := b.HitRowIndices()
	if len(hits) == 0 {
		return
	}
	cur := b.ActiveHit.Peek()
	next := (cur + delta) % len(hits)
	if next < 0 {
		next += len(hits)
	}
	b.ActiveHit.Set(next)
	b.scrollToRow(hits[next])
}

// JumpToFirstHit scrolls the virtualized list so the oldest hit is in view.
func (b *Browser) JumpToFirstHit() {
	hits := b.HitRowIndices()
	if len(hits) == 0 {
		b.ActiveHit.Set(-1)
		return
	}
	b.ActiveHit.Set(0)
	b.scrollToRow(hits[0])
}

// JumpToLastHit scrolls the virtualized list so the newest hit is in view,
// matching the terminal app's backward scrollback search.
func (b *Browser) JumpToLastHit() {
	hits := b.HitRowIndices()
	if len(hits) == 0 {
		b.ActiveHit.Set(-1)
		return
	}
	last := len(hits) - 1
	b.ActiveHit.Set(last)
	b.scrollToRow(hits[last])
}

func (b *Browser) scrollToRow(row int) {
	b.pendingRow = row
	if b.listEl != nil {
		b.listEl.ScrollTo(row, s.Center)
	}
}

// FilteredText joins all currently matching lines with newlines.
func (b *Browser) FilteredText() string {
	lines := b.Filtered()
	parts := make([]string, len(lines))
	for i, l := range lines {
		parts[i] = l.Text
	}
	return strings.Join(parts, "\n")
}

// HighlightSpans splits text into spans marking every case-insensitive match
// of query in place.
func HighlightSpans(text, query string, active bool) []ui.Span {
	q := strings.ToLower(strings.TrimSpace(query))
	if q == "" {
		return []ui.Span{{Text: text, Style: s.Of(s.TextColor(theme.Text()))}}
	}
	lower := strings.ToLower(text)
	if !strings.Contains(lower, q) {
		return []ui.Span{{Text: text, Style: s.Of(s.TextColor(theme.Text2()))}}
	}
	hitBg := theme.AccentSoft()
	hitFg := theme.AccentText()
	if active {
		hitBg = theme.Accent()
		hitFg = theme.AccentInk()
	}
	plain := s.Of(s.TextColor(theme.Text()))
	hit := s.Of(s.Background(hitBg), s.TextColor(hitFg), s.FontWeight(s.Semibold))
	var spans []ui.Span
	pos := 0
	for {
		idx := strings.Index(lower[pos:], q)
		if idx < 0 {
			if pos < len(text) {
				spans = append(spans, ui.Span{Text: text[pos:], Style: plain})
			}
			break
		}
		if idx > 0 {
			spans = append(spans, ui.Span{Text: text[pos : pos+idx], Style: plain})
		}
		end := pos + idx + len(q)
		if end > len(text) {
			end = len(text)
		}
		spans = append(spans, ui.Span{
			Text:  text[pos+idx : end],
			Style: hit,
		})
		pos = end
		if pos >= len(text) {
			break
		}
	}
	return spans
}

// View renders the scrollback overlay when open.
func (b *Browser) View() {
	b.ctx = ui.Current()
	ui.Watch(b.Query.Get, func(q, _ string) {
		if !b.Open.Peek() {
			return
		}
		if strings.TrimSpace(q) != "" {
			b.JumpToLastHit()
		} else {
			b.ActiveHit.Set(-1)
		}
	})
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
				ui.Column().Style(s.Width(s.Percent(86)), s.Height(s.Percent(84)), s.MaxWidth(1200), s.MaxHeight(800),
					s.Radius(theme.PaneRadius), s.Background(theme.Pane), s.BorderWidth(1), s.BorderColor(theme.Line2),
					s.Overflow(s.Clip), theme.MotionSheetStyle()).Label("Scrollback browser").Children(func() {
					b.header()
					b.body()
				})
			})
	})
}

func (b *Browser) header() {
	ui.Row().Style(s.Direction(s.Horizontal), s.Height(48), s.Padding(0, 14), s.Gap(8), s.Align(s.Center),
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
			all := len(b.Lines.Get())
			if strings.TrimSpace(b.Query.Get()) == "" {
				return fmt.Sprintf("%d lines", all)
			}
			hits := b.HitCount()
			if hits == 0 {
				return fmt.Sprintf("0 hits · %d lines", all)
			}
			ai := b.ActiveHit.Get()
			if ai < 0 || ai >= hits {
				return fmt.Sprintf("%d hits · %d lines", hits, all)
			}
			return fmt.Sprintf("%d / %d hits · %d lines", ai+1, hits, all)
		}).Style(s.FontSize(12), s.FontFeatures("tnum"), s.TextColor(theme.Text3), s.NoShrink(true))
		ui.Show(func() bool { return strings.TrimSpace(b.Query.Get()) != "" }, func() {
			ui.ButtonBase().Style(btnStyle, theme.ButtonHover(), s.Background(theme.Fill), s.BorderColor(theme.Line2), s.TextColor(theme.Text)).
				Label("Previous hit").OnClick(func() { b.StepHit(-1) }).
				Children(func() { ui.Text("Prev") })
			ui.ButtonBase().Style(btnStyle, theme.ButtonHover(), s.Background(theme.Fill), s.BorderColor(theme.Line2), s.TextColor(theme.Text)).
				Label("Next hit").OnClick(func() { b.StepHit(1) }).
				Children(func() { ui.Text("Next") })
			ui.ButtonBase().Style(btnStyle, theme.ButtonHover(), s.Background(func() s.Color {
				if b.MatchesOnly.Get() {
					return theme.AccentSoft()
				}
				return theme.Fill()
			}), s.BorderColor(theme.Line2), s.TextColor(func() s.Color {
				if b.MatchesOnly.Get() {
					return theme.AccentText()
				}
				return theme.Text()
			})).Label("Toggle matches only").
				OnClick(func() { b.MatchesOnly.Set(!b.MatchesOnly.Peek()) }).
				Children(func() { ui.Text("Matches only") })
		})
		ui.ButtonBase().Style(btnStyle, theme.ButtonHover(), theme.MotionColorStyle(),
			s.Background(func() s.Color {
				if b.copied.Get() {
					return theme.OkSoft()
				}
				return theme.Fill()
			}),
			s.BorderColor(func() s.Color {
				if b.copied.Get() {
					return theme.Ok()
				}
				return theme.Line2()
			}),
			s.TextColor(func() s.Color {
				if b.copied.Get() {
					return theme.Ok()
				}
				return theme.Text()
			})).
			Label("Copy scrollback").
			OnClick(func() {
				text := b.FilteredText()
				if b.ctx != nil {
					b.ctx.WriteClipboard(text)
				}
				b.copiedSeq++
				seq := b.copiedSeq
				b.copied.Set(true)
				ctx := b.ctx
				time.AfterFunc(1500*time.Millisecond, func() {
					reset := func() {
						if b.copiedSeq == seq {
							b.copied.Set(false)
						}
					}
					if ctx != nil {
						ctx.Post(reset)
						return
					}
					reset()
				})
				if b.o.Notify != nil {
					b.o.Notify("Copied scrollback.")
				}
			}).Children(func() {
			ui.Text(func() string {
				if b.copied.Get() {
					return "Copied"
				}
				return "Copy"
			})
		})
		ui.ButtonBase().Style(btnStyle, theme.ButtonHover(), s.Background(theme.Fill), s.BorderColor(theme.Line2), s.TextColor(theme.Text)).
			Label("Refresh scrollback").OnClick(b.Reload).
			Children(func() { ui.Text("Refresh") })
		ui.ButtonBase().Style(btnStyle, theme.ButtonHover(), s.Background(theme.Fill), s.BorderColor(theme.Line2), s.TextColor(theme.Text2)).
			Label("Close scrollback").OnClick(b.Close).
			Children(func() { ui.Text("Close") })
	})
}

func (b *Browser) body() {
	ui.Column().Style(s.Grow(1), s.Width(s.Fill), s.MinHeight(0), s.Background(theme.Well)).Children(func() {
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
			q := strings.TrimSpace(b.Query.Get())
			only := b.MatchesOnly.Get()
			rows := b.Lines.Get()
			if only && q != "" {
				rows = b.Filtered()
			}
			if len(rows) == 0 {
				ui.Text("No matching scrollback lines.").Style(s.Padding(24), s.FontSize(13), s.TextColor(theme.Text3))
				return
			}
			hits := b.HitRowIndices()
			activeLineNum := -1
			if ai := b.ActiveHit.Get(); ai >= 0 && ai < len(hits) {
				all := b.Lines.Peek()
				if hits[ai] < len(all) {
					activeLineNum = all[hits[ai]].Num
				}
			}
			idxs := make([]int, len(rows))
			for i := range idxs {
				idxs[i] = i
			}
			rowsSig := ui.NewSignalFunc(idxs, func(a, b []int) bool { return false })
			b.listEl = ui.List(rowsSig, func(i int) int { return rows[i].Num }, func(i int, _ ui.ListRow) {
				ln := rows[i]
				isActive := ln.Num == activeLineNum
				rowBg := func() s.Color {
					if isActive {
						return theme.NavActive()
					}
					return s.Transparent
				}
				ui.Row().Style(s.Direction(s.Horizontal), s.Gap(12), s.Padding(0, 14), s.Width(s.Fill),
					s.Align(s.Center), s.Background(rowBg)).Children(func() {
					ui.Text(strconv.Itoa(ln.Num)).Style(s.Width(48), s.Font(b.o.Mono), s.FontSize(11.5),
						s.FontFeatures("tnum"), s.TextAlign(s.End), s.TextColor(theme.Text4), s.NoShrink(true))
					ui.Spans(func() []ui.Span { return HighlightSpans(ln.Text, q, isActive) }).
						Style(s.Font(b.o.Mono), s.FontSize(12), s.SingleLine(true), s.Grow(1), s.MinWidth(0))
				})
			}).RowHeight(21)
			b.listEl.Label("Scrollback lines").
				Style(s.Grow(1), s.Width(s.Fill), s.MinHeight(0), s.Padding(8, 0))
			if b.pendingRow >= 0 && b.pendingRow < len(rows) {
				target := b.pendingRow
				b.pendingRow = -1
				b.listEl.ScrollTo(target, s.Center)
			}
		})
	})
}

var btnStyle = s.Of(
	s.Height(28), s.Padding(0, 10), s.Radius(6),
	s.BorderWidth(1), s.FontSize(12), s.FontWeight(s.Medium),
	s.Align(s.Center), s.Justify(s.Center), s.Cursor(s.CursorPointer), s.NoShrink(true),
)
