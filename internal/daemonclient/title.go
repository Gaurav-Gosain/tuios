package daemonclient

import "strings"

// SteadyTitle is a window title with every frame of a spinner as one
// character. Programs such as Claude Code and Codex draw a spinner in the title
// while they work, so two titles that differ only in its frame give the same
// SteadyTitle. Any other mark, such as the one of an agent at rest, stays.
func SteadyTitle(title string) string {
	return strings.Map(func(r rune) rune {
		switch {
		case r >= 0x2801 && r <= 0x28ff, r >= 0x25d0 && r <= 0x25d3, r >= 0x25f4 && r <= 0x25f7:
			return 0x280b
		}
		return r
	}, title)
}

// SubscribeParams are the parameters of subscribe for the events of types,
// without the spinner frames of titles when the daemon d can leave them out.
func SubscribeParams(d *DaemonHandshake, types []string) map[string]any {
	p := map[string]any{"types": types}
	if d != nil && d.SteadyTitles {
		p["steady_titles"] = true
	}
	return p
}

// Titles are the titles a watcher of the daemon's events heard last, by window
// id. The zero value is ready. It is not safe for concurrent use.
type Titles struct{ last map[string]string }

// Moved takes a window-retitled event. It reports false when only the frame of
// a spinner changed since the last one of that window.
func (t *Titles) Moved(window, title string) bool {
	title = SteadyTitle(title)
	if last, ok := t.last[window]; ok && last == title {
		return false
	}
	if t.last == nil {
		t.last = map[string]string{}
	}
	t.last[window] = title
	return true
}

// Forget drops a window that closed.
func (t *Titles) Forget(window string) { delete(t.last, window) }

// Reset drops every title, as when events were missed.
func (t *Titles) Reset() { t.last = nil }
