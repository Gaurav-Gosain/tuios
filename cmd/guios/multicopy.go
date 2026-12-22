package main

import (
	"slices"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/Gaurav-Gosain/tuios/internal/config"
	"github.com/Gaurav-Gosain/tuios/internal/guios/proto"
	"github.com/Gaurav-Gosain/tuios/internal/multicopy"

	"github.com/Gaurav-Gosain/tuios/cmd/guios/locales"
)

type multiCopy struct {
	peers  []*copyMode
	format string
}

func (a *App) multiCopyPanes(s *proto.Session) []string {
	if s == nil {
		return nil
	}
	var ids []string
	for i := range s.Panes {
		p := &s.Panes[i]
		if a.mf[p.ID] && !p.Browser() && p.Surface == "" {
			ids = append(ids, p.ID)
		}
	}
	return ids
}

func (a *App) openMultiCopyMode() {
	s := a.session(a.selected)
	if s == nil {
		return
	}
	ids := a.multiCopyPanes(s)
	if len(ids) < 2 {
		a.toast(locales.MultiCopyNeedsPanes(multifocusClick()))
		return
	}
	if f := a.focusOf(s); slices.Contains(ids, f) {
		ids = append([]string{f}, slices.DeleteFunc(ids, func(x string) bool { return x == f })...)
	}
	var cms []*copyMode
	for _, id := range ids {
		if cm := a.newCopyMode(id); cm != nil {
			cms = append(cms, cm)
		}
	}
	if len(cms) < 2 {
		a.toast(locales.MultiCopyNeedsPanes(multifocusClick()))
		return
	}
	mc := &multiCopy{peers: cms[1:], format: a.set.MultiFormat}
	if !slices.Contains(config.MultiCopyFormats, mc.format) {
		mc.format = multicopy.Next("")
	}
	cms[0].message = locales.MultiCopyHint(strconv.Itoa(len(cms)))
	a.cm, a.mc = cms[0], mc
}

func (a *App) copyFor(id string) *copyMode {
	if a.cm != nil && a.cm.pane == id {
		return a.cm
	}
	if a.mc != nil {
		for _, cm := range a.mc.peers {
			if cm.pane == id {
				return cm
			}
		}
	}
	return nil
}

func (a *App) dropCopyPane(id string) {
	if a.cm != nil && a.cm.pane == id {
		a.cm, a.mc = nil, nil
		return
	}
	if a.mc == nil {
		return
	}
	a.mc.peers = slices.DeleteFunc(a.mc.peers, func(cm *copyMode) bool { return cm.pane == id })
	if len(a.mc.peers) == 0 {
		a.mc = nil
	}
}

func (a *App) copyKey(k string) {
	lead, mc := a.cm, a.mc
	if lead == nil {
		return
	}
	if mc == nil {
		a.copyKeyOne(k)
		return
	}
	if a.multiCopyKey(k) {
		return
	}
	searching := lead.searching
	a.copyKeyOne(k)
	if a.cm == nil {
		return
	}
	if lead.hints != nil || lead.pending == "" && (k == "q" || k == "i") {
		return
	}
	for _, cm := range mc.peers {
		if k == "esc" && cm.visual == visualNone && !cm.searching && !searching {
			continue
		}
		a.cm = cm
		a.copyKeyOne(k)
		cm.hints = nil
	}
	a.cm, a.mc = lead, mc
	if searching && !lead.searching && lead.query != "" {
		all := append([]*copyMode{lead}, mc.peers...)
		found := 0
		for _, cm := range all {
			if cm.has(cm.query) {
				found++
			}
		}
		lead.message = locales.MultiCopyFound(lead.query, strconv.Itoa(found), strconv.Itoa(len(all)))
	}
}

func (a *App) multiCopyKey(k string) bool {
	lead, mc := a.cm, a.mc
	if lead.searching || lead.hints != nil || lead.pending != "" {
		return false
	}
	all := append([]*copyMode{lead}, mc.peers...)
	switch {
	case k == "tab":
		mc.format = multicopy.Next(mc.format)
		lead.message = locales.MultiCopyFormatNow(multiCopyFormatName(mc.format))
		return true
	case k == "y" || k == "c" && lead.visual != visualNone:
		text, n := a.multiCopyText(all)
		if n == 0 {
			lead.message = locales.MultiCopyNoSelection()
			return true
		}
		if cmd := a.tk.copyCommand; cmd != "" {
			a.pipeSelection(text, cmd, config.CopyCommandLabel(cmd))
		} else {
			a.copyText = text
			a.addBuffer(text)
		}
		lead.message = locales.MultiCopyCopied(strconv.Itoa(n), strconv.Itoa(len(all)), multiCopyFormatName(mc.format), strconv.Itoa(utf8.RuneCountInString(text)))
		return true
	}
	for _, p := range a.tk.copyPipes {
		if config.CanonicalKey(p.Key) != config.CanonicalKey(k) {
			continue
		}
		text, n := a.multiCopyText(all)
		if n == 0 {
			lead.message = locales.MultiCopyNoSelection()
			return true
		}
		a.pipeSelection(text, p.Command, p.Label())
		if p.Cancel {
			a.closeCopyMode()
		}
		return true
	}
	return false
}

func (a *App) multiCopyText(all []*copyMode) (string, int) {
	s := a.session(a.selected)
	var panes []multicopy.Pane
	for _, cm := range all {
		if cm.visual == visualNone {
			continue
		}
		p := multicopy.Pane{Index: -1, WindowID: cm.pane, Lines: strings.Split(cm.selected(), "\n")}
		if s != nil {
			for i := range s.Panes {
				if s.Panes[i].ID == cm.pane {
					p.Index, p.Title = i, s.Panes[i].PaneName()
				}
			}
		}
		panes = append(panes, p)
		cm.visual = visualNone
	}
	if len(panes) == 0 {
		return "", 0
	}
	slices.SortStableFunc(panes, func(x, y multicopy.Pane) int { return x.Index - y.Index })
	return multicopy.Format(a.mc.format, panes), len(panes)
}

func (cm *copyMode) has(query string) bool {
	q := []rune(query)
	if len(q) == 0 {
		return false
	}
	fold := strings.ToLower(query) == query
	for _, row := range cm.rows {
		for x := 0; x+len(q) <= len(row); x++ {
			ok := true
			for i, r := range q {
				ch := row[x+i]
				if fold {
					ch = unicode.ToLower(ch)
				}
				if ch != r {
					ok = false
					break
				}
			}
			if ok {
				return true
			}
		}
	}
	return false
}

func multiCopyFormatName(f string) string {
	switch f {
	case config.MultiCopyFormatMarkdown:
		return locales.MultiCopyMarkdown()
	case config.MultiCopyFormatJSON:
		return locales.MultiCopyJSON()
	}
	return locales.MultiCopyPlain()
}
