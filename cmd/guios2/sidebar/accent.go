package sidebar

import (
	"strings"

	s "github.com/Gaurav-Gosain/mygo/v2/style"

	"github.com/Gaurav-Gosain/tuios/cmd/guios/locales"
)

var accentNames = []string{"red", "yellow", "green", "cyan", "blue", "magenta"}

var accentHues = map[string]float32{"red": 25, "yellow": 85, "green": 150, "cyan": 200, "blue": 255, "magenta": 325, "purple": 325}

var accentLabels = map[string]func() string{
	"red": locales.ColourRed, "yellow": locales.ColourYellow, "green": locales.ColourGreen,
	"cyan": locales.ColourCyan, "blue": locales.ColourBlue, "magenta": locales.ColourMagenta,
}

func accentColor(name string) (s.Color, bool) {
	name = strings.TrimSpace(strings.ToLower(name))
	if name == "" {
		return s.Color{}, false
	}
	if strings.HasPrefix(name, "#") && len(name) == 7 {
		return s.Hex(name), true
	}
	bright := strings.HasPrefix(name, "bright ")
	h, ok := accentHues[strings.TrimPrefix(name, "bright ")]
	if !ok {
		return s.Color{}, false
	}
	l := float32(0.7)
	if bright {
		l = 0.8
	}
	return s.Oklch(l, 0.13, h).SRGB(), true
}

func sameAccent(a, b string) bool {
	return strings.TrimPrefix(strings.ToLower(a), "bright ") == strings.TrimPrefix(strings.ToLower(b), "bright ")
}
