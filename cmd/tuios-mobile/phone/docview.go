package phone

import (
	"context"
	"errors"
	"net/url"
	"path"
	"strings"

	s "github.com/Gaurav-Gosain/mygo/v2/style"
	"github.com/Gaurav-Gosain/mygo/v2/ui"
	"github.com/Gaurav-Gosain/mygo/v2/ui/markdown"

	"github.com/Gaurav-Gosain/tuios/cmd/tuios-mobile/page"
	"github.com/Gaurav-Gosain/tuios/cmd/tuios-mobile/webpreview"
)

const mostPicture = 24 << 20

var errNoPicture = errors.New("no picture")

func (a *App) docFace(machine, file string, d *page.Doc) {
	c := ui.Current()
	ui.DynamicOn(textSize(font.Body), func(size float32) {
		page.View(d, &page.Options{
			Size: size,
			Look: page.Look{Text: tone.Text, Muted: tone.Text2, Link: tone.Accent, Line: tone.Line2, Fill: tone.Fill, Ground: tone.Ground, Mark: s.LightDark(s.Hex("#fff0a3"), s.Hex("#5a4a00")), Font: UIFont, CodeFont: MonoFont},
			Open: func(to string) { a.openFrom(c, machine, file, to) },
			Load: func(ctx context.Context, from string) ([]byte, error) { return a.docPicture(ctx, machine, file, from) },
			Code: a.codeCard,
			Icon: func(name string, size float32, c s.Color) {
				ui.Icon(icon(name)).Style(s.Size(s.Px(size)), s.TextColor(c), s.NoShrink(true))
			},
		})
	})
}

func (a *App) codeCard(language, code string) {
	fence := "~~~"
	for strings.Contains(code, fence) {
		fence += "~"
	}
	ui.DynamicOn(textSize(font.Body), func(size float32) {
		markdown.View(fence+language+"\n"+code+"\n"+fence, &markdown.Options{
			Theme:          &markdown.Theme{CodeFont: MonoFont, FontSize: size},
			ShareSelection: true,
			CodeBlock: func(b *markdown.CodeBlockView) {
				row(s.Align(s.Start), s.Radius(14), s.Background(tone.Fill), s.Overflow(s.Clip)).Children(func() {
					column(s.Grow(1), s.Basis(0), s.MinWidth(0), s.MinHeight(48), s.PaddingTop(8), s.Justify(s.Center)).Children(func() { b.Body() })
					tap("Copy the code", func() {
						if a.Hooks.Copy != nil {
							a.Hooks.Copy(code)
						}
						a.say("Copied the code.", nil)
					}).Style(s.Size(s.Px(48)), s.Align(s.Center), s.Justify(s.Center), s.Radius(14)).Children(func() { Icon("copy", 18, tone.Text2) })
				})
			},
		})
	})
}

func beside(file, to string) (where string, web *url.URL) {
	u, err := url.Parse(strings.TrimSpace(to))
	if err != nil {
		return "", nil
	}
	if u.Scheme != "" || u.Host != "" {
		return "", u
	}
	if u.Path == "" {
		return "", nil
	}
	if path.IsAbs(u.Path) {
		return path.Clean(u.Path), nil
	}
	return path.Join(path.Dir(file), u.Path), nil
}

func (a *App) openFrom(c *ui.Context, machine, file, to string) {
	where, web := beside(file, to)
	open := func(where string) {
		if strings.HasSuffix(to, "/") {
			a.openFiles(machine, where)
			return
		}
		a.Open(Route{Kind: routeFile, Machine: machine, Label: where, Title: path.Base(where)}, false)
	}
	switch {
	case strings.HasPrefix(where, "/") && strings.HasPrefix(to, "/"):
		go func() {
			where := a.fromRoot(machine, file, where)
			c.Post(func() { open(where) })
		}()
	case where != "":
		open(where)
	case web != nil && (web.Scheme == "https" || web.Scheme == "http" || web.Scheme == "mailto"):
		c.OpenURL(web.String())
	}
}

func (a *App) docPicture(ctx context.Context, machine, file, from string) ([]byte, error) {
	where, web := beside(file, from)
	if web != nil {
		if web.Scheme == "" {
			web.Scheme = "https"
		}
		return webpreview.Picture(ctx, rawPicture(web).String())
	}
	if where == "" {
		return nil, errNoPicture
	}
	if strings.HasPrefix(from, "/") {
		where = a.fromRoot(machine, file, where)
	}
	began := a.opened(machine)
	for {
		data, err := a.readPicture(ctx, machine, where)
		if err == nil || !a.newLink(ctx, machine, &began) {
			return data, err
		}
	}
}

func (a *App) readPicture(ctx context.Context, machine, where string) ([]byte, error) {
	if ends(where, []string{".png", ".jpg", ".jpeg"}) {
		v, err := a.Hooks.Files.View(machine, where, 1, mostPixels)
		if err == nil && len(v.Image) == 0 {
			err = errNoPicture
		}
		return v.Image, err
	}
	return a.Hooks.Files.Bytes(ctx, machine, where, mostPicture)
}

func (a *App) fromRoot(machine, file, where string) string {
	for dir := path.Dir(file); len(dir) > 1; dir = path.Dir(dir) {
		if p := path.Join(dir, where); a.Hooks.Files.Has(machine, p) {
			return p
		}
	}
	return where
}

func rawPicture(u *url.URL) *url.URL {
	if u.Host != "github.com" {
		return u
	}
	if part := strings.SplitN(strings.TrimPrefix(u.Path, "/"), "/", 4); len(part) == 4 && part[2] == "blob" {
		out := *u
		out.Path, out.RawPath, out.RawQuery = "/"+part[0]+"/"+part[1]+"/raw/"+part[3], "", ""
		return &out
	}
	return u
}
