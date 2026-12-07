package main

import (
	"path"
	"slices"
	"strings"
	"time"
	"unicode"

	"github.com/Gaurav-Gosain/mygo/ui"

	"github.com/Gaurav-Gosain/tuios/internal/guios/client"
	"github.com/Gaurav-Gosain/tuios/internal/shquote"
	"github.com/Gaurav-Gosain/tuios/pkg/fuzzy"

	"github.com/Gaurav-Gosain/tuios/cmd/guios/locales"
)

const (
	ckMentionRows = 6
	ckMentionMax  = 50
	ckMentionWait = 3 * time.Second
)

type ckMentionKind uint8

const (
	ckMentionPane ckMentionKind = iota
	ckMentionAgent
	ckMentionFile
	ckMentionFolder
)

type ckMention struct {
	kind   ckMentionKind
	label  string
	insert string
	note   string
}

type ckMentionEntry struct {
	name string
	dir  bool
}

type ckMentions struct {
	agent     string
	at        int
	query     string
	sel       int
	dismissed int
	caret     int
	runes     int
	dir       string
	folders   map[string][]ckMentionEntry
	asked     map[string]bool
	items     []ckMention
	itemsFor  string
}

func (a *App) mentionsFor(ag client.Agent) *ckMentions {
	r := &a.ck.reply
	if m := r.mention; m != nil && m.agent == ag.Key() {
		return m
	}
	m := &ckMentions{agent: ag.Key(), at: -1, dismissed: -1, folders: map[string][]ckMentionEntry{}, asked: map[string]bool{}}
	if ag.Host == "" {
		m.dir = ag.Cwd
	}
	r.mention = m
	return m
}

func (m *ckMentions) open() bool { return m != nil && m.at >= 0 }

func mentionAt(text []rune, caret int) int {
	caret = min(max(caret, 0), len(text))
	for i := caret - 1; i >= 0; i-- {
		switch {
		case unicode.IsSpace(text[i]):
			return -1
		case text[i] == '@' && (i == 0 || unicode.IsSpace(text[i-1])):
			return i
		}
	}
	return -1
}

func (m *ckMentions) sync(text string, caret int, focused bool) {
	rs := []rune(text)
	m.caret, m.runes = caret, len(rs)
	at := -1
	if focused {
		at = mentionAt(rs, caret)
	}
	if at < 0 {
		m.at, m.dismissed = -1, -1
		return
	}
	if at == m.dismissed {
		m.at = -1
		return
	}
	q := string(rs[at+1 : min(max(caret, at+1), len(rs))])
	if at != m.at || q != m.query {
		m.sel = 0
	}
	m.at, m.query = at, q
}

func (a *App) mentionItems(ag client.Agent, m *ckMentions) []ckMention {
	key := m.query + "\x00" + itoa(len(m.folders)) + "\x00" + itoa(len(a.ck.agents)) + "\x00" + itoa(len(a.st.Sessions))
	if m.items != nil && m.itemsFor == key {
		return m.items
	}
	query := m.query
	type scored struct {
		it    ckMention
		score int
	}
	var hits []scored
	rel, base := "", query
	if i := strings.LastIndexByte(query, '/'); i >= 0 {
		rel, base = query[:i+1], query[i+1:]
	}
	for _, f := range m.folders[rel] {
		kind, insert := ckMentionFile, rel+f.name
		if f.dir {
			kind, insert = ckMentionFolder, insert+"/"
		}
		it := ckMention{kind: kind, label: insert, insert: insert}
		lift := 0
		if rel != "" {
			lift = 1 << 20
		}
		if base == "" {
			hits = append(hits, scored{it, lift})
		} else if s, ok := fuzzy.Score(base, f.name); ok {
			hits = append(hits, scored{it, s + lift})
		}
	}
	if rel == "" || strings.Count(query, "/") == 1 {
		for _, it := range a.mentionNames(ag) {
			if query == "" {
				hits = append(hits, scored{it, 0})
			} else if s, ok := fuzzy.Score(query, it.label); ok {
				hits = append(hits, scored{it, s})
			}
		}
	}
	slices.SortStableFunc(hits, func(x, y scored) int { return y.score - x.score })
	out := make([]ckMention, 0, min(len(hits), ckMentionMax))
	for _, h := range hits {
		if len(out) == ckMentionMax {
			break
		}
		out = append(out, h.it)
	}
	m.items, m.itemsFor = out, key
	return out
}

func (a *App) mentionNames(ag client.Agent) []ckMention {
	var out []ckMention
	agents := map[string]bool{}
	for _, o := range a.ck.agents {
		if o.Host != "" {
			continue
		}
		agents[o.Window] = true
		if o.Window == ag.Window {
			continue
		}
		label, insert := mentionAddress(o.Session, o.Name)
		out = append(out, ckMention{kind: ckMentionAgent, label: label, insert: insert, note: mentionState(o)})
	}
	for i := range a.st.Sessions {
		s := &a.st.Sessions[i]
		if a.hostOf(s.ID).remote() {
			continue
		}
		name := a.sessionName(s.ID)
		for _, p := range s.Panes {
			if agents[p.ID] || p.ID == ag.Window || p.Title == "" {
				continue
			}
			label, insert := mentionAddress(name, p.Title)
			out = append(out, ckMention{kind: ckMentionPane, label: label, insert: insert})
		}
	}
	return out
}

func mentionAddress(sess, name string) (label, insert string) {
	return sess + "/" + name, shquote.Word(sess) + "/" + shquote.Word(name)
}

func mentionState(ag client.Agent) string {
	switch {
	case ag.NeedsYou:
		return locales.MentionNeedsYou()
	case ag.State == "working":
		return locales.MentionWorking()
	}
	return ""
}

func mentionBadge(k ckMentionKind) string {
	switch k {
	case ckMentionAgent:
		return locales.MentionAgent()
	case ckMentionFile:
		return locales.MentionFile()
	case ckMentionFolder:
		return locales.MentionFolder()
	}
	return locales.MentionPane()
}

func (a *App) askFolder(m *ckMentions) {
	if m.dir == "" || !m.open() {
		return
	}
	rel := ""
	if i := strings.LastIndexByte(m.query, '/'); i >= 0 {
		rel = m.query[:i+1]
	}
	if m.asked[rel] || strings.Contains(rel, "..") {
		return
	}
	cl := a.cockpitClient()
	if cl == nil {
		return
	}
	m.asked[rel] = true
	dir := path.Join(m.dir, rel)
	go func() {
		var res struct {
			Entries []struct {
				Name     string `json:"name"`
				Kind     string `json:"kind"`
				LinkKind string `json:"link_kind"`
			} `json:"entries"`
		}
		done := make(chan error, 1)
		go func() {
			done <- cl.VerbInto("file-list", map[string]any{"dir": dir, "limit": 500, "hidden": false}, false, &res)
		}()
		var err error
		select {
		case err = <-done:
		case <-time.After(ckMentionWait):
			return
		}
		if err != nil {
			return
		}
		files := make([]ckMentionEntry, 0, len(res.Entries))
		for _, e := range res.Entries {
			files = append(files, ckMentionEntry{name: e.Name, dir: e.Kind == "dir" || e.Kind == "symlink" && e.LinkKind == "dir"})
		}
		a.update(func() { m.folders[rel] = files })
	}()
}

func (a *App) mentionKey(ag client.Agent, m *ckMentions, mods ui.Modifiers, key ui.Key, text *string) (took, set bool) {
	if !m.open() {
		return false, false
	}
	items := a.mentionItems(ag, m)
	n := len(items)
	switch {
	case key == ui.KeyEscape && mods == 0:
		m.dismissed, m.at = m.at, -1
		return true, false
	case key == ui.KeyUp && mods == 0, key == ui.KeyP && mods == ui.Ctrl:
		if n > 0 {
			m.sel = (m.sel - 1 + n) % n
		}
		return true, false
	case key == ui.KeyDown && mods == 0, key == ui.KeyN && mods == ui.Ctrl:
		if n > 0 {
			m.sel = (m.sel + 1) % n
		}
		return true, false
	case (key == ui.KeyTab || key == ui.KeyEnter) && mods == 0:
		if n == 0 {
			return true, false
		}
		*text = a.insertMention(m, *text, items[min(m.sel, n-1)])
		return true, true
	}
	return false, false
}

func (a *App) insertMention(m *ckMentions, text string, it ckMention) string {
	rs := []rune(text)
	caret := m.caret + max(len(rs)-m.runes, 0)
	caret = min(max(caret, 0), len(rs))
	at := mentionAt(rs, caret)
	if at < 0 {
		return text
	}
	ins := it.insert
	if it.kind == ckMentionFolder {
		ins = "@" + ins
	} else {
		ins += " "
	}
	out := string(rs[:at]) + ins + string(rs[caret:])
	pos := at + len([]rune(ins))
	a.ck.reply.caretTo = &pos
	m.at, m.dismissed = -1, -1
	return out
}

func (a *App) pickMention(ag client.Agent, d *ckDraft, m *ckMentions, i int) {
	items := a.mentionItems(ag, m)
	if i < 0 || i >= len(items) {
		return
	}
	d.text = a.insertMention(m, d.text, items[i])
	a.ck.reply.box.Focus()
}

func (a *App) mentionList(c *ui.Context, pal *palette, ag client.Agent, d *ckDraft, m *ckMentions) {
	items := a.mentionItems(ag, m)
	a.askFolder(m)
	ui.Column(c.Key("mentions")).Gap(1).Padding(4).Radius(rControl).Background(pal.chip).Label(locales.MentionListLabel()).Children(func() {
		if len(items) == 0 {
			ui.Text(c, locales.MentionNone()).FontSize(fsSmall).TextColor(pal.textMuted).Padding(4, 8)
			return
		}
		sel := min(m.sel, len(items)-1)
		top := max(0, min(sel-ckMentionRows+1, len(items)-ckMentionRows))
		for i := top; i < len(items) && i < top+ckMentionRows; i++ {
			it := items[i]
			row := ui.ButtonBase(c.Key("m-"+it.label)).Height(26).Padding(0, 8).Gap(10).Radius(rRow).AlignItems(ui.Center).Justify(ui.Start).Label(it.label)
			switch {
			case i == sel:
				row.Background(pal.rowSelected)
			case row.Hovered():
				row.Background(pal.rowHover)
			}
			row.Children(func() {
				ui.Text(c, mentionBadge(it.kind)).FontSize(fsSmall).TextColor(pal.textFaint).Width(44).SingleLine().Shrink(0)
				oneLine(c, it.label, fsBody, wMedium).TextColor(pal.text)
				if it.note != "" {
					ui.Text(c, it.note).FontSize(fsSmall).TextColor(pal.textMuted).SingleLine().Shrink(0)
				}
			})
			if row.Clicked() {
				c.Invalidate()
				a.pickMention(ag, d, m, i)
			}
		}
	})
}

func (a *App) startMention() {
	ag, ok := a.replyAgent()
	if !ok {
		a.toast(locales.MentionNoAgent())
		return
	}
	d := a.draftFor(ag)
	r := &a.ck.reply
	if d.text != "" && !strings.HasSuffix(d.text, " ") && !strings.HasSuffix(d.text, "\n") {
		d.text += " "
	}
	d.text += "@"
	r.toEnd, r.focusNext = true, true
}
