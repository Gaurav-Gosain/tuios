package term

import (
	"time"

	"github.com/Gaurav-Gosain/mygo/v2/plugins/terminal"

	"github.com/Gaurav-Gosain/tuios/internal/guios/clipgate"
	"github.com/Gaurav-Gosain/tuios/internal/guios/settings"
)

const (
	padX = 22
	padY = 18
)

const defaultFamily = "JetBrainsMono Nerd Font Mono, JetBrains Mono, monospace"

const copyFlash = 420 * time.Millisecond

// Font returns the terminal font the settings ask for.
func Font(set settings.Settings) terminal.Font {
	family := set.FontFamily
	if family == "" {
		family = defaultFamily
	}
	f := terminal.Font{Family: family, Size: set.FontSize, Weight: set.FontWeight,
		LineHeight: set.LineHeight, Thicken: set.Thicken}
	if !set.Ligatures {
		f.Features = []string{"-calt", "-liga", "-dlig", "-clig"}
	}
	return f
}

var cursors = map[string]terminal.CursorStyle{
	"block": terminal.CursorBlock, "bar": terminal.CursorBar, "underline": terminal.CursorUnderline,
}

var clipboardReads = map[string]terminal.ClipboardAccess{
	"ask": terminal.ClipboardAsk, "allow": terminal.ClipboardAllow, "deny": terminal.ClipboardDeny,
}

var rightClicks = map[string]terminal.RightClickAction{
	"menu": terminal.RightClickContextMenu, "paste": terminal.RightClickPaste, "copyOrPaste": terminal.RightClickCopyOrPaste,
}

func options(set settings.Settings) terminal.Options {
	o := terminal.Options{
		Font:             Font(set),
		Cursor:           cursors[set.Cursor],
		NoBlink:          !set.CursorBlink,
		OptionAsAlt:      set.OptionAsAlt,
		ClipboardRead:    clipboardReads[set.Clipboard],
		RightClick:       rightClicks[set.RightClick],
		Transparent:      true,
		Padding:          terminal.Padding{X: padX, Y: padY},
		PaddingColor:     terminal.PaddingExtend,
		MinimumContrast:  set.MinContrast,
		ScrollMultiplier: terminal.ScrollMultiplier{Precision: set.ScrollPrecision, Discrete: set.ScrollDiscrete},
		Scrollback:       set.ScrollbackBytes(),
		ResizeByConn:     true,
		NoExitMessage:    true,
		CopyFlash:        copyFlash,
		NoClipboardWrite: clipgate.Off(),
		AllowClipboardWrite: func(_ string, focused bool) bool {
			return clipgate.Allows(focused)
		},
	}
	if set.CopyOnSelect {
		o.CopyOnSelect = terminal.CopyOnSelectClipboard
	}
	return o
}
