package phone

import (
	"context"
	"path"
	"regexp"
	"strconv"
	"strings"
	"time"

	s "github.com/Gaurav-Gosain/mygo/v2/style"
	"github.com/Gaurav-Gosain/mygo/v2/ui"
	"github.com/Gaurav-Gosain/mygo/v2/ui/editor"
	"github.com/Gaurav-Gosain/mygo/v2/ui/mobile"

	"github.com/Gaurav-Gosain/tuios/cmd/tuios-mobile/files"
	"github.com/Gaurav-Gosain/tuios/cmd/tuios-mobile/page"
)

const mostPixels = 2048

func (a *App) filePage(r Route) {
	if a.Hooks.Files == nil {
		a.noFiles(r)
		return
	}
	row := fileRow{Path: r.Label, Name: path.Base(r.Label)}
	if r.N == fileGone {
		row.Git = "deleted"
	}
	a.fileView(r.Machine, row, false)
}

type fileShown struct {
	files.View
	picture page.Picture
	next    int64
	problem files.Problem
	doc     *page.Doc
	cells   [][]string
	tree    *treeNode
	pdf     []byte
	font    []byte
}

func (v fileShown) faceless() bool {
	switch v.Kind {
	case "", "text", "dir":
		return false
	case "video":
		return true
	}
	return v.problem.Text == "" && !v.picture.Has() && len(v.font) == 0 && len(v.Entries) == 0
}

func (a *App) readFile(machine, file string, at int) fileShown {
	v, err := a.Hooks.Files.View(machine, file, at, mostPixels)
	if err != nil {
		return fileShown{problem: a.explain(machine, err)}
	}
	out := a.readMore(machine, file, v)
	if v.Kind != "pdf" || out.picture.Has() || a.Hooks.DrawPDF == nil {
		return out
	}
	if len(out.pdf) == 0 {
		out.pdf, _ = a.whole(machine, file, v, mostPicture)
	}
	if m, pages, err := a.Hooks.DrawPDF(out.pdf, at, mostPixels); err == nil {
		out.picture, out.Pages = stillOf(m), pages
	}
	return out
}

func looks(name string) (first, second string) {
	switch {
	case ends(name, docEnds):
		return "File", "Text"
	case ends(name, pageEnds):
		return "Page", "Code"
	case ends(name, tableEnds):
		return "Table", "Text"
	case ends(name, treeEnds):
		return "Tree", "Text"
	case ends(name, []string{".ipynb"}):
		return "Notebook", "Text"
	case ends(name, []string{".svg"}):
		return "Picture", "Code"
	}
	return "File", ""
}

type fileChange struct {
	git, patch   string
	added, taken int
}

func (a *App) readChange(machine, file string) fileChange {
	git, patch, err := a.Hooks.Files.Diff(machine, file)
	if err != nil {
		return fileChange{}
	}
	c := fileChange{git: git, patch: patch}
	if list, err := editor.ParsePatch(patch); err == nil && len(list) > 0 {
		for _, h := range list[0].Hunks {
			for _, l := range h.Lines {
				switch {
				case strings.HasPrefix(l, "+"):
					c.added++
				case strings.HasPrefix(l, "-"):
					c.taken++
				}
			}
		}
	}
	return c
}

const fileGone = 1

const (
	faceFile = iota
	faceText
	faceChanges
)

func (a *App) fileView(machine string, r fileRow, beside bool) {
	if r.Git == "deleted" {
		where := fixed(machine + ", " + a.fs.short(machine, path.Dir(r.Path)))
		if beside {
			column(s.Padding(16, 20, 0, 20)).Children(func() { line(r.Name, font.Sheet, tone.Text).Role(ui.RoleHeading); line(where, font.Line, tone.Text2) })
		} else {
			a.fileHead(fixed(r.Name), where, func() {})
		}
		side := float32(margin)
		if beside {
			side = 20
		}
		again := ui.NewSignal(0)
		change := ui.NewAsync(again.Get, func(context.Context, int) (fileChange, error) { return a.readChange(machine, r.Path), nil })
		a.eachLink(machine, func() {
			if change.Peek().patch == "" {
				again.Update(func(n int) int { return n + 1 })
			}
		})
		column(s.Grow(1), s.Basis(0), s.MinHeight(0), s.Padding(16, side, 28, side), s.Gap(12)).Children(func() {
			ui.Loading(func() { txt("Asking git what changed", font.Body, tone.Text2) }, func() {
				ui.DynamicOn(func() string { return change.Get().patch }, func(patch string) {
					if patch == "" {
						txt("This file is removed. git still has it as it was in the last commit.", font.Body, tone.Text2)
						return
					}
					txt("This file is removed. These are the lines that it had in the last commit.", font.Line, tone.Text2)
					a.changesFace(patch)
				})
			})
		})
		return
	}
	again := ui.NewSignal(0)
	at := ui.NewSignal(1)
	type ask struct{ at, again int }
	got := ui.NewAsync(func() ask { return ask{at.Get(), again.Get()} }, func(_ context.Context, k ask) (fileShown, error) {
		return a.readFile(machine, r.Path, k.at), nil
	})
	ui.OnCleanup(func() { got.Peek().picture.Close() })
	change := ui.NewAsync(again.Get, func(context.Context, int) (fileChange, error) { return a.readChange(machine, r.Path), nil })
	face := ui.NewSignal(faceFile)
	wrap := ui.NewSignal(!strings.Contains(" .go .rs .c .h .cc .cpp .py .js .ts .tsx .java .kt .swift .zig .csv .diff .patch ", " "+strings.ToLower(path.Ext(r.Name))+" "))

	menu := func() {
		list := []fileChoice{{"rotate-ccw", "Read it again", "", func() { again.Update(func(n int) int { return n + 1 }) }}}
		if got.Peek().Kind == "text" {
			c := fileChoice{"rows-2", "Break long lines", "", func() { wrap.Set(true) }}
			if wrap.Peek() {
				c = fileChoice{"rows-2", "Keep long lines whole", "", func() { wrap.Set(false) }}
			}
			list = append(list, c)
		}
		list = append(list, fileChoice{"copy", "Copy the path", a.fs.short(machine, r.Path), func() { a.copyPath(r.Path) }})
		all := a.fileChoices(machine, r)
		a.fs.show(a.fs.choices(r.Name, append(list, all[len(all)-1])...))
	}
	send := func() { a.fs.show(a.sendMenu(outgoing{machine: machine, row: r})) }
	save := func() { a.want(machine, r.Path, files.ToSave) }
	share := func() { a.want(machine, r.Path, files.ToShare) }
	facts := func() string {
		where := a.fs.short(machine, path.Dir(r.Path))
		if !beside {
			return machine + ", " + where
		}
		if v := got.Peek(); v.Size > 0 && v.MTime > 0 {
			return sizeWords(v.Size) + ", " + whenWords(a.now(), time.UnixMilli(v.MTime)) + ", " + where
		}
		return where
	}
	blind := func() bool {
		ui.IsPending(func() { got.Get() })
		v := got.Peek()
		return v.faceless()
	}
	if beside {
		size := ui.Current().Size()
		stacked := func() bool { return a.scale() >= largeText || size.Get().Width < 1000 }
		deeds := func() {
			ui.DynamicOn(blind, func(blind bool) {
				one, two := lookPlain, lookMain
				if blind {
					one, two = two, one
				}
				button("Save to this device", one, save)
				button("Share", lookPlain, share)
				a.arrowButton("Send to an agent", two, send)
			})
		}
		row(s.Gap(8), s.MinHeight(64), s.Padding(12, 20, 4, 20), s.NoShrink(true)).Children(func() {
			column(s.Grow(1), s.Basis(0), s.MinWidth(0)).Children(func() {
				line(r.Name, font.Sheet, tone.Text).Role(ui.RoleHeading)
				line(func() string { _ = got.Err(); ui.IsPending(func() { got.Get() }); return facts() }, font.Line, tone.Text2)
			})
			ui.Show(func() bool { return !stacked() }, deeds)
			iconButton("ellipsis", "More for "+r.Name, menu)
		})
		ui.Show(stacked, func() {
			row(s.Gap(8), s.Wrap(true), s.Padding(4, 20, 8, 20), s.NoShrink(true)).Children(deeds)
		})
	} else {
		a.fileHead(fixed(r.Name), facts, func() { iconButton("ellipsis", "More for "+r.Name, menu) })
	}
	side, under := float32(margin), float32(0)
	if beside {
		side, under = 20, 28
	}
	first, second := looks(r.Name)
	changed := func() bool { return change.Peek().patch != "" && change.Err() == nil }
	ui.Loading(func() {}, func() {
		ui.Show(func() bool { change.Get(); return changed() || second != "" }, func() {
			row(s.Gap(8), s.Wrap(true), s.Padding(4, side, 8, side), s.NoShrink(true)).Role(ui.RoleTabList).Children(func() {
				one := func(name string, f int, more func()) {
					a.chip(name, more, func() bool { return face.Get() == f }, func() { face.Set(f) })
				}
				one(first, faceFile, nil)
				if second != "" {
					one(second, faceText, nil)
				}
				ui.Show(func() bool { change.Get(); return changed() }, func() {
					one("Changes", faceChanges, func() {
						txt(func() string { return "+" + strconv.Itoa(change.Get().added) }, font.Line, tone.Ok)
						txt(func() string { return "-" + strconv.Itoa(change.Get().taken) }, font.Line, tone.Err)
					})
				})
			})
		})
	})
	a.awayNote(machine, side, func() bool { return got.Get().Kind != "" }, func() { again.Update(func(n int) int { return n + 1 }) })
	column(s.Grow(1), s.Basis(0), s.MinHeight(0), s.Padding(0, side, under, side)).Children(func() {
		ui.DynamicOn(face.Get, func(f int) {
			if f == faceChanges {
				a.changesFace(change.Peek().patch)
				return
			}
			ui.Loading(func() { txt("Reading "+r.Name, font.Body, tone.Text2).Style(s.PaddingTop(20)) }, func() {
				ui.DynamicOn(func() [2]any {
					v := got.Get()
					return [2]any{v.Kind, v.problem.Text + v.Text + strconv.FormatInt(v.MTime, 10) + strconv.Itoa(at.Peek())}
				}, func([2]any) {
					v := got.Peek()
					switch {
					case v.problem.Text != "":
						txt(v.problem.Text, font.Body, tone.Text2).Style(s.PaddingTop(20))
					case f == faceText && v.Text != "":
						a.textFace(machine, r, v, wrap)
					case v.doc != nil && !v.doc.Empty():
						a.docFace(machine, r.Path, v.doc)
					case len(v.cells) > 1 && len(v.cells[0]) > 1:
						a.tableFace(v.cells)
					case v.tree != nil:
						a.treeFace(v.tree)
					case v.Kind == "text":
						a.textFace(machine, r, v, wrap)
					case v.Kind == "dir":
						noFace("This is a folder.")
						button("Open the folder", lookPlain, func() { a.openFiles(machine, r.Path) })
					case len(v.Entries) > 0:
						a.insideFace(v)
					case len(v.font) > 0:
						a.fontFace(v, r.Name)
					case v.picture.Has() && v.Kind != "video":
						a.pictureFace(r, v, at)
					default:
						a.cardFace(machine, r, v)
					}
				})
			})
		})
	})
	if beside {
		return
	}
	column(s.Padding(8, margin, 12, margin), s.Gap(8), s.NoShrink(true)).Children(func() {
		a.copyCard()
		ui.DynamicOn(blind, func(blind bool) {
			if blind {
				button("Save to this device", lookMain, save)
			} else {
				a.arrowButton("Send to an agent", lookMain, send).Style(s.MinHeight(52), s.Radius(controlRadius))
			}
			row(s.Gap(8)).Children(func() {
				if blind {
					a.arrowButton("Send to an agent", lookPlain, send).Style(s.Grow(1), s.PaddingX(12), s.MinHeight(52), s.Radius(controlRadius))
				} else {
					button("Save to this device", lookPlain, save).Style(s.Grow(1), s.PaddingX(12))
				}
				button("Share", lookPlain, share).Style(s.PaddingX(16))
			})
		})
	})
}

func noFace(why string) {
	column(s.Padding(20, 0)).Children(func() { txt(why, font.Body, tone.Text2) })
}

func codeTheme() *editor.Theme {
	light, dark := editor.DefaultTheme(themeOf(false, false)), editor.DefaultTheme(themeOf(false, true))
	mix := func(l, d s.Color) s.Color { return s.LightDark(l, d) }
	t := *light
	t.Background, t.Text = tone.Ground, tone.Text
	t.LineNumber, t.ActiveLineNumber, t.ActiveLine = tone.Text3, tone.Text3, s.Transparent
	t.Selection, t.InactiveSelection = mix(light.Selection, dark.Selection), mix(light.InactiveSelection, dark.InactiveSelection)
	t.Cursor, t.StickyBorder = tone.Accent, tone.Line2
	t.MatchingBracket, t.Occurrence = mix(light.MatchingBracket, dark.MatchingBracket), mix(light.Occurrence, dark.Occurrence)
	t.Match, t.CurrentMatch = mix(light.Match, dark.Match), mix(light.CurrentMatch, dark.CurrentMatch)
	t.IndentGuide, t.ActiveIndentGuide = mix(light.IndentGuide, dark.IndentGuide), mix(light.IndentGuide, dark.IndentGuide)
	t.WrapGuide, t.Whitespace = mix(light.WrapGuide, dark.WrapGuide), mix(light.Whitespace, dark.Whitespace)
	t.Added, t.Deleted, t.Modified = mix(light.Added, dark.Added), mix(light.Deleted, dark.Deleted), mix(light.Modified, dark.Modified)
	for i := range t.Tokens {
		t.Tokens[i].Color = mix(light.Tokens[i].Color, dark.Tokens[i].Color)
	}
	t.Tokens[editor.TokenComment].Color = tone.Text3
	return &t
}

func codeFont() func() editor.Font {
	size := textSize(font.Small)
	return func() editor.Font { return editor.Font{Family: MonoFont, Size: size()} }
}

func (a *App) textFace(machine string, r fileRow, v fileShown, wrap *ui.Signal[bool]) {
	text := v.Text
	if v.next == 0 {
		text = strings.TrimSuffix(text, "\n")
	}
	buf := editor.NewBuffer(text)
	buf.SetLanguage(editor.LanguageForText(r.Name, text))
	letters := codeFont()
	st := &editor.State{Buffer: buf, ReadOnly: true, SoftWrap: wrap.Peek(), Font: ui.Untrack(letters), LineHeight: 1.5, Theme: codeTheme(), Label: r.Name,
		NoActiveLine: true, NoFolding: true, NoStickyScroll: true, NoScrollPastEnd: true, NoIndentGuides: true, GutterDigits: 2, CursorShape: editor.CursorNone}
	ui.Watch(letters, func(f, _ editor.Font) {
		st.Font = f
		st.Refresh()
	})
	ui.Watch(wrap.Get, func(on, _ bool) {
		st.SoftWrap = on
		st.Refresh()
	})
	editor.View(st).Style(s.Grow(1), s.Basis(0), s.MinHeight(0))
	if v.next == 0 {
		return
	}
	next, busy := ui.NewSignal(v.next), ui.NewSignal(false)
	c := ui.Current()
	ui.Show(func() bool { return next.Get() != 0 }, func() {
		row(s.Gap(12), s.PaddingY(8), s.NoShrink(true)).Children(func() {
			txt(func() string { return "The first " + sizeWords(next.Get()) + " of " + sizeWords(v.Size) + "." }, font.Line, tone.Text2).Style(s.Grow(1), s.Basis(0))
			button("Read more", lookPlain, func() {
				busy.Set(true)
				from := next.Peek()
				go func() {
					text, to, err := a.Hooks.Files.Text(machine, r.Path, from)
					c.Post(func() {
						busy.Set(false)
						if err != nil {
							a.say(files.Explain(machine, err).Text, nil)
							return
						}
						end := buf.Len()
						buf.Edit(editor.Edit{Start: end, End: end, Text: text})
						next.Set(to)
					})
				}()
			}).Disabled(busy)
		})
	})
}

func (a *App) pictureFace(r fileRow, v fileShown, at *ui.Signal[int]) {
	column(s.Grow(1), s.Basis(0), s.MinHeight(0), s.Radius(16), s.Overflow(s.Clip), s.Background(tone.Well)).Children(func() {
		mobile.Zoomable(ui.NewSignal(mobile.Zoom{}), mobile.ZoomOptions{Max: 8}, func() {
			pictureView(v.picture, r.Name)
		}).Style(s.Grow(1), s.Basis(0))
	})
	if v.Kind != "pdf" || v.Pages < 2 {
		return
	}
	row(s.Gap(8), s.PaddingY(8), s.Justify(s.Center), s.NoShrink(true)).Children(func() {
		step := func(d int) func() {
			return func() { at.Update(func(n int) int { return min(v.Pages, max(1, n+d)) }) }
		}
		iconButton("chevron-left", "The page before", step(-1)).Disabled(func() bool { return at.Get() <= 1 })
		txt(func() string { return "Page " + strconv.Itoa(at.Get()) + " of " + strconv.Itoa(v.Pages) }, font.Line, tone.Text2).Style(s.MinWidth(120), s.TextAlign(s.Center))
		iconButton("chevron-right", "The next page", step(1)).Disabled(func() bool { return at.Get() >= v.Pages })
	})
}

func (a *App) changesFace(patch string) {
	list, err := editor.ParsePatch(patch)
	switch {
	case err != nil || len(list) == 0 || len(list[0].Hunks) == 0:
		noFace("git says that the file changed, and shows no lines of it.")
		return
	}
	letters := codeFont()
	d := &editor.DiffState{Layout: editor.DiffUnified, Indicators: editor.DiffClassic, Font: ui.Untrack(letters), LineHeight: 1.5, Theme: codeTheme(), Wrap: true}
	d.RenderSeparator = func(sep ui.Element, x *editor.DiffSeparator) {
		if x.Lines > 0 || x.Blank {
			editor.DefaultSeparator(sep, x)
			return
		}
		sep.Style(s.Direction(s.Horizontal), s.Align(s.Center)).Children(func() { line(hunkWords(x.Header), font.Line, tone.Text2) })
	}
	d.SetPatch(list[0])
	ui.Watch(letters, func(f, _ editor.Font) {
		d.Font = f
		d.Refresh()
	})
	editor.DiffView(d).Style(s.Grow(1), s.Basis(0), s.MinHeight(0))
}

var hunkHead = regexp.MustCompile(`^@@ -(\d+)(?:,\d+)? \+(\d+)(?:,\d+)? @@ ?(.*)$`)

func hunkWords(header string) string {
	m := hunkHead.FindStringSubmatch(header)
	if m == nil {
		return header
	}
	at := m[2]
	if at == "0" {
		at = m[1]
	}
	if in := strings.TrimRight(m[3], " {"); in != "" {
		return "Line " + at + ", " + in
	}
	return "Line " + at
}
