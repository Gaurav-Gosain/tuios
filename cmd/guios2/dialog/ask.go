package dialog

import (
	s "github.com/Gaurav-Gosain/mygo/v2/style"
	"github.com/Gaurav-Gosain/mygo/v2/ui"

	"github.com/Gaurav-Gosain/tuios/cmd/guios2/theme"
)

// Ask is a question with one action, as "End the session web?".
type Ask struct {
	Icon *ui.SVG
	// Title is the question, Subtitle a mono line under it, Detail what
	// the action does.
	Title, Subtitle, Detail string
	// Action is the action's label. Destroy puts it on the left in red,
	// where Enter does not reach it.
	Action  string
	Destroy bool
	// Run runs the action.
	Run func()
	// RunText, when set, makes the question ask for a line of text,
	// Value at first, and runs with what the user typed. Enter runs it.
	RunText func(text string)
	// Value and Placeholder fill the text field of RunText.
	Value, Placeholder string
	// Swatches, when non-empty, renders clickable color swatches above the
	// text input so a user can pick a color visually or type a name.
	Swatches []string
}

// Asker shows one question at a time. Make it once per window and call
// View in the window's view.
type Asker struct {
	// Shown is the question that shows, nil for none.
	Shown *ui.Signal[*Ask]
}

// NewAsker returns an asker with no question.
func NewAsker() *Asker { return &Asker{Shown: ui.NewSignal[*Ask](nil)} }

// Ask shows a question, in place of the one that shows. Call it from a
// handler.
func (a *Asker) Ask(q Ask) { a.Shown.Set(&q) }

// View shows the question while there is one.
func (a *Asker) View() {
	open := ui.NewSignal(false)
	ui.Watch(func() bool { return a.Shown.Get() != nil }, func(on, _ bool) { open.Set(on) })
	ui.Watch(open.Get, func(on, _ bool) {
		if !on {
			a.Shown.Set(nil)
		}
	})
	ui.Dynamic(func() {
		q := a.Shown.Get()
		if q == nil {
			return
		}
		f := Frame{Icon: q.Icon, Title: q.Title, Subtitle: q.Subtitle}
		b := &Button{Label: q.Action, Keys: "↵", Run: q.Run}
		var text *ui.Signal[string]
		if q.RunText != nil {
			text = ui.NewSignal(q.Value)
			b.Run = func() { q.RunText(text.Peek()) }
			f.FocusBody = true
		}
		if q.Destroy {
			b.Keys = ""
			f.Danger = b
		} else {
			f.Primary = b
		}
		var body func()
		if q.Detail != "" || text != nil {
			body = func() {
				if q.Detail != "" {
					ui.Text(q.Detail).Style(textStyle)
				}
				if len(q.Swatches) > 0 && text != nil {
					ui.Row().Style(s.Direction(s.Horizontal), s.Wrap(true), s.Gap(6)).Children(func() {
						for _, sw := range q.Swatches {
							col := sw
							ui.ButtonBase().Style(s.Direction(s.Horizontal), s.Height(26), s.Padding(0, 9), s.Gap(6), s.Align(s.Center), s.Radius(99),
								s.Background(theme.Well), s.BorderWidth(1), s.BorderColor(theme.Line), s.Cursor(s.CursorPointer), theme.ButtonHover()).
								Label("Choose " + col).OnClick(func() {
								text.Set(col)
								open.Set(false)
								if q.RunText != nil {
									q.RunText(col)
								}
							}).Children(func() {
								ui.Box().Style(s.Width(10), s.Height(10), s.Radius(5), s.Background(theme.NamedAccentColor(col)))
								ui.Text(col).Style(s.FontSize(11.5), s.TextColor(theme.Text2))
							})
						}
					})
				}
				if text != nil {
					Input(text, q.Placeholder, true).Label(q.Title)
				}
			}
		}
		Show(open, f, body)
	})
}
