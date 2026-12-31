package look

import (
	"strconv"
	"strings"

	s "github.com/Gaurav-Gosain/mygo/v2/style"
	"github.com/Gaurav-Gosain/mygo/v2/ui"

	"github.com/Gaurav-Gosain/tuios/cmd/guios2/theme"
	"github.com/Gaurav-Gosain/tuios/internal/diffview"
	"github.com/Gaurav-Gosain/tuios/internal/guios/preview"
)

type textLine struct {
	n     int
	text  string
	spans []diffview.Span
}

type textView struct {
	src   string
	rows  []textLine
	mono  string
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
			idxs := make([]int, len(t.rows))
			for i := range idxs {
				idxs[i] = i
			}
			sig := ui.NewSignalFunc(idxs, func(a, b []int) bool { return false })
			list := ui.List(sig, func(i int) int { return i + 1 }, func(i int, _ ui.ListRow) {
				r := t.rows[i]
				row := ui.Row().Style(s.Direction(s.Horizontal), s.Gap(12), s.Padding(0, 14), s.Width(s.Fill), s.Align(s.Center))
				if r.n == l.o.Line {
					row.Style(s.Background(theme.Sel))
				}
				row.Children(func() {
					ui.Text(strconv.Itoa(r.n)).Style(s.Width(40), s.Font(t.mono), s.FontSize(11.5), s.TextColor(theme.Text4), s.TextAlign(s.End), s.NoShrink(true))
					ui.Spans(func() []ui.Span { return theme.CodeSpans(r.text, r.spans) }).Style(s.Font(t.mono), s.FontSize(12), s.SingleLine(true), s.Grow(1), s.MinWidth(0))
				})
			}).RowHeight(21).Label("Code editor").Style(s.Grow(1), s.Width(s.Fill), s.MinHeight(0), s.Padding(10, 0), s.Background(theme.Pane))
			if l.o.Line > 0 && l.o.Line <= len(t.rows) {
				list.Reveal(l.o.Line-1, 0, 21)
			}
		}
	})
}

func (l *Look) textState() *textView {
	if l.text != nil {
		return l.text
	}
	t := &textView{mono: l.o.Mono, err: ui.NewSignal(""), ready: ui.NewSignal(false)}
	l.text = t
	c, ctx, path, name := ui.Current(), l.ctx, l.Path, l.Name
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
		src = strings.ReplaceAll(src, "\r\n", "\n")
		lines := strings.Split(src, "\n")
		toks := diffview.Highlight(name, lines)
		rows := make([]textLine, len(lines))
		for i, ln := range lines {
			var sp []diffview.Span
			if i < len(toks) {
				sp = toks[i]
			}
			rows[i] = textLine{n: i + 1, text: ln, spans: sp}
		}
		c.Post(func() {
			if ctx.Err() != nil {
				return
			}
			t.src = src
			t.rows = rows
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
