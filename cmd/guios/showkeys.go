package main

import (
	"runtime"
	"slices"
	"strings"
	"time"
	"unicode"

	"github.com/Gaurav-Gosain/mygo/ui"

	"github.com/Gaurav-Gosain/tuios/internal/config"

	"github.com/Gaurav-Gosain/tuios/cmd/guios/locales"
)

const keycastFor = 3 * time.Second

type castKey struct {
	mods   []string
	key    string
	count  int
	at     time.Time
	leader bool
}

type keycast struct {
	on      *bool
	keys    []castKey
	keyText bool
}

func (a *App) keycastOn() bool {
	if a.cast.on != nil {
		return *a.cast.on
	}
	return a.set.ShowKeys
}

func (a *App) toggleKeycast() {
	on := !a.keycastOn()
	a.cast.on, a.cast.keys = &on, nil
	if !on {
		a.toast(locales.ShowKeysOff())
	}
}

func (a *App) keycastCount() int {
	if n := a.set.ShowKeyCount; n >= config.ShowKeyCountMin && n <= config.ShowKeyCountMax {
		return n
	}
	return config.ShowKeyCountDefault
}

func (a *App) seeInput(ev ui.InputEvent) {
	switch ev.Kind {
	case ui.InputKeyDown, ui.InputPointerDown, ui.InputText:
	default:
		return
	}
	a.saver.last = time.Now()
	if !a.keycastOn() {
		return
	}
	switch ev.Kind {
	case ui.InputText:
		if a.cast.keyText {
			a.cast.keyText = false
			return
		}
		for _, r := range ev.Text {
			if mods, key, ok := castText(r); ok {
				a.castKey(mods, key, false)
			}
		}
		return
	case ui.InputKeyDown:
	default:
		return
	}
	mods, key, ok := castName(ev.Mods, ev.Key)
	if !ok {
		return
	}
	a.cast.keyText = ev.Mods&(ui.Ctrl|ui.Alt|ui.Super) == 0 && (key == "Space" || len([]rune(key)) == 1)
	chord, _ := keyString(ev.Mods, ev.Key)
	a.castKey(mods, key, chord != "" && chord == a.tk.leader)
}

func (a *App) castKey(mods []string, key string, leader bool) {
	now := time.Now()
	if n := len(a.cast.keys); n > 0 {
		last := &a.cast.keys[n-1]
		if last.key == key && slices.Equal(last.mods, mods) && now.Sub(last.at) < keycastFor {
			last.count++
			last.at = now
			a.invalidate()
			return
		}
	}
	a.cast.keys = append(a.cast.keys, castKey{mods: mods, key: key, count: 1, at: now, leader: leader})
	if extra := len(a.cast.keys) - a.keycastCount(); extra > 0 {
		a.cast.keys = slices.Delete(a.cast.keys, 0, extra)
	}
	a.invalidate()
}

var castKeyNames = map[ui.Key]string{
	ui.KeyEnter: "Enter", ui.KeyEscape: "Esc", ui.KeyTab: "Tab", ui.KeyBackspace: "Backspace",
	ui.KeyDelete: "Delete", ui.KeyUp: "↑", ui.KeyDown: "↓", ui.KeyLeft: "←", ui.KeyRight: "→",
	ui.KeyHome: "Home", ui.KeyEnd: "End", ui.KeyPageUp: "PgUp", ui.KeyPageDown: "PgDn", ui.KeySpace: "Space",
}

func castText(r rune) ([]string, string, bool) {
	switch {
	case r == ' ':
		return nil, "Space", true
	case unicode.IsControl(r):
		return nil, "", false
	case unicode.IsUpper(r):
		shift := "Shift"
		if runtime.GOOS == "darwin" {
			shift = "⇧"
		}
		return []string{shift}, string(r), true
	}
	return nil, strings.ToUpper(string(r)), true
}

func castName(mods ui.Modifiers, key ui.Key) ([]string, string, bool) {
	name := castKeyNames[key]
	if name == "" {
		k, ok := keyString(0, key)
		if !ok {
			return nil, "", false
		}
		name = k
		if len([]rune(k)) == 1 {
			name = strings.ToUpper(k)
		}
	}
	mac := runtime.GOOS == "darwin"
	var out []string
	add := func(on bool, macName, other string) {
		if !on {
			return
		}
		if mac {
			out = append(out, macName)
		} else {
			out = append(out, other)
		}
	}
	add(mods&ui.Ctrl != 0, "⌃", "Ctrl")
	add(mods&ui.Alt != 0, "⌥", "Alt")
	add(mods&ui.Shift != 0, "⇧", "Shift")
	add(mods&ui.Super != 0, "⌘", "Super")
	return out, name, true
}

func (k castKey) label() string {
	sep := "+"
	if runtime.GOOS == "darwin" {
		sep = ""
	}
	s := strings.Join(k.mods, sep)
	if s != "" && sep != "" {
		s += sep
	}
	return s + k.key
}

func (a *App) keycastView(c *ui.Context, pal *palette) {
	if !a.keycastOn() {
		return
	}
	now := c.Now()
	a.cast.keys = slices.DeleteFunc(a.cast.keys, func(k castKey) bool { return now.Sub(k.at) > keycastFor })
	if len(a.cast.keys) == 0 {
		return
	}
	c.After(keycastFor - now.Sub(a.cast.keys[0].at))
	ui.Overlay(c.Key("keycast"), func() {
		ui.Row(c.Key("keycast-row")).Absolute().Left(0).Right(sp6).Bottom(sp6).Justify(ui.End).PassThrough().Children(func() {
			bar := floating(ui.Row(c.Key("keycast-bar")).Padding(6).Gap(6).Radius(rCard).Background(pal.popover).AlignItems(ui.Center), pal)
			bar.Label(locales.ShowKeysLabel()).PassThrough()
			bar.Children(func() {
				for i, k := range a.cast.keys {
					castCap(c.Key("cap"+itoa(i)), pal, k)
				}
			})
		})
	})
}

func castCap(c *ui.Context, pal *palette, k castKey) {
	cap := ui.Row(c).Height(30).MinWidth(30).Padding(0, 10).Gap(6).Radius(rControl).AlignItems(ui.Center).Justify(ui.Center).Shrink(0)
	if k.leader {
		cap.Border(1.5, pal.accent)
	} else {
		cap.Background(pal.kbd).Border(1, pal.kbdBorder)
	}
	cap.Children(func() {
		ui.Text(c, k.label()).FontSize(fsTitle).FontWeight(wMedium).TextColor(pal.text).SingleLine().Label(k.label())
		if k.count > 1 {
			ui.Text(c, "×"+itoa(k.count)).FontSize(fsSmall).TextColor(pal.textFaint).SingleLine()
		}
	})
}
