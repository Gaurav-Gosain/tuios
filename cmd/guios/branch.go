package main

import (
	"strings"

	"github.com/Gaurav-Gosain/mygo/ui"

	"github.com/Gaurav-Gosain/tuios/internal/guios/proto"

	"github.com/Gaurav-Gosain/tuios/cmd/guios/locales"
)

func (a *App) gitChip(c *ui.Context, pal *palette, s *proto.Session, p *proto.Pane, plan headerPlan) {
	g := p.Git
	compact := plan.gitCompact
	summary := gitSummary(g)
	b := ui.ButtonBase(c.Key("git")).Height(24).Padding(0, 8).Gap(5).Radius(rRow).AlignItems(ui.Center).Shrink(0).
		Label(summary).Tooltip(summary + "\n" + a.tip(locales.GitShowChanges(), "changes.toggle"))
	if plan.sized {
		b.MaxWidth(plan.gitW)
	}
	if b.Hovered() || a.prefs.Side == sideChanges {
		b.Background(pal.rowHover)
	}
	b.Children(func() {
		ui.Icon(c, branchIcon).Size(12, 12).TextColor(pal.textFaint).Shrink(0)
		if compact && g.Files > 0 {
			a.lineCounts(c, pal, g.Added, g.Removed, 12)
			return
		}
		ui.Text(c, branchName(g)).FontSize(fsSmall).TextColor(pal.textMuted).SingleLine().Ellipsis("…").MinWidth(0).Shrink(1).MaxWidth(180)
		if st := gitState(g.State); st != "" {
			ui.Text(c, st).FontSize(fsSmall).TextColor(pal.attnText).SingleLine().Shrink(0)
		}
		a.lineCounts(c, pal, g.Added, g.Removed, 12)
	})
	if b.Clicked() {
		a.defer_(func() { a.toggleSide(sideChanges) })
	}
}

func branchName(g *proto.GitInfo) string {
	if g.Branch != "" {
		return g.Branch
	}
	if len(g.Head) >= 7 {
		return g.Head[:7]
	}
	return g.Head
}

func gitState(st string) string {
	if say, ok := map[string]func() string{
		"merge": locales.GitMerging, "rebase": locales.GitRebasing, "cherry-pick": locales.GitCherryPicking, "revert": locales.GitReverting,
	}[st]; ok {
		return say()
	}
	return ""
}

func gitSummary(g *proto.GitInfo) string {
	var b strings.Builder
	b.WriteString(branchName(g))
	if g.Ahead > 0 {
		b.WriteString(" ↑")
		b.WriteString(itoa(g.Ahead))
	}
	if g.Behind > 0 {
		b.WriteString(" ↓")
		b.WriteString(itoa(g.Behind))
	}
	if st := gitState(g.State); st != "" {
		b.WriteString(" · ")
		b.WriteString(st)
	}
	if g.Files > 0 {
		b.WriteString(" · ")
		b.WriteString(locales.ChangesFiles(g.Files))
		if g.Added > 0 {
			b.WriteString(" +")
			b.WriteString(itoa(g.Added))
		}
		if g.Removed > 0 {
			b.WriteString(" −")
			b.WriteString(itoa(g.Removed))
		}
	}
	return b.String()
}

func gitShort(g *proto.GitInfo) string {
	var b strings.Builder
	b.WriteString(branchName(g))
	if g.Ahead > 0 {
		b.WriteString(" ↑")
		b.WriteString(itoa(g.Ahead))
	}
	if g.Behind > 0 {
		b.WriteString(" ↓")
		b.WriteString(itoa(g.Behind))
	}
	if g.Added > 0 || g.Removed > 0 {
		b.WriteString("  +")
		b.WriteString(itoa(g.Added))
		b.WriteString(" −")
		b.WriteString(itoa(g.Removed))
	}
	return b.String()
}

func sessionGit(s *proto.Session) *proto.GitInfo {
	if s.Git != nil {
		return s.Git
	}
	if p := s.FocusPane(); p != nil && p.Git != nil {
		return p.Git
	}
	for i := range s.Panes {
		if s.Panes[i].Git != nil {
			return s.Panes[i].Git
		}
	}
	return nil
}

func offBranch(g *proto.GitInfo) string {
	if g == nil || g.Default == "" || g.Branch == g.Default {
		return ""
	}
	return branchName(g)
}
