package phone

import (
	"cmp"
	"maps"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"
)

const queuedTexts = 64

type queuedKey struct{ talk, id string }

type queuedText struct {
	text, daemon string
	at           int
	to           recipient
}

func (a *App) keepQueuedText(r Route, daemon, id, text string, to recipient) {
	if a.sends.texts == nil {
		a.sends.texts = map[queuedKey]queuedText{}
	}
	a.sends.kept++
	a.sends.texts[queuedKey{r.key(), id}] = queuedText{text, daemon, a.sends.kept, to}
	if len(a.sends.texts) > queuedTexts {
		oldest := slices.MinFunc(slices.Collect(maps.Keys(a.sends.texts)), func(x, y queuedKey) int {
			return cmp.Compare(a.sends.texts[x].at, a.sends.texts[y].at)
		})
		delete(a.sends.texts, oldest)
	}
}

func (a *App) textOf(r Route, q Queued) string {
	t, ok := a.sends.texts[queuedKey{r.key(), q.ID}]
	if !ok || q.Daemon != "" && t.daemon != "" && q.Daemon != t.daemon || !begins(t.text, q.Preview) {
		return ""
	}
	return t.text
}

func begins(text, preview string) bool {
	line, _, _ := strings.Cut(strings.TrimSpace(text), "\n")
	line = strings.Map(func(r rune) rune {
		if unicode.IsControl(r) || r == utf8.RuneError {
			return -1
		}
		return r
	}, strings.TrimSpace(line))
	if preview = strings.TrimSpace(preview); preview == "" {
		return false
	}
	return line == preview || strings.HasPrefix(line, strings.TrimSpace(strings.TrimSuffix(preview, "...")))
}

func (a *App) dropTexts(r Route, list []Queued) {
	maps.DeleteFunc(a.sends.texts, func(k queuedKey, _ queuedText) bool {
		return k.talk == r.key() && !slices.ContainsFunc(list, func(q Queued) bool { return q.ID == k.id })
	})
}
