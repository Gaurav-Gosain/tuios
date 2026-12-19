package app

import "github.com/charmbracelet/x/ansi"

func kitPlain(m *OS, id, content string) string {
	if s := m.kit.of(id, content); s != nil {
		return s.frame.Buf.String()
	}
	return ansi.Strip(content)
}
