package main

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/Gaurav-Gosain/mygo/ui"

	"github.com/Gaurav-Gosain/tuios/internal/config"
	"github.com/Gaurav-Gosain/tuios/internal/guios/client"

	"github.com/Gaurav-Gosain/tuios/cmd/guios/locales"
)

func agentMeta(ag client.Agent, key string) string {
	v, ok := ag.Meta[key]
	if !ok || v == nil {
		return ""
	}
	return strings.TrimSpace(fmt.Sprint(v))
}

func contextPercent(v string) (float64, bool) {
	num, _, _ := strings.Cut(v, "%")
	num = strings.TrimSpace(strings.TrimSuffix(strings.TrimSpace(num), " ctx"))
	f, err := strconv.ParseFloat(num, 64)
	if err != nil || f < 0 || f > 100 {
		return 0, false
	}
	return f, true
}

func agentCost(v string) string {
	if v == "" || strings.HasPrefix(v, "$") {
		return v
	}
	if f, err := strconv.ParseFloat(v, 64); err == nil {
		return "$" + strconv.FormatFloat(f, 'f', 2, 64)
	}
	return v
}

func (a *App) agentFigures(c *ui.Context, pal *palette, ag client.Agent) {
	pct, hasPct := contextPercent(agentMeta(ag, "context"))
	cost := agentCost(agentMeta(ag, "cost"))
	if !hasPct && cost == "" {
		return
	}
	ui.Spacer(c)
	if hasPct {
		col := pal.textFaint
		if pct >= config.SidebarContextWarnAt {
			col = pal.attnText
		}
		ui.Text(c, strconv.Itoa(int(pct+0.5))+"%").FontSize(fsSmall).TextColor(col).FontFeatures("tnum").SingleLine().Shrink(0).
			Tooltip(locales.SidebarAgentContext())
	}
	if cost != "" {
		ui.Text(c, cost).FontSize(fsSmall).TextColor(pal.textFaint).FontFeatures("tnum").SingleLine().Shrink(0).
			Tooltip(locales.SidebarAgentCost())
	}
}
