package main

import (
	"path/filepath"
	"slices"
	"sort"

	"github.com/Gaurav-Gosain/mygo/ui"

	"github.com/Gaurav-Gosain/tuios/internal/session"

	"github.com/Gaurav-Gosain/tuios/cmd/guios/locales"
)

const (
	ckGroupState   = ""
	ckGroupSession = "session"
	ckGroupMachine = "machine"
	ckGroupProject = "project"
)

var ckGroupings = []string{ckGroupState, ckGroupSession, ckGroupMachine, ckGroupProject}

func ckKindKey(kind string) string {
	if kind == session.AttentionAsk {
		return session.AttentionQuestion
	}
	return kind
}

func ckKindTitle(kind string) string {
	switch ckKindKey(kind) {
	case session.AttentionApproval:
		return locales.KindApprovals()
	case session.AttentionPlan:
		return locales.KindPlans()
	case session.AttentionQuestion:
		return locales.KindQuestions()
	case session.AttentionMail:
		return locales.KindMail()
	case session.AttentionErrored:
		return locales.KindErrored()
	case session.AttentionResume:
		return locales.KindResume()
	case session.AttentionFinished:
		return locales.KindDone()
	case session.AttentionHeldMail:
		return locales.KindHeldMail()
	}
	return kind
}

func (ck *cockpit) itemKinds() []string {
	var kinds []string
	for _, it := range ck.items {
		if it.Kind == session.AttentionOutbox {
			continue
		}
		if k := ckKindKey(it.Kind); !slices.Contains(kinds, k) {
			kinds = append(kinds, k)
		}
	}
	return kinds
}

func (a *App) ckCycleFilter() {
	ck := &a.ck
	if !ck.open {
		a.toggleCockpit()
	}
	kinds := ck.itemKinds()
	switch {
	case !ck.needsOnly && ck.kind == "":
		ck.needsOnly = true
	case ck.kind == "":
		ck.needsOnly = false
		if len(kinds) > 1 {
			ck.kind = kinds[0]
		}
	default:
		i := slices.Index(kinds, ck.kind)
		ck.kind = ""
		if i >= 0 && i+1 < len(kinds) {
			ck.kind = kinds[i+1]
		}
	}
	switch {
	case ck.needsOnly:
		a.toast(locales.FilterNeeds())
	case ck.kind != "":
		a.toast(locales.FilterKind(ckKindTitle(ck.kind)))
	default:
		a.toast(locales.FilterAll())
	}
}

func (ck *cockpit) kindAdmits(r ckRow) bool {
	return ck.kind == "" || r.item != nil && ckKindKey(r.item.Kind) == ck.kind
}

func (a *App) ckStepGrouping() {
	ck := &a.ck
	if !ck.open {
		a.toggleCockpit()
	}
	i := slices.Index(ckGroupings, ck.groupBy)
	ck.groupBy = ckGroupings[(i+1)%len(ckGroupings)]
	a.toast(locales.GroupedBy(ckGroupingName(ck.groupBy)))
}

func ckGroupingName(by string) string {
	switch by {
	case ckGroupSession:
		return locales.GroupSession()
	case ckGroupMachine:
		return locales.GroupMachine()
	case ckGroupProject:
		return locales.GroupProject()
	}
	return locales.GroupState()
}

type ckBand struct {
	key, title string
	local      bool
	rows       []ckRow
}

func (a *App) ckBandOf(by string, r ckRow) (key, title string, local bool) {
	ag := a.ck.rowAgent(r)
	host, sess, win := ag.Host, ag.Session, ag.Window
	if r.agent < 0 && r.item != nil {
		host, sess, win = r.item.Host, r.item.Session, r.item.Window
	}
	switch by {
	case ckGroupSession:
		title := sess
		if s := a.localSession(sess); host == "" && s != nil {
			title = a.railLabel(s)
		}
		if title == "" {
			title = locales.GroupNoSession()
		}
		return host + "\x00" + sess, title, false
	case ckGroupMachine:
		if host == "" {
			return "", locales.GroupThisMachine(), true
		}
		return host, host, false
	case ckGroupProject:
		root := ""
		if host == "" {
			if s := a.sessionOfPane(win); s != nil {
				if g := sessionGit(s); g != nil {
					root = g.Root
				}
				if p := s.PaneByID(win); p != nil && p.Git != nil {
					root = p.Git.Root
				}
			}
		}
		if root == "" {
			return "", locales.GroupNoRepository(), false
		}
		return root, filepath.Base(root), false
	}
	return "", "", false
}

func (a *App) ckBandAdd(bands []ckBand, by string, rows []ckRow) []ckBand {
	for _, r := range rows {
		key, title, local := a.ckBandOf(by, r)
		at := slices.IndexFunc(bands, func(b ckBand) bool { return b.key == key })
		if at < 0 {
			bands = append(bands, ckBand{key: key, title: title, local: local})
			at = len(bands) - 1
		}
		bands[at].rows = append(bands[at].rows, r)
	}
	sort.SliceStable(bands, func(i, j int) bool {
		if bands[i].local != bands[j].local {
			return bands[i].local
		}
		return bands[i].title < bands[j].title
	})
	return bands
}

func (a *App) ckBandHead(c *ui.Context, pal *palette, r ckRow) {
	ui.Row(c.Key(r.key)).Height(28).Padding(0, 8).Gap(6).AlignItems(ui.Center).Margin(6, 0, 0, 0).Children(func() {
		ui.Icon(c, folderIcon).Size(12, 12).TextColor(pal.textFaint).Shrink(0)
		oneLine(c, r.title, fsSmall, wMedium).TextColor(pal.textMuted)
		ui.Text(c, itoa(r.count)).FontSize(fsSmall).TextColor(pal.textFaint).FontFeatures("tnum").Shrink(0)
		ui.Box(c).Grow(1).Height(1).Background(pal.divider).Margin(0, 0, 0, 6)
	})
}
