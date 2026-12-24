package phone

import (
	"cmp"
	"maps"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"
)

// queuedTexts is how many whole messages the app keeps for conversations that
// do not show. An open one drops its own as they leave the queue.
const queuedTexts = 64

// queuedKey names a message in the queue of an agent. The number alone is not
// enough: each machine counts its own.
type queuedKey struct{ talk, id string }

// queuedText is the whole text of a message that a machine took.
type queuedText struct {
	text, daemon string
	at           int
}

// keepText keeps the text of a message that the machine of r took as id.
func (a *App) keepText(r Route, daemon, id, text string) {
	if a.sends.texts == nil {
		a.sends.texts = map[queuedKey]queuedText{}
	}
	a.sends.kept++
	a.sends.texts[queuedKey{r.key(), id}] = queuedText{text, daemon, a.sends.kept}
	if len(a.sends.texts) > queuedTexts {
		oldest := slices.MinFunc(slices.Collect(maps.Keys(a.sends.texts)), func(x, y queuedKey) int {
			return cmp.Compare(a.sends.texts[x].at, a.sends.texts[y].at)
		})
		delete(a.sends.texts, oldest)
	}
}

// textOf is the whole text of a message that waits for the agent at r, or
// nothing when the app is not sure that it has it.
func (a *App) textOf(r Route, q Queued) string {
	t, ok := a.sends.texts[queuedKey{r.key(), q.ID}]
	if !ok || q.Daemon != "" && t.daemon != "" && q.Daemon != t.daemon || !begins(t.text, q.Preview) {
		return ""
	}
	return t.text
}

// begins reports whether preview is what a machine shows of text.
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

// dropTexts forgets the texts of the agent at r that are not in its queue.
func (a *App) dropTexts(r Route, list []Queued) {
	maps.DeleteFunc(a.sends.texts, func(k queuedKey, _ queuedText) bool {
		return k.talk == r.key() && !slices.ContainsFunc(list, func(q Queued) bool { return q.ID == k.id })
	})
}
