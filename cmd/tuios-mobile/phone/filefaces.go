package phone

import (
	"bytes"
	"path"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	s "github.com/Gaurav-Gosain/mygo/v2/style"
	"github.com/Gaurav-Gosain/mygo/v2/ui"

	"github.com/Gaurav-Gosain/tuios/cmd/tuios-mobile/files"
	"github.com/Gaurav-Gosain/tuios/cmd/tuios-mobile/page"
)

var filling = s.Of(s.Grow(1), s.Basis(0), s.MinHeight(0))

func (a *App) cardFace(machine string, r fileRow, v fileShown) {
	kind := fileKind(r.Name, v.Mime)
	word := "Open with another app"
	if kind == "Sound" || kind == "Video" {
		word = "Play"
	}
	why := v.Note
	if v.NoTool != "" && why == "" && v.Kind != "pdf" {
		why = "Install " + v.NoTool + " on " + machine + " to see a picture of it here."
	}
	ui.ScrollView().Style(filling, columnStyle).Children(func() {
		column(s.Padding(20), s.Margin(4, 0, 16, 0), s.Gap(16), s.Radius(20), s.Background(tone.Raised)).Children(func() {
			if v.picture.Has() {
				column(s.Radius(14), s.Overflow(s.Clip), s.Background(tone.Well)).Children(func() {
					v.picture.View().Fit(ui.Contain).Label(r.Name).Style(s.Width(s.Fill), s.Height(190))
				})
			}
			column(s.Gap(4)).Children(func() {
				txt(r.Name, font.Name, tone.Text).Selectable()
				txt(func() string {
					words := kind + ", " + sizeWords(v.Size)
					if v.DurationMs > 0 {
						words += ", " + lengthWords(time.Duration(v.DurationMs)*time.Millisecond)
					}
					return words
				}, font.Line, tone.Text2)
				if v.MTime > 0 {
					txt(func() string { return "Changed " + whenWords(a.now(), time.UnixMilli(v.MTime)) }, font.Line, tone.Text2)
				}
			})
			if why != "" {
				txt(why, font.Line, tone.Text2)
			}
			if len(v.Head) > 0 && kind != "Sound" && kind != "Video" {
				column(s.Gap(8)).Children(func() {
					txt("The first bytes", font.Line, tone.Text2)
					withMark(column(s.Overflow(s.ScrollX), s.Align(s.Start)), MarkWide).Children(func() {
						mono(headLines(v.Head), font.Small, tone.Text).Style(s.NoWrap(true), s.NoShrink(true)).Selectable()
					})
				})
			}
			if a.Hooks.CanOpen {
				button(word, lookPlain, func() { a.want(machine, r.Path, files.ToOpen) })
			}
		})
	})
}

func lengthWords(d time.Duration) string {
	n := int(d.Round(time.Second).Seconds())
	if n >= 3600 {
		return strconv.Itoa(n/3600) + ":" + two(n/60%60) + ":" + two(n%60)
	}
	return strconv.Itoa(n/60) + ":" + two(n%60)
}

func two(n int) string {
	if n < 10 {
		return "0" + strconv.Itoa(n)
	}
	return strconv.Itoa(n)
}

func (a *App) insideFace(v fileShown) {
	type inside struct {
		at int
		files.Inside
	}
	list := make([]inside, 0, len(v.Entries))
	for i, e := range v.Entries {
		list = append(list, inside{i, e})
	}
	head := countOf(len(list), "name", "names") + " inside"
	if v.Capped {
		head = "The first " + strconv.Itoa(len(list)) + " names inside"
	}
	txt(head, font.Line, tone.Text2).Style(s.PaddingY(8))
	ui.List(list, func(e inside) int { return e.at }, func(e inside, _ ui.ListRow) {
		row(s.Gap(12), s.MinHeight(52), s.PaddingY(6), s.Width(s.Fill)).Children(func() {
			name, glyph := strings.TrimSuffix(e.Name, "/"), "file-text"
			if e.Dir {
				glyph = "folder"
			}
			Icon(glyph, 20, tone.Text2)
			column(s.Grow(1), s.Basis(0), s.MinWidth(0)).Children(func() {
				line(path.Base(name), font.Body, tone.Text)
				if in := path.Dir(name); in != "." && in != "/" {
					line(in, font.Line, tone.Text2)
				}
			})
			if !e.Dir {
				line(sizeWords(e.Size), font.Line, tone.Text2).Style(s.NoShrink(true))
			}
		})
	}).EstimatedRowHeight(56).Style(filling)
}

func isNumber(v string) bool {
	_, err := strconv.ParseFloat(strings.TrimRight(strings.ReplaceAll(strings.TrimLeft(strings.TrimSpace(v), "$€£"), ",", ""), "% "), 64)
	return err == nil
}

func (a *App) tableFace(cells [][]string) {
	head, body := cells[0], cells[1:]
	cols := 0
	for _, r := range cells {
		cols = max(cols, len(r))
	}
	cols = min(cols, 200)
	wide, numbers := make([]float32, cols), make([]bool, cols)
	size := ui.Untrack(textSize(font.Line))
	for c := range cols {
		most, seen, count := 0, 0, 0
		for i, r := range cells[:min(len(cells), 200)] {
			if c >= len(r) || r[c] == "" {
				continue
			}
			most = max(most, utf8.RuneCountInString(r[c]))
			if i > 0 {
				seen++
				if isNumber(r[c]) {
					count++
				}
			}
		}
		wide[c] = min(max(float32(most)*size*0.6+26, 64), size*17)
		numbers[c] = seen > 0 && count*10 >= seen*9
	}
	total := float32(0)
	for _, w := range wide {
		total += w
	}
	at := func(r []string, c int) string {
		if c < len(r) {
			return strings.ReplaceAll(r[c], "\n", " ")
		}
		return ""
	}
	cellsOf := func(r []string, f s.Attr) {
		for c := range cols {
			el := line(at(r, c), font.Line, tone.Text).Style(s.Width(wide[c]), s.NoShrink(true), s.PaddingX(12), f)
			if numbers[c] {
				el.Style(s.TextAlign(s.End), s.FontFeatures("tnum"))
			}
		}
	}
	type numbered struct {
		at    int
		cells []string
	}
	list := make([]numbered, len(body))
	for i, r := range body {
		list[i] = numbered{i, r}
	}
	txt(countOf(len(body), "row", "rows")+", "+countOf(cols, "column", "columns"), font.Line, tone.Text2).Style(s.PaddingY(8))
	withMark(column(filling, s.Overflow(s.ScrollX), s.Align(s.Start)), MarkWide).Children(func() {
		column(filling, s.Width(total), s.NoShrink(true)).Role(ui.RoleTable).Children(func() {
			row(s.MinHeight(44), s.Background(tone.Fill), s.Radius(10), s.NoShrink(true)).Children(func() { cellsOf(head, s.FontWeight(s.Semibold)) })
			ui.List(list, func(r numbered) int { return r.at }, func(r numbered, _ ui.ListRow) {
				tap("Row "+strconv.Itoa(r.at+1), func() { a.fs.show(rowMenu(r.at, head, r.cells, cols)) }).
					Style(s.Direction(s.Horizontal), s.Align(s.Center), s.Width(total), s.Radius(10)).Children(func() { cellsOf(r.cells, s.Of()) })
			}).EstimatedRowHeight(44).Style(filling)
		})
	})
}

func rowMenu(at int, head, cells []string, cols int) *fileMenu {
	return &fileMenu{title: "Row " + strconv.Itoa(at+1), lines: cols, body: func() {
		column(s.Gap(14), s.PaddingBottom(12)).Selectable().Children(func() {
			for c := range min(cols, len(cells)) {
				name := "Column " + strconv.Itoa(c+1)
				if c < len(head) && head[c] != "" {
					name = head[c]
				}
				column(s.Gap(2)).Children(func() {
					txt(name, font.Line, tone.Text2)
					txt(cells[c], font.Body, tone.Text)
				})
			}
		})
	}}
}

const (
	openKids  = 60
	treeStep  = 16
	treeSteps = 10
)

func (a *App) treeFace(root *treeNode) {
	open := map[*treeNode]bool{}
	type shown struct {
		n    *treeNode
		deep int
		open bool
	}
	if len(root.kids) > 0 {
		open[root] = true
		for _, k := range root.kids {
			open[k] = len(root.kids) <= openKids && len(k.kids) <= openKids
		}
	}
	flat := func() []shown {
		var out []shown
		var see func(n *treeNode, deep int)
		see = func(n *treeNode, deep int) {
			out = append(out, shown{n, deep, open[n]})
			if open[n] {
				for _, k := range n.kids {
					see(k, deep+1)
				}
			}
		}
		see(root, 0)
		return out
	}
	rows := ui.NewSignalFunc(flat(), func(x, y []shown) bool { return false })
	press := func(n *treeNode) {
		if len(n.kids) == 0 {
			a.fs.show(a.valueMenu(n))
			return
		}
		open[n] = !open[n]
		rows.Set(flat())
	}
	ui.List(rows, func(r shown) *treeNode { return r.n }, func(r shown, _ ui.ListRow) {
		n := r.n
		name := n.key
		if name == "" {
			name = "The whole file"
		}
		tap(name, func() { press(n) }).Style(s.Direction(s.Horizontal), s.Align(s.Start), s.Gap(6), s.Width(s.Fill), s.Radius(10),
			s.Padding(10, 4, 10, float32(min(r.deep, treeSteps)*treeStep))).Children(func() {
			row(s.Width(20), s.Height(func() s.Length { return s.Px(textSize(font.Small)() * 1.5) }), s.NoShrink(true)).Children(func() {
				if len(n.kids) == 0 {
					return
				}
				glyph := "chevron-right"
				if r.open {
					glyph = "chevron-down"
				}
				Icon(glyph, 16, tone.Text2)
			})
			ui.RichText(func() {
				if n.parent != nil {
					c := tone.Accent
					if !n.keyed {
						c = tone.Text3
					}
					ui.Text(n.key + ": ").Style(s.TextColor(c))
				}
				n.value()
			}).Style(monoFace(font.Small), s.TextColor(tone.Text), s.MaxLines(4), s.Grow(1), s.Basis(0), s.MinWidth(0))
		})
	}).EstimatedRowHeight(44).Style(filling)
}

func (n *treeNode) value() {
	switch n.kind {
	case '{':
		ui.Text("{ " + countOf(len(n.kids), "name", "names") + " }").Style(s.TextColor(tone.Text2))
	case '[':
		ui.Text("[ " + countOf(len(n.kids), "item", "items") + " ]").Style(s.TextColor(tone.Text2))
	case '"':
		ui.Text(strconv.Quote(clip(n.text, 400))).Style(s.TextColor(tone.Ok))
	case '0':
		ui.Text(n.text).Style(s.TextColor(tone.Need))
	default:
		ui.Text(n.text).Style(s.TextColor(tone.Work))
	}
}

func clip(t string, most int) string {
	if utf8.RuneCountInString(t) <= most {
		return t
	}
	return string([]rune(t)[:most]) + "…"
}

func (a *App) valueMenu(n *treeNode) *fileMenu {
	title := n.key
	if title == "" {
		title = "Value"
	}
	take := func(text, said string) {
		a.fs.hide()
		if a.Hooks.Copy != nil {
			a.Hooks.Copy(text)
		}
		a.say(said, nil)
	}
	return &fileMenu{title: title, body: func() {
		txt(clip(n.text, 20000), font.Body, tone.Text).Style(s.BreakAll(true)).Selectable()
		if where := n.where(); where != "" {
			mono(where, font.Small, tone.Text2).Style(s.BreakAll(true)).Selectable()
			button("Copy the path of the value", lookPlain, func() { take(where, "Copied the path.") })
		}
		button("Copy the value", lookMain, func() { take(n.text, "Copied the value.") })
	}}
}

func (a *App) fontFace(v fileShown, name string) {
	family := "file " + strconv.FormatInt(v.MTime, 36) + strconv.FormatInt(int64(len(v.font)), 36) + " " + name
	if err := ui.RegisterFont(bytes.Clone(v.font), family); err != nil {
		noFace("This font is not one that the device can draw.")
		return
	}
	ui.ScrollView().Style(filling, columnStyle).Children(func() {
		column(s.Gap(20), s.Padding(12, 0, 24, 0)).Selectable().Children(func() {
			for _, k := range []struct {
				size float32
				text string
			}{{44, "Aa Bb Cc"}, {28, "The quick brown fox jumps over the lazy dog"}, {20, "ABCDEFGHIJKLMNOPQRSTUVWXYZ"}, {20, "abcdefghijklmnopqrstuvwxyz"}, {20, "0123456789 ( ) [ ] { } & @ # % ! ? = + - * /"}, {17, "The quick brown fox jumps over the lazy dog. 0123456789"}, {13, "The quick brown fox jumps over the lazy dog. 0123456789"}} {
				ui.Text(k.text).Style(s.Font(family), s.FontSize(k.size), s.TextColor(tone.Text), s.LineHeight(1.3))
			}
		})
	})
}

func pictureView(p page.Picture, name string) ui.Element {
	return p.View().Fit(ui.Contain).Label(name).Style(s.Width(s.Fill), s.Height(s.Fill))
}
