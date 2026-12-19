package app

import (
	"strconv"
	"strings"

	"charm.land/lipgloss/v2"

	"github.com/Gaurav-Gosain/tuios/internal/chromekit"
	"github.com/Gaurav-Gosain/tuios/internal/overlay"
)

type settingsRowExtra struct {
	match []int
	tag   string
}

func settingsMatchCount(query string, found int) string {
	switch {
	case query == "":
		return ""
	case found == 0:
		return "no matches"
	case found == 1:
		return "1 match"
	}
	return strconv.Itoa(found) + " matches"
}

func (m *OS) settingsSearchDescription(items []settingItem, hits []settingsHit, cats []settingsCategory, width, n int, pal chromekit.Palette) []string {
	if len(items) == 0 || n <= 0 {
		return settingsDescription("", width, n, pal)
	}
	item, hit := items[m.settingsList.Cursor], hits[m.settingsList.Cursor]
	bg := pal.Surface

	where := cats[hit.cat].Name + " tab"
	key := item.Path
	var match []int
	if hit.field == settingsFieldKey {
		match = hit.pos
	}
	var first string
	if key != "" {
		first = launcherRowName(overlay.Truncate(key, max(width-4-lipgloss.Width(where), 1)), match, bg, pal.FgDim, false, pal) +
			overlay.Style(bg).Foreground(pal.FgMute).Render("  "+where)
	} else {
		first = overlay.Style(bg).Foreground(pal.FgMute).Render(where)
	}
	out := []string{first}
	if n > 1 {
		out = append(out, settingsDescription(joinSentences(item.Desc, m.settingsDefaultNote(item)), width, n-1, pal)...)
	}
	return out
}

func joinSentences(text, note string) string {
	switch {
	case note == "":
		return text
	case text == "":
		return note
	}
	if !strings.HasSuffix(text, ".") {
		text += "."
	}
	return text + " " + note
}
