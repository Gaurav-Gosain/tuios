// Package dialog is the v3 dialog of guios2: a 520 wide raised panel with
// an icon tile, a question as its title and a mono subtitle, content in
// labelled wells, and one footer bar. The footer holds the destructive
// action alone on the left, and Not now and the primary action on the
// right. Enter runs the primary action and Escape closes.
//
// Show makes a dialog that follows an open signal. Asker holds the simple
// questions (Ask) that handlers raise, as "End the session?". Toasts
// shows short messages in the v3 look.
package dialog

import (
	"embed"
	"runtime"

	s "github.com/Gaurav-Gosain/mygo/v2/style"
	"github.com/Gaurav-Gosain/mygo/v2/ui"

	"github.com/Gaurav-Gosain/tuios/cmd/guios2/theme"
)

//go:embed icons/*.svg
var iconFiles embed.FS

func icon(name string) *ui.SVG {
	b, err := iconFiles.ReadFile("icons/" + name + ".svg")
	if err != nil {
		panic(err)
	}
	return ui.MustParseSVG(b)
}

// Icons the dialogs of guios2 show in their tiles.
var (
	IconPlugin = icon("f7-square-stack-3d-up")
	IconWarn   = icon("f7-exclamationmark-circle")
	IconTrash  = icon("f7-trash")
	IconClose  = icon("f7-xmark-circle")
	IconGear   = icon("f7-gear-alt")
	IconPlus   = icon("f7-plus")
	iconReturn = icon("f7-return")
)

// Mono is the font of commands, paths and other machine text.
const Mono = "JetBrainsMono Nerd Font Mono, JetBrains Mono, monospace"

// Sizes of the v3 dialog, in DIPs.
const (
	Width   = 520
	Radius  = 14
	Pad     = 24
	Footer  = 58
	ButtonH = 30
	TileBox = 40
)

// Button is an action of the footer.
type Button struct {
	// Label is the button's text, Keys the key hint drawn in it.
	Label, Keys string
	// Run runs the action. The dialog closes first.
	Run func()
	// Disabled, when not nil, tells whether the button is off, as a typed
	// confirmation that does not match yet.
	Disabled func() bool
	// Keep leaves the dialog open: Run closes it when it is done, as a
	// form that checks its fields first.
	Keep bool
}

// Frame is what a dialog shows around its content.
type Frame struct {
	// Icon is the tile's icon, nil for no tile.
	Icon *ui.SVG
	// Title is a question, as "Allow the plugin Build status?".
	Title string
	// Subtitle is a mono line under the title, "" for none.
	Subtitle string
	// Danger is the destructive action, alone on the left. Nil for none.
	Danger *Button
	// Cancel is the text of the button that closes, "" for "Not now".
	Cancel string
	// Primary is the main action, on the right. Nil for none.
	Primary *Button
	// Second is another way to go on, left of Primary. Nil for none. Ctrl
	// or Cmd with Enter runs it.
	Second *Button
	// Width is the panel's width, 0 for Width.
	Width float32
	// FocusBody tells that an element of the body takes the focus as the
	// dialog opens. Otherwise the primary button takes it, or the cancel
	// button when there is no primary, so Enter never reaches Danger.
	FocusBody bool
}

var (
	scrimStyle = s.Of(s.Background(theme.Scrim))
	panelStyle = s.Of(s.Radius(Radius), s.Background(theme.Raised), s.BorderWidth(1), s.BorderColor(theme.Line2),
		theme.SoftShadow(), s.Overflow(s.Clip),
		s.Gap(0), s.TextColor(theme.Text))
	headStyle = s.Of(s.Direction(s.Horizontal), s.Gap(14), s.Align(s.Center), s.Padding(Pad, Pad, 0, Pad))
	tileStyle = s.Of(s.Width(TileBox), s.Height(TileBox), s.Radius(10), s.NoShrink(true), s.Align(s.Center), s.Justify(s.Center),
		s.Background(theme.Fill), s.BorderWidth(1), s.BorderColor(theme.Line))
	tileIcon   = s.Of(s.Width(20), s.Height(20), s.TextColor(theme.Text2))
	titleStyle = s.Of(s.FontSize(16), s.FontWeight(s.Semibold), s.LineHeight(1.35), s.MaxLines(2))
	subStyle   = s.Of(s.Font(Mono), s.FontSize(12.5), s.TextColor(theme.Text3), s.SingleLine(true), s.Ellipsis("…"))
	bodyStyle  = s.Of(s.Padding(20, Pad, Pad, Pad), s.Gap(10))
	footStyle  = s.Of(s.Direction(s.Horizontal), s.Height(Footer), s.NoShrink(true), s.Align(s.Center), s.Gap(8),
		s.Padding(0, 12, 0, 12), s.BorderWidth(1, 0, 0, 0), s.BorderColor(theme.Line))
	btnStyle = s.Of(s.Direction(s.Horizontal), s.Height(ButtonH), s.Padding(0, 14), s.Gap(8), s.Radius(8), s.Align(s.Center),
		s.FontSize(13), s.FontWeight(s.Medium), s.NoShrink(true), s.Cursor(s.CursorPointer))
	keyHint = s.Of(s.FontSize(11), s.FontWeight(s.Medium), s.Opacity(0.6), s.SingleLine(true))
)

// Show shows a dialog with the frame f while open is true. body makes the
// content between the title and the footer each time the dialog opens:
// keep what must outlast a close outside it. Escape, a click outside and
// the cancel button set open to false.
func Show(open *ui.Signal[bool], f Frame, body func()) {
	ui.DialogBase(open, func(backdrop, panel ui.Element) {
		backdrop.Style(scrimStyle, theme.MotionScrimStyle())
		w := f.Width
		if w == 0 {
			w = Width
		}
		panel.Style(panelStyle, s.Width(w), s.MaxWidth(s.Percent(92)), theme.MotionSheetStyle()).Label(f.Title)
		run := func(b *Button) func() {
			return func() {
				if b.Disabled != nil && b.Disabled() {
					return
				}
				if !b.Keep {
					open.Set(false)
				}
				if b.Run != nil {
					b.Run()
				}
			}
		}
		if f.Primary != nil {
			panel.OnShortcut(0, ui.KeyEnter, run(f.Primary))
		}
		if f.Second != nil {
			panel.OnShortcut(ui.Ctrl, ui.KeyEnter, run(f.Second))
			panel.OnShortcut(ui.Cmd, ui.KeyEnter, run(f.Second))
		}
		Head(f.Icon, f.Title, f.Subtitle)
		if body != nil {
			ui.Column().Style(bodyStyle).Children(body)
		} else {
			ui.Box().Style(s.Height(Pad))
		}
		ui.Row().Style(footStyle).Children(func() {
			if f.Danger != nil {
				DangerButton(f.Danger.Label, run(f.Danger))
			}
			ui.Box().Style(s.Grow(1))
			cancel := f.Cancel
			if cancel == "" {
				cancel = "Not now"
			}
			if f.Primary != nil && f.Primary.Keys == "" {
				f.Primary.Keys = "↵"
			}
			c := SecondaryButton(cancel, "Esc", func() { open.Set(false) })
			if f.Primary == nil {
				if !f.FocusBody {
					c.AutoFocus()
				}
				return
			}
			if f.Second != nil {
				SecondaryButton(f.Second.Label, f.Second.Keys, run(f.Second))
			}
			b := PrimaryButton(f.Primary.Label, f.Primary.Keys, run(f.Primary))
			if f.Primary.Disabled != nil {
				b.Disabled(f.Primary.Disabled)
			}
			if !f.FocusBody {
				b.AutoFocus()
			}
		})
	})
}

// Head shows the icon tile, the title and the subtitle.
func Head(ic *ui.SVG, title, sub string) {
	ui.Row().Style(headStyle).Children(func() {
		if ic != nil {
			ui.Box().Style(tileStyle).Children(func() { ui.Icon(ic).Style(tileIcon) })
		}
		ui.Column().Style(s.Gap(3), s.Shrink(1), s.MinWidth(0)).Children(func() {
			ui.Text(title).Style(titleStyle)
			if sub != "" {
				ui.Text(sub).Style(subStyle)
			}
		})
	})
}

// SendKeys is the key hint of Second.
func SendKeys() string {
	if runtime.GOOS == "darwin" {
		return "⌘↵"
	}
	return "Ctrl ↵"
}

func hint(keys string) {
	if keys == "↵" || keys == "Enter" {
		ui.Icon(iconReturn).Style(s.Width(11), s.Height(11), s.Opacity(0.6))
		return
	}
	if keys != "" {
		ui.Text(keys).Style(keyHint)
	}
}

// PrimaryButton is the accent button, with a key hint in it.
func PrimaryButton(label, keys string, fn func()) ui.Element {
	return ui.ButtonBase().Style(btnStyle, theme.PrimaryHover(), s.Background(theme.Accent), s.TextColor(theme.AccentInk),
		s.Disabled(s.Opacity(0.45), s.Cursor(s.CursorDefault))).
		Label(label).OnClick(fn).Children(func() {
		ui.Text(label).Style(s.SingleLine(true))
		hint(keys)
	})
}

// SecondaryButton is a fill button, with a key hint in it.
func SecondaryButton(label, keys string, fn func()) ui.Element {
	return ui.ButtonBase().Style(btnStyle, theme.ButtonHover(), s.Background(theme.Fill2), s.TextColor(theme.Text),
		s.Disabled(s.Opacity(0.45), s.Cursor(s.CursorDefault))).
		Label(label).OnClick(fn).Children(func() {
		ui.Text(label).Style(s.SingleLine(true))
		hint(keys)
	})
}

// DangerButton is a destructive action: red text on no fill.
func DangerButton(label string, fn func()) ui.Element {
	return ui.ButtonBase().Style(btnStyle, theme.RowHover(), s.TextColor(theme.Err)).
		Label(label).OnClick(fn).Children(func() { ui.Text(label).Style(s.SingleLine(true)) })
}

var (
	labelStyle = s.Of(s.FontSize(13), s.TextColor(theme.Text2), s.LineHeight(1.4), s.MarginTop(4))
	wellStyle  = s.Of(s.Background(theme.Well), s.Radius(8), s.Padding(12, 16), s.Gap(10), s.BorderWidth(1), s.BorderColor(theme.Line))
	wellRow    = s.Of(s.Direction(s.Horizontal), s.Gap(16), s.Align(s.Start))
	capStyle   = s.Of(s.Font(Mono), s.FontSize(12.5), s.Padding(2, 8), s.Radius(5), s.Background(theme.Fill2), s.TextColor(theme.Text),
		s.NoShrink(true), s.SingleLine(true))
	codeStyle = s.Of(s.Font(Mono), s.FontSize(13), s.TextColor(theme.Text), s.LineHeight(1.5), s.Shrink(1))
	textStyle = s.Of(s.FontSize(13), s.TextColor(theme.Text), s.LineHeight(1.5), s.Shrink(1))
	noteStyle = s.Of(s.FontSize(12.5), s.TextColor(theme.Text3), s.LineHeight(1.45))
	warnStyle = s.Of(s.Direction(s.Horizontal), s.Gap(8), s.Align(s.Center), s.MarginTop(2))
)

// Label is the heading of a well. Parts alternate plain and mono text:
// Label("To allow it, type ", "allow").
func Label(parts ...string) ui.Element {
	return mixed(labelStyle, s.Of(s.FontWeight(s.Semibold), s.TextColor(s.Palette.Text)), parts)
}

func mixed(st, code s.Attr, parts []string) ui.Element {
	if len(parts) == 1 {
		return ui.Text(parts[0]).Style(st)
	}
	spans := make([]ui.Span, 0, len(parts))
	for i, p := range parts {
		if p == "" {
			continue
		}
		sp := ui.Span{Text: p}
		if i%2 == 1 {
			sp.Style = s.Of(s.Font(Mono), code)
		}
		spans = append(spans, sp)
	}
	return ui.Spans(spans).Style(st)
}

// Well is a sunken box for grouped content.
func Well(fn func()) ui.Element { return ui.Column().Style(wellStyle).Children(fn) }

// Pair is a row of a well: a key cap and its value. A mono value is a
// command or a path.
func Pair(key, value string, mono bool) ui.Element {
	return ui.Row().Style(wellRow).Children(func() {
		ui.Box().Style(s.Width(96), s.NoShrink(true), s.Align(s.Start)).Children(func() { ui.Text(key).Style(capStyle) })
		if mono {
			ui.Text(value).Style(codeStyle)
		} else {
			ui.Text(value).Style(textStyle)
		}
	})
}

// Note is small grey text, as what a choice does. Parts alternate plain
// and mono text, as Label's.
func Note(parts ...string) ui.Element {
	return mixed(noteStyle, s.Of(s.TextColor(s.Palette.Text)), parts)
}

// Warn is a caution line with a red warning icon so amber stays reserved for
// agents that need the user.
func Warn(text string) ui.Element {
	return ui.Row().Style(warnStyle).Children(func() {
		ui.Icon(IconWarn).Style(s.Width(16), s.Height(16), s.TextColor(theme.Err), s.NoShrink(true))
		ui.Text(text).Style(s.FontSize(13), s.TextColor(theme.Text2))
	})
}

var inputStyle = s.Of(s.Height(40), s.Padding(0, 14), s.Radius(8), s.Background(theme.Well), s.BorderWidth(1.5), s.BorderColor(theme.Line2),
	s.Font(Mono), s.FontSize(13.5), s.TextColor(theme.Text), s.Focused(s.BorderColor(s.Palette.Accent)))

// Input is a one-line text field in the v3 look. It takes the focus as the
// dialog opens when focus is true.
func Input(value *ui.Signal[string], placeholder string, focus bool) *ui.TextInputElement {
	in := ui.TextInputBase(value).Placeholder(placeholder)
	in.Style(inputStyle).FocusRing(false)
	if focus {
		in.AutoFocus()
	}
	return in
}
