package main

import (
	"fmt"
	"io"
	"strings"
	"time"

	"github.com/Gaurav-Gosain/tuios/internal/errfmt"
	"github.com/Gaurav-Gosain/tuios/internal/kitlook"
	"github.com/Gaurav-Gosain/tuios/internal/theme"
	"github.com/Gaurav-Gosain/tuios/skills"
	"tuios.dev/cell"
	"tuios.dev/ui"
	"tuios.dev/ui/cli/term"
	"tuios.dev/ui/kit"
)

const helpSearchMax = 5

func runHelpSearch(w io.Writer, query string) error {
	found := skills.Search(query, helpSearchMax)
	if len(found) == 0 {
		return errfmt.Errorf("no help matches %q. Run tuios help to list the commands, or tuios --skill all to read the whole guide", query)
	}
	best := found[0]
	if term.IsTerminal(w) {
		if err := printHelpSection(w, best); err != nil {
			return err
		}
	} else {
		if _, err := fmt.Fprintln(w, strings.TrimRight(best.Text, "\n")); err != nil {
			return err
		}
	}
	fmt.Fprintf(w, "\nFrom tuios --skill %s.\n", best.Topic)
	if len(found) > 1 {
		fmt.Fprintln(w, "Other matches:")
		for _, s := range found[1:] {
			fmt.Fprintf(w, "  %s: %s\n", s.Topic, s.Heading)
		}
	}
	return nil
}

func printHelpSection(w io.Writer, s skills.Section) error {
	width := min(term.Width(w, 100), 100)
	th := kitlook.Theme(theme.UIPtr())
	md := kit.Markdown{Source: s.Text}
	measure := ui.NewFrame(width, 1, th)
	h := md.Height(measure, width-1)
	f := ui.NewFrame(width, max(h, 1), th)
	f.Glyph = kitlook.Glyphs(true)
	f.Begin(time.Now())
	md.Draw(f, cell.Rect{W: width, H: h})
	f.End()
	return term.Print(w, f)
}
