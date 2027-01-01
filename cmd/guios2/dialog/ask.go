package dialog

import (
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/Gaurav-Gosain/mygo/v2"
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
	// Other is a second way to go on, left of Action, and RunOther runs it.
	Other    string
	RunOther func()
	// Cancel is the text of the button that closes, "" for "Not now".
	Cancel string
	// List shows lines under Detail, and After a last line under them.
	List  []string
	After string
	// RunText, when set, makes the question ask for a line of text,
	// Value at first, and runs with what the user typed. Enter runs it.
	RunText func(text string)
	// Value and Placeholder fill the text field of RunText.
	Value, Placeholder string
	// Swatches, when non-empty, renders clickable color swatches above the
	// text input so a user can pick a color visually or type a name.
	Swatches []string
	// PickFolder, when true with RunText, adds an interactive folder browser
	// and native folder picker button so a person can pick a folder with the
	// pointer without typing a path.
	PickFolder bool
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
		f := Frame{Icon: q.Icon, Title: q.Title, Subtitle: q.Subtitle, Cancel: q.Cancel}
		if q.Other != "" {
			f.Second = &Button{Label: q.Other, Run: q.RunOther}
		}
		if q.PickFolder {
			f.Width = 520
		}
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
				if len(q.List) > 0 {
					ui.Column().Style(listStyle).Children(func() {
						for _, l := range q.List {
							ui.Text(l).Style(textStyle)
						}
					})
				}
				if q.After != "" {
					ui.Text(q.After).Style(textStyle)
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
					if q.PickFolder {
						folderPicker(q.Title, text)
					}
				}
			}
		}
		Show(open, f, body)
	})
}

var listStyle = s.Of(s.Width(s.Fill), s.Padding(10, 12), s.Gap(4), s.Radius(8), s.Background(theme.Well))

var (
	pickerBar = s.Of(s.Direction(s.Horizontal), s.Gap(6), s.Align(s.Center), s.Width(s.Fill))
	pickerBtn = s.Of(s.Direction(s.Horizontal), s.Height(26), s.Padding(0, 10), s.Radius(6), s.Align(s.Center),
		s.FontSize(12), s.FontWeight(s.Medium), s.Cursor(s.CursorPointer), s.BorderWidth(1))
	pickerList = s.Of(s.Width(s.Fill), s.Height(180), s.Radius(8), s.BorderWidth(1), s.Padding(4))
	pickerRow  = s.Of(s.Direction(s.Horizontal), s.Width(s.Fill), s.Height(30), s.Padding(0, 10), s.Gap(8), s.Align(s.Center), s.Justify(s.Start),
		s.Radius(6), s.Cursor(s.CursorPointer))
	folderIcon = ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.6" stroke-linecap="round" stroke-linejoin="round"><path d="M20 20a2 2 0 0 0 2-2V8a2 2 0 0 0-2-2h-7.9a2 2 0 0 1-1.69-.9L9.6 3.9A2 2 0 0 0 7.93 3H4a2 2 0 0 0-2 2v13a2 2 0 0 0 2 2Z"/></svg>`))
)

func listSubfolders(raw string) (string, []string) {
	dir := strings.TrimSpace(raw)
	if dir == "" {
		if h, err := os.UserHomeDir(); err == nil {
			dir = h
		}
	}
	if strings.HasPrefix(dir, "~/") {
		if h, err := os.UserHomeDir(); err == nil {
			dir = filepath.Join(h, dir[2:])
		}
	}
	info, err := os.Stat(dir)
	if err != nil || !info.IsDir() {
		parent := filepath.Dir(dir)
		if pInfo, pErr := os.Stat(parent); pErr == nil && pInfo.IsDir() {
			dir = parent
		} else {
			return dir, nil
		}
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return dir, nil
	}
	var out []string
	for _, e := range entries {
		name := e.Name()
		if strings.HasPrefix(name, ".") {
			continue
		}
		if e.IsDir() {
			out = append(out, name)
		}
	}
	sort.Strings(out)
	return dir, out
}

func folderPicker(title string, text *ui.Signal[string]) {
	ctx := ui.Current()
	homeDir, _ := os.UserHomeDir()
	ui.Row().Style(pickerBar).Children(func() {
		ui.ButtonBase().Style(pickerBtn, theme.ButtonHover(), s.Background(theme.Fill), s.BorderColor(theme.Line), s.TextColor(theme.Text2)).
			Label("Parent folder").OnClick(func() {
			cur, _ := listSubfolders(text.Peek())
			if cur != "" {
				parent := filepath.Dir(cur)
				if parent != "" && parent != cur {
					text.Set(parent)
				}
			}
		}).Children(func() { ui.Text("Up") })
		if homeDir != "" {
			ui.ButtonBase().Style(pickerBtn, theme.ButtonHover(), s.Background(theme.Fill), s.BorderColor(theme.Line), s.TextColor(theme.Text2)).
				Label("Home folder").OnClick(func() { text.Set(homeDir) }).
				Children(func() { ui.Text("Home") })
		}
		ui.Box().Style(s.Grow(1))
		ui.ButtonBase().Style(pickerBtn, theme.ButtonHover(), s.Background(theme.Fill), s.BorderColor(theme.Line), s.TextColor(theme.Text)).
			Label("Browse folders").OnClick(func() {
			cur, _ := listSubfolders(text.Peek())
			go func() {
				paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{
					Title:       title,
					DefaultPath: cur,
					Directory:   true,
				})
				if err == nil && len(paths) > 0 && paths[0] != "" {
					chosen := paths[0]
					ctx.Post(func() { text.Set(chosen) })
				}
			}()
		}).Children(func() { ui.Text("Browse…") })
	})
	ui.ScrollView().Style(pickerList, s.Background(theme.Well), s.BorderColor(theme.Line)).Label("Folders").Children(func() {
		ui.Dynamic(func() {
			dir, subs := listSubfolders(text.Get())
			if len(subs) == 0 {
				ui.Box().Style(s.Padding(12)).Children(func() {
					ui.Text("No subfolders here.").Style(s.FontSize(12.5), s.TextColor(theme.Text3))
				})
				return
			}
			ui.Column().Style(s.Gap(2), s.Width(s.Fill)).Children(func() {
				for _, name := range subs {
					folder := name
					target := filepath.Join(dir, folder)
					ui.ButtonBase().Style(pickerRow, theme.RowHover()).
						Label("Folder " + folder).OnClick(func() { text.Set(target) }).
						Children(func() {
							ui.Icon(folderIcon).Style(s.Width(14), s.Height(14), s.TextColor(theme.Text3), s.NoShrink(true))
							ui.Text(folder).Style(s.FontSize(13), s.TextColor(theme.Text), s.SingleLine(true), s.Ellipsis("…"))
						})
				}
			})
		})
	})
}
