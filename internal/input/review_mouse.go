package input

import (
	"strconv"
	"strings"
	"unicode/utf8"

	tea "charm.land/bubbletea/v2"
	"github.com/Gaurav-Gosain/tuios/internal/app"
)

func handleReviewMouseClick(msg tea.MouseClickMsg, o *app.OS) (*app.OS, tea.Cmd) {
	if msg.Button != tea.MouseLeft {
		return o, nil
	}
	if key := o.ReviewHintKeyAt(msg.X, msg.Y); key != "" {
		if press, ok := hintKeyPress(key); ok {
			return handleReviewInput(press, o)
		}
		return o, nil
	}
	o.ReviewMouseClick(msg.X, msg.Y)
	return o, nil
}

var hintKeyNames = map[string]rune{
	"enter": tea.KeyEnter, "esc": tea.KeyEscape, "tab": tea.KeyTab,
	"space": tea.KeySpace, "backspace": tea.KeyBackspace,
	"up": tea.KeyUp, "down": tea.KeyDown, "left": tea.KeyLeft, "right": tea.KeyRight,
	"pgup": tea.KeyPgUp, "pgdown": tea.KeyPgDown, "home": tea.KeyHome, "end": tea.KeyEnd,
}

func hintKeyPress(key string) (tea.KeyPressMsg, bool) {
	var mod tea.KeyMod
	for {
		switch {
		case strings.HasPrefix(key, "ctrl+") && len(key) > len("ctrl+"):
			mod |= tea.ModCtrl
			key = key[len("ctrl+"):]
			continue
		case strings.HasPrefix(key, "alt+") && len(key) > len("alt+"):
			mod |= tea.ModAlt
			key = key[len("alt+"):]
			continue
		case strings.HasPrefix(key, "shift+") && len(key) > len("shift+"):
			mod |= tea.ModShift
			key = key[len("shift+"):]
			continue
		}
		break
	}
	if code, ok := hintKeyNames[key]; ok {
		press := tea.KeyPressMsg{Code: code, Mod: mod}
		if code == tea.KeySpace && mod == 0 {
			press.Text = " "
		}
		return press, true
	}
	if digits, ok := strings.CutPrefix(key, "f"); ok && digits != "" && digits[0] != '0' {
		if n, err := strconv.Atoi(digits); err == nil && n >= 1 && n <= int(tea.KeyF63-tea.KeyF1)+1 {
			return tea.KeyPressMsg{Code: tea.KeyF1 + rune(n-1), Mod: mod}, true
		}
	}
	r, size := utf8.DecodeRuneInString(key)
	if r == utf8.RuneError || size != len(key) {
		return tea.KeyPressMsg{}, false
	}
	press := tea.KeyPressMsg{Code: r, Mod: mod}
	if mod&^tea.ModShift == 0 {
		press.Text = key
	}
	return press, true
}
