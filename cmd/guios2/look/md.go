package look

import (
	"path/filepath"
	"strings"

	s "github.com/Gaurav-Gosain/mygo/v2/style"
	"github.com/Gaurav-Gosain/mygo/v2/ui"

	"github.com/Gaurav-Gosain/tuios/cmd/guios2/mdview"
	"github.com/Gaurav-Gosain/tuios/internal/guios/preview"
)

const mdMax = 4 << 20

type mdView struct {
	doc *mdview.Doc
	src *ui.Signal[string]
	err *ui.Signal[string]
}

func (l *Look) mdState() *mdView {
	if l.md != nil {
		return l.md
	}
	m := &mdView{
		doc: mdview.New(mdview.Options{Dir: filepath.Dir(l.Path), Mono: l.o.Mono, OnOpen: l.o.OnOpen}),
		src: ui.NewSignal(""), err: ui.NewSignal(""),
	}
	l.md = m
	c, ctx, path, html := ui.Current(), l.ctx, l.Path, l.kind == preview.HTML
	go func() {
		data, err := readCapped(path, mdMax)
		if ctx.Err() != nil {
			return
		}
		if err != nil {
			c.Post(func() { m.err.Set(ErrText(err)) })
			return
		}
		src := string(data)
		if html {
			src = preview.HTMLToMarkdown(strings.ToValidUTF8(src, "?"))
		}
		if strings.TrimSpace(src) == "" {
			c.Post(func() { m.err.Set("The file is empty.") })
			return
		}
		c.Post(func() { m.src.Set(src) })
	}()
	return m
}

func (l *Look) mdBody() {
	m := l.mdState()
	ui.DynamicOn(func() int {
		switch {
		case m.err.Get() != "":
			return 1
		case m.src.Get() != "":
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
			Failed(m.err.Peek())
		default:
			ui.ScrollView().Style(s.Grow(1), s.Width(s.Fill), s.MinHeight(0)).Children(func() {
				m.doc.View(m.src.Get)
			})
		}
	})
}
