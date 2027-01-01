package phone

import (
	"cmp"
	"path"
	"slices"
	"strings"
	"unicode"

	s "github.com/Gaurav-Gosain/mygo/v2/style"
	"github.com/Gaurav-Gosain/mygo/v2/ui"

	"github.com/Gaurav-Gosain/tuios/internal/appui"
	dc "github.com/Gaurav-Gosain/tuios/internal/daemonclient"
)

func windowTitle(w dc.WindowRow) string {
	return cmp.Or(ownName(w), plainName(w))
}

func ownName(w dc.WindowRow) string {
	for _, name := range []string{w.DisplayName, w.Title} {
		if name != "" && !defaultTitle(name, w.ID) {
			return name
		}
	}
	return ""
}

func agentWindow(w dc.WindowRow) bool {
	return w.Harness != "" || w.Agent != "" && w.Agent != "none"
}

func (a *App) windowsOf(machine, session string, agents bool) ([]dc.WindowRow, error) {
	ws, err := a.B.Windows(machine, session)
	ws = slices.Clone(ws)
	used := map[string]int{}
	for i := range ws {
		w := &ws[i]
		if !agents && agentWindow(*w) {
			w.DisplayName, w.Title, w.Foreground = w.CustomName, "", ""
			w.Harness, w.Agent = "", ""
		}
		if defaultTitle(w.Title, w.ID) {
			w.Title = ""
		}
		if w.DisplayName = ownName(*w); w.DisplayName != "" {
			used[w.DisplayName]++
		}
	}
	for i := range ws {
		w := &ws[i]
		if w.DisplayName != "" {
			continue
		}
		name := plainName(*w)
		if used[name]++; used[name] > 1 {
			name += " " + itoa(used[name])
		}
		w.DisplayName = name
	}
	return ws, err
}

func defaultTitle(title, id string) bool {
	return len(id) >= 8 && title == "Terminal "+id[:8]
}

var shells = []string{"sh", "bash", "zsh", "fish", "dash", "ksh", "nu", "tcsh", "pwsh"}

func programOf(w dc.WindowRow) string {
	if words := strings.Fields(w.Foreground); len(words) > 0 {
		if f := strings.TrimPrefix(path.Base(words[0]), "-"); !slices.Contains(shells, f) {
			return f
		}
	}
	return ""
}

func plainName(w dc.WindowRow) string {
	if f := programOf(w); f != "" {
		return f
	}
	dir := strings.TrimRight(w.Cwd, "/")
	switch parent := path.Dir(dir); {
	case w.Cwd == "":
		return "Shell"
	case dir == "":
		return "/"
	case dir == "/root", parent == "/home", parent == "/Users":
		return "~"
	}
	return path.Base(dir)
}

func harnessName(h string) string {
	h = strings.ToLower(h)
	switch {
	case strings.Contains(h, "claude"):
		return "claude"
	case strings.Contains(h, "codex"):
		return "codex"
	case strings.Contains(h, "gemini"):
		return "gemini"
	}
	return h
}

func named(name func() string, f appui.Font, c s.Color) ui.Element {
	return ui.Spans(func() []ui.Span { return nameSpans(name()) }).
		Style(face(f), s.TextColor(c), shortLine())
}

func nameSpans(name string) []ui.Span {
	var spans []ui.Span
	add := func(text string, own bool) {
		if text == "" {
			return
		}
		face := s.Font(UIFont)
		if own {
			_ = terminalFonts()
			face = s.Font(symbolsFont)
		}
		spans = append(spans, ui.Span{Text: text, Style: face})
	}
	start, own := 0, false
	for i, r := range name {
		if is := unicode.Is(unicode.Co, r); is != own {
			add(name[start:i], own)
			start, own = i, is
		}
	}
	add(name[start:], own)
	return spans
}
