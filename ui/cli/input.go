package cli

import (
	"fmt"

	"tuios.dev/cell"
	"tuios.dev/ui"
	"tuios.dev/ui/hit"
	"tuios.dev/ui/kit"
	"tuios.dev/ui/token"
)

func runInput(args []string, sio IO) int {
	fs := newFlags("input", "input [FLAGS]",
		"Ask for one line of text and print it.", sio)
	header := fs.String("header", "", "a title above the field")
	placeholder := fs.String("placeholder", "Type here", "the text an empty field shows")
	value := fs.String("value", "", "the text the field starts with")
	password := fs.Bool("password", false, "hide the text as it is typed")
	if code, ok := fs.parse(args); !ok {
		return code
	}
	in := &kit.Input{ID: hit.Key("kit.input"), Placeholder: *placeholder, Name: "input"}
	in.SetValue(*value)
	if *password {
		in.Mask = '•'
		in.Secret = true
	}
	top := 0
	if *header != "" {
		top = 1
	}
	host, code, ok := fs.open(top + 4)
	if !ok {
		return code
	}
	done := false
	_ = host.Run(func(f *ui.Frame) {
		f.FillSlot(f.Rect(), ui.Surface, 0)
		w := f.Buf.W
		if top > 0 {
			f.TextCut(1, 0, *header, f.Style(ui.TextStrong, 0), w-2)
		}
		in.Draw(f, cell.Rect{X: 1, Y: top + 1, W: w - 2, H: 1}, token.Focused)
		kit.Hints(f, cell.Rect{X: 1, Y: top + 3, W: w - 2, H: 1}, []kit.Hint{
			{Key: "↵", Label: "done", Priority: 3}, {Key: "esc", Label: "cancel", Priority: 2},
		}, 2)
	}, func(ev ui.Event) bool {
		if ev.Is("ctrl+c") {
			return true
		}
		switch in.Update(ev).Kind {
		case ui.Activate:
			done = true
			return true
		case ui.Dismiss:
			return true
		}
		return false
	})
	host.Close()
	if !done {
		return Cancel
	}
	fmt.Fprintln(sio.Out, in.Value())
	return OK
}

func runWrite(args []string, sio IO) int {
	fs := newFlags("write", "write [FLAGS]",
		"Ask for text on several lines and print it. Press ctrl+d when it is done.", sio)
	header := fs.String("header", "", "a title above the field")
	placeholder := fs.String("placeholder", "Write here", "the text an empty field shows")
	value := fs.String("value", "", "the text the field starts with")
	rows := fs.Int("height", 5, "the rows the field shows")
	if code, ok := fs.parse(args); !ok {
		return code
	}
	t := kit.NewTextarea()
	t.ID, t.Placeholder, t.SubmitKey = hit.Key("kit.write"), *placeholder, "ctrl+d"
	t.MinRows, t.MaxRows = max(*rows, 1), max(*rows, 1)
	t.SetValue(*value)
	top := 0
	if *header != "" {
		top = 1
	}
	h := max(*rows, 1)
	host, code, ok := fs.open(top + h + 3)
	if !ok {
		return code
	}
	done := false
	_ = host.Run(func(f *ui.Frame) {
		f.FillSlot(f.Rect(), ui.Surface, 0)
		w := f.Buf.W
		if top > 0 {
			f.TextCut(1, 0, *header, f.Style(ui.TextStrong, 0), w-2)
		}
		t.Draw(f, cell.Rect{X: 1, Y: top + 1, W: w - 2, H: h}, token.Focused)
		kit.Hints(f, cell.Rect{X: 1, Y: top + h + 2, W: w - 2, H: 1}, []kit.Hint{
			{Key: "ctrl+d", Label: "done", Priority: 3}, {Key: "esc", Label: "cancel", Priority: 2},
		}, 2)
	}, func(ev ui.Event) bool {
		if ev.Is("ctrl+c") {
			return true
		}
		switch t.Update(ev).Kind {
		case ui.Activate:
			done = true
			return true
		case ui.Dismiss:
			return true
		}
		return false
	})
	host.Close()
	if !done {
		return Cancel
	}
	fmt.Fprintln(sio.Out, t.Value())
	return OK
}
