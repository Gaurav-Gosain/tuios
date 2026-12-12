package look

import (
	"path"
	"strconv"
	"strings"

	s "github.com/Gaurav-Gosain/mygo/v2/style"
	"github.com/Gaurav-Gosain/mygo/v2/ui"

	"github.com/Gaurav-Gosain/tuios/cmd/guios2/theme"
)

func (l *Look) facts() [][2]string {
	rows := [][2]string{
		{"Name", l.Name},
		{"Kind", KindName(l.kind)},
		{"Size", SizeText(l.size) + " (" + GroupDigits(l.size) + " bytes)"},
		{"Modified", l.mod.Format("2 Jan 2006, 15:04")},
		{"Permissions", l.mode.Perm().String()},
		{"Folder", path.Dir(strings.ReplaceAll(l.Path, "\\", "/"))},
	}
	if im := l.img; im != nil && im.w > 0 {
		rows = append(rows, [2]string{"Dimensions", strconv.Itoa(im.w) + " × " + strconv.Itoa(im.h) + " pixels"})
		if im.frames > 1 {
			rows = append(rows, [2]string{"Frames", strconv.Itoa(im.frames)})
		}
	}
	return rows
}

// Facts shows rows of a name and a value, as the details of a file.
func Facts(rows [][2]string, width float32) {
	ui.Column().Style(s.MaxWidth(width), s.Width(s.Fill), s.Gap(2)).Children(func() {
		for _, r := range rows {
			ui.Row().Style(s.Gap(16), s.PaddingY(5), s.Align(s.Start)).Children(func() {
				ui.Text(r[0]).Style(s.FontSize(12), s.TextColor(theme.Text3), s.Width(120), s.NoShrink(true))
				ui.Text(r[1]).Style(s.FontSize(13), s.TextColor(theme.Text), s.Shrink(1), s.MinWidth(0), s.BreakAll(true))
			})
		}
	})
}

func (l *Look) detailsBody() {
	ui.ScrollView().Style(s.Grow(1), s.Width(s.Fill), s.MinHeight(0)).Children(func() {
		ui.Column().Style(s.Padding(20)).Children(func() {
			Facts(l.facts(), 520)
		})
	})
}
