package look

import (
	"strings"

	s "github.com/Gaurav-Gosain/mygo/v2/style"
	"github.com/Gaurav-Gosain/mygo/v2/ui"
	"github.com/Gaurav-Gosain/mygo/v2/ui/editor"

	"github.com/Gaurav-Gosain/tuios/cmd/guios2/theme"
	"github.com/Gaurav-Gosain/tuios/internal/guios/preview"
)

type textView struct {
	st    *editor.State
	err   *ui.Signal[string]
	ready *ui.Signal[bool]
}

func (l *Look) textBody() {
	if l.size > editMax {
		l.bigBody()
		return
	}
	t := l.textState()
	ui.DynamicOn(func() int {
		switch {
		case t.err.Get() != "":
			return 1
		case t.ready.Get():
			return 2
		}
		return 0
	}, func(k int) {
		switch k {
		case 0:
			if l.waited.Peek() {
				waiting(l.Name)
			}
		case 1:
			Failed(t.err.Peek())
		default:
			c := ui.Current()
			ui.Watch(func() [2]any { return [2]any{c.Theme().Dark, theme.Hue.Get()} }, func(k, _ [2]any) {
				th := editor.DefaultTheme(c.Theme())
				light, dark := theme.Palettes(k[1].(float32))
				th.Background = light.Pane
				if k[0].(bool) {
					th.Background = dark.Pane
				}
				t.st.Theme = th
				t.st.Refresh()
			})
			editor.View(t.st).Style(s.Grow(1), s.Width(s.Fill), s.MinHeight(0))
		}
	})
}

func (l *Look) textState() *textView {
	if l.text != nil {
		return l.text
	}
	t := &textView{err: ui.NewSignal(""), ready: ui.NewSignal(false)}
	l.text = t
	c, ctx, path, name, mono := ui.Current(), l.ctx, l.Path, l.Name, l.o.Mono
	go func() {
		data, err := readCapped(path, editMax)
		if ctx.Err() != nil {
			return
		}
		if err != nil {
			c.Post(func() { t.err.Set(ErrText(err)) })
			return
		}
		src := strings.ToValidUTF8(string(data), "\uFFFD")
		lang := editor.LanguageForText(name, src)
		c.Post(func() {
			if ctx.Err() != nil {
				return
			}
			buf := editor.NewBuffer(src)
			buf.SetLanguage(lang)
			t.st = &editor.State{Buffer: buf, ReadOnly: true, Font: editor.Font{Family: mono, Size: 12}}
			t.ready.Set(true)
		})
	}()
	return t
}

type bigView struct {
	tf      *preview.TextFile
	err     *ui.Signal[string]
	lines   *ui.Signal[int64]
	done    *ui.Signal[bool]
	version *ui.Signal[int]
	scroll  *ui.ScrollState
}

func (b *bigView) close() {
	if b.tf != nil {
		b.tf.Close()
	}
}

func (b *bigView) meta() string {
	if b.done.Get() {
		n := b.lines.Get()
		if n == 1 {
			return "1 line"
		}
		return GroupDigits(n) + " lines"
	}
	return "Counting lines"
}

const bigRow = 18

func (l *Look) bigState() *bigView {
	if l.big != nil {
		return l.big
	}
	b := &bigView{err: ui.NewSignal(""), lines: ui.NewSignal[int64](0), done: ui.NewSignal(false), version: ui.NewSignal(0), scroll: ui.NewScrollState()}
	l.big = b
	tf, err := preview.OpenText(l.Path)
	if err != nil {
		b.err.Set(ErrText(err))
		return b
	}
	b.tf = tf
	c, ctx := ui.Current(), l.ctx
	go func() {
		_ = tf.Index(ctx, func() {
			n, done := tf.Count()
			c.Post(func() {
				b.lines.Set(n)
				b.done.Set(done)
			})
		})
	}()
	return b
}

func (l *Look) bigBody() {
	b := l.bigState()
	if msg := b.err.Peek(); msg != "" {
		Failed(msg)
		return
	}
	c, mono := ui.Current(), l.o.Mono
	bump := func() { c.Post(func() { b.version.Update(func(v int) int { return v + 1 }) }) }
	rows(b.scroll, b.lines.Get, bigRow, func(i int64) {
		ui.Text(func() string {
			b.version.Get()
			line, _ := b.tf.Line(i, bump)
			return line
		}).Style(s.Font(mono), s.FontSize(12), s.TextColor(theme.Text), s.SingleLine(true), s.PaddingLeft(12), s.LineHeight(1.4))
	})
}
