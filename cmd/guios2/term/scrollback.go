package term

import (
	"encoding/json"
	"strconv"
	"strings"

	s "github.com/Gaurav-Gosain/mygo/v2/style"
	"github.com/Gaurav-Gosain/mygo/v2/ui"

	"github.com/Gaurav-Gosain/tuios/cmd/guios/locales"
	"github.com/Gaurav-Gosain/tuios/cmd/guios2/keys"
	"github.com/Gaurav-Gosain/tuios/cmd/guios2/theme"
	"github.com/Gaurav-Gosain/tuios/pkg/fuzzy"
)

type scrollCommand struct {
	cmdline  string
	exit     int
	finished bool
	output   []string
}

type scrollback struct {
	cmds    []scrollCommand
	sel     int
	skip    int
	query   string
	filter  bool
	loading bool
	message string
}

type captured struct {
	Content  string `json:"content"`
	Marks    bool   `json:"command_marks"`
	Commands []struct {
		Cmdline  string `json:"cmdline"`
		Exit     *int   `json:"exit_code"`
		Finished bool   `json:"finished"`
		Lines    int    `json:"lines"`
	} `json:"commands"`
}

func readCommands(raw []byte) ([]scrollCommand, bool) {
	var res captured
	if json.Unmarshal(raw, &res) != nil || !res.Marks || len(res.Commands) == 0 {
		return nil, false
	}
	rows := strings.Split(strings.TrimSuffix(res.Content, "\n"), "\n")
	at := 0
	var cmds []scrollCommand
	for _, c := range res.Commands {
		end := min(at+c.Lines, len(rows))
		out := rows[at:end]
		at = end
		if len(out) > 0 {
			out = out[1:]
		}
		sc := scrollCommand{cmdline: c.Cmdline, finished: c.Finished, exit: -1, output: out}
		if c.Exit != nil {
			sc.exit = *c.Exit
		}
		if sc.cmdline == "" && !sc.finished {
			continue
		}
		cmds = append(cmds, sc)
	}
	for i, j := 0, len(cmds)-1; i < j; i, j = i+1, j-1 {
		cmds[i], cmds[j] = cmds[j], cmds[i]
	}
	return cmds, len(cmds) > 0
}

func (b *scrollback) shown() []int {
	var out []int
	for i, c := range b.cmds {
		if b.query == "" || fuzzy.Match(b.query, c.cmdline) {
			out = append(out, i)
		}
	}
	return out
}

type scrollEffect struct {
	close bool
	copy  string
	paste string
}

func (b *scrollback) key(k string) scrollEffect {
	b.message = ""
	if b.filter {
		switch k {
		case "esc":
			b.filter, b.query = false, ""
		case "enter":
			b.filter = false
		case "backspace":
			if r := []rune(b.query); len(r) > 0 {
				b.query = string(r[:len(r)-1])
			}
		case "space":
			b.query += " "
		default:
			if len([]rune(k)) == 1 {
				b.query += k
			}
		}
		b.sel, b.skip = 0, 0
		return scrollEffect{}
	}
	list := b.shown()
	cur := func() *scrollCommand {
		if b.sel < len(list) {
			return &b.cmds[list[b.sel]]
		}
		return nil
	}
	switch k {
	case "q", "esc":
		return scrollEffect{close: true}
	case "j", "down":
		b.sel, b.skip = min(b.sel+1, max(len(list)-1, 0)), 0
	case "k", "up":
		b.sel, b.skip = max(b.sel-1, 0), 0
	case "g", "home":
		b.sel, b.skip = 0, 0
	case "G", "end":
		b.sel, b.skip = max(len(list)-1, 0), 0
	case "J", "ctrl+e", "ctrl+d":
		if c := cur(); c != nil {
			b.skip = min(b.skip+3, max(len(c.output)-1, 0))
		}
	case "K", "ctrl+y", "ctrl+u":
		b.skip = max(b.skip-3, 0)
	case "/":
		b.filter, b.query = true, ""
	case "y":
		if c := cur(); c != nil {
			text := strings.Join(c.output, "\n")
			b.message = locales.ScrollbackCopied(strconv.Itoa(len([]rune(text))))
			return scrollEffect{copy: text}
		}
	case "c":
		if c := cur(); c != nil && c.cmdline != "" {
			b.message = locales.ScrollbackCopied(strconv.Itoa(len([]rune(c.cmdline))))
			return scrollEffect{copy: c.cmdline}
		}
	case "enter":
		if c := cur(); c != nil && c.cmdline != "" {
			return scrollEffect{close: true, paste: c.cmdline}
		}
	}
	return scrollEffect{}
}

var (
	sbPanel  = s.Of(s.Width(820), s.MaxWidth(s.Percent(95)), s.Padding(14), s.Gap(8), s.Radius(12), s.Background(theme.Raised))
	sbHead   = s.Of(s.Direction(s.Horizontal), s.Gap(8), s.Align(s.Center), s.NoShrink(true))
	sbTitle  = s.Of(s.FontSize(15), s.FontWeight(650), s.TextColor(theme.Text))
	sbCount  = s.Of(s.FontSize(12.5), s.TextColor(theme.Text4))
	sbNote   = s.Of(s.FontSize(12), s.TextColor(theme.Text3), s.SingleLine(true), s.Ellipsis("…"), s.Shrink(1), s.MinWidth(0))
	sbBody   = s.Of(s.Direction(s.Horizontal), s.Height(480), s.Gap(12), s.Align(s.Stretch))
	sbList   = s.Of(s.Width(s.Percent(38)), s.NoShrink(true))
	sbRow    = s.Of(s.Direction(s.Horizontal), s.Height(28), s.Padding(0, 8), s.Gap(8), s.Align(s.Center), s.Radius(6), s.NoShrink(true))
	sbMark   = s.Of(s.FontSize(11.5), s.Width(22), s.SingleLine(true), s.NoShrink(true))
	sbOut    = s.Of(s.Grow(1), s.MinWidth(0), s.Overflow(s.Clip), s.Padding(8), s.Radius(8), s.Background(theme.Well))
	sbFoot   = s.Of(s.FontSize(11.5), s.TextColor(theme.Text4), s.NoShrink(true))
	sbCatch  = s.Of(s.Position(s.Absolute), s.Width(0), s.Height(0))
	sbStatus = s.Of(s.FontSize(13), s.TextColor(theme.Text3), s.LineHeight(1.4))
)

// Scrollback opens the commands of the pane, newest first, with what each
// printed: the leader and s. It needs the shell to mark its commands.
func (p *Pane) Scrollback() {
	b := &scrollback{loading: true}
	p.history.Set(b)
	p.historyVer.Set(p.historyVer.Peek() + 1)
	if p.hooks == nil || p.hooks.Capture == nil {
		b.loading, b.message = false, locales.ScrollbackNoMarks()
		return
	}
	p.hooks.Capture(p.ID, func(raw []byte, err error) {
		if p.history.Peek() != b {
			return
		}
		b.loading = false
		if cmds, ok := readCommands(raw); err == nil && ok {
			b.cmds = cmds
		} else {
			b.message = locales.ScrollbackNoMarks()
		}
		p.historyVer.Set(p.historyVer.Peek() + 1)
	})
}

func (p *Pane) scrollbackDialog() {
	open := ui.NewSignal(false)
	ui.Watch(func() bool { return p.history.Get() != nil }, func(on, _ bool) { open.Set(on) })
	ui.Watch(open.Get, func(on, was bool) {
		if was && !on {
			p.history.Set(nil)
			p.Focus()
		}
	})
	family := Font(p.set).Family
	ui.Dialog(open, func(panel ui.Element) {
		panel.Style(sbPanel).Label(locales.ScrollbackTitle())
		b := p.history.Peek()
		done := func(e scrollEffect) {
			if e.copy != "" && p.ctx != nil {
				p.ctx.Clipboard().SetText(e.copy)
			}
			if e.paste != "" {
				if t := p.term.Peek(); t != nil {
					t.Paste(e.paste)
				}
			}
			if e.close {
				open.Set(false)
			}
			p.historyVer.Set(p.historyVer.Peek() + 1)
		}
		ui.Box().Style(sbCatch).TabStop(false).TextClient(textKeys{func(k string) { done(b.key(k)) }}).
			OnKey(func(k ui.KeyEvent) bool {
				if keys.TypesText(k.Mods, k.Key) {
					return false
				}
				if name, ok := keys.KeyString(k.Mods, k.Key); ok {
					done(b.key(name))
				}
				return true
			}).Focus()
		ui.Dynamic(func() {
			p.historyVer.Get()
			list := b.shown()
			b.sel = min(b.sel, max(len(list)-1, 0))
			ui.Row().Style(sbHead).Children(func() {
				ui.Text(locales.ScrollbackTitle()).Style(sbTitle)
				ui.Text(strconv.Itoa(len(list))).Style(sbCount)
				if b.filter || b.query != "" {
					ui.Text("/"+b.query).Style(s.Font(family), s.FontSize(12.5), s.TextColor(theme.Text), s.SingleLine(true))
				}
				ui.Spacer()
				if b.message != "" && len(list) > 0 {
					ui.Text(b.message).Style(sbNote)
				}
			})
			if b.loading || len(list) == 0 {
				msg := b.message
				if b.loading {
					msg = locales.PaneAttaching()
				} else if msg == "" {
					msg = locales.PaletteNoMatches()
				}
				ui.Text(msg).Style(sbStatus)
				return
			}
			light, dark := theme.Palettes(theme.Hue.Get())
			pal := light
			if ui.Current().Theme().Dark {
				pal = dark
			}
			ui.Row().Style(sbBody).Children(func() {
				ui.ScrollView().Style(sbList).Children(func() {
					for n, i := range list {
						cm := b.cmds[i]
						row := ui.Row().Style(sbRow).OnClick(func() {
							b.sel, b.skip = n, 0
							p.historyVer.Set(p.historyVer.Peek() + 1)
						})
						if n == b.sel {
							row.Style(s.Background(pal.AccentSoft))
							row.ScrollIntoView(ui.ScrollIntoViewOptions{})
						}
						row.Children(func() {
							mark, col := "✓", pal.Ok
							switch {
							case !cm.finished:
								mark, col = "…", pal.Text4
							case cm.exit > 0:
								mark, col = strconv.Itoa(cm.exit), pal.Err
							}
							ui.Text(mark).Style(sbMark, s.TextColor(col))
							ui.Text(cm.cmdline).Style(s.Font(family), s.FontSize(12.5), s.TextColor(pal.Text),
								s.SingleLine(true), s.Ellipsis("…"), s.Shrink(1), s.MinWidth(0))
						})
					}
				})
				ui.Column().Style(sbOut).Children(func() {
					out := b.cmds[list[b.sel]].output
					if b.skip < len(out) {
						out = out[b.skip:]
					}
					for i, l := range out {
						if i >= 40 {
							break
						}
						ui.Text(l+" ").Style(s.Font(family), s.FontSize(12), s.TextColor(pal.Text), s.NoWrap(true), s.NoShrink(true))
					}
				})
			})
			ui.Text(locales.ScrollbackFooter()).Style(sbFoot)
		})
	})
}

type textKeys struct{ key func(k string) }

func (t textKeys) InsertText(text string, _ bool, _, _ int) {
	for _, r := range text {
		k := string(r)
		if r == ' ' {
			k = "space"
		}
		t.key(k)
	}
}
func (textKeys) Compose(string, int, bool, int, int) {}
func (textKeys) EndComposition()                     {}
func (textKeys) TextInputState() ui.TextInputState   { return ui.TextInputState{} }
