package cli

import (
	"strings"

	"tuios.dev/cell"
	"tuios.dev/ui"
	"tuios.dev/ui/hit"
	"tuios.dev/ui/kit"
	"tuios.dev/ui/token"
)

func runConfirm(args []string, io IO) int {
	fs := newFlags("confirm", "confirm [FLAGS] QUESTION",
		"Ask a yes or no question. The exit status is 0 for yes and 1 for no.", io)
	yes := fs.String("yes", "Yes", "the label of the yes button")
	no := fs.String("no", "No", "the label of the no button")
	startNo := fs.Bool("default-no", false, "select the no button first")
	if code, ok := fs.parse(args); !ok {
		return code
	}
	question := strings.Join(fs.Args(), " ")
	if question == "" {
		question = "Are you sure?"
	}
	host, code, ok := fs.open(3)
	if !ok {
		return code
	}
	defer host.Close()

	ids := [2]hit.ID{hit.Key("kit.yes"), hit.Key("kit.no")}
	labels := [2]string{*yes, *no}
	pick, answer := 0, -1
	if *startNo {
		pick = 1
	}
	draw := func(f *ui.Frame) {
		f.FillSlot(f.Rect(), ui.Surface, 0)
		f.TextCut(1, 0, question, f.Style(ui.TextStrong, 0), f.Buf.W-2)
		x := 1
		for i, l := range labels {
			kind, st := kit.Secondary, token.State(0)
			if i == pick {
				kind, st = kit.Primary, token.Focused
			}
			if f.Hovered(ids[i]) {
				st |= token.Hover
			}
			w := kit.Button(f, x, 1, l, kind, st)
			f.Region(hit.Region{Rect: cell.Rect{X: x, Y: 1, W: w, H: 1}, ID: ids[i], Kind: hit.Button, Cursor: hit.CursorPointer})
			x += w + 2
		}
		kit.Hints(f, cell.Rect{X: 1, Y: 2, W: f.Buf.W - 2, H: 1}, []kit.Hint{
			{Key: "y", Label: strings.ToLower(*yes), Priority: 3},
			{Key: "n", Label: strings.ToLower(*no), Priority: 3},
			{Key: "←→", Label: "move", Priority: 1},
			{Key: "↵", Label: "choose", Priority: 2},
			{Key: "esc", Label: "cancel", Priority: 2},
		}, 2)
	}
	_ = host.Run(draw, func(ev ui.Event) bool {
		switch {
		case ev.Is("esc", "ctrl+c", "q"):
			return true
		case ev.Is("y", "Y"):
			answer = 0
		case ev.Is("n", "N"):
			answer = 1
		case ev.Is("left", "right", "tab", "shift+tab", "h", "l"):
			pick = 1 - pick
		case ev.Is("enter", "space"):
			answer = pick
		case ev.Kind == ui.MouseEvent && ev.Mouse.Action == ui.Press && ev.Mouse.Button == ui.Left:
			for i, id := range ids {
				if host.Frame.Hovered(id) {
					answer = i
				}
			}
		}
		return answer >= 0
	})
	switch answer {
	case 0:
		return OK
	case 1:
		return No
	}
	return Cancel
}
