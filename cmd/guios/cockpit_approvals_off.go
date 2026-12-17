package main

import (
	"slices"

	"github.com/Gaurav-Gosain/mygo/ui"

	"github.com/Gaurav-Gosain/tuios/cmd/guios/locales"
	"github.com/Gaurav-Gosain/tuios/internal/daemonclient"
	"github.com/Gaurav-Gosain/tuios/internal/guios/cli"
	"github.com/Gaurav-Gosain/tuios/internal/guios/client"
)

func (a *App) ckApprovalsOff(it daemonclient.AttentionItem, ag client.Agent) bool {
	return !a.set.Approvals && ag.Harness == approvalsHarness &&
		(it.Kind == daemonclient.AttentionApproval || it.Kind == daemonclient.AttentionPlan)
}

func (a *App) ckApprovalsOffLine(c *ui.Context, pal *palette, it daemonclient.AttentionItem, ag client.Agent) {
	if !a.ckApprovalsOff(it, ag) {
		return
	}
	ui.Text(c, locales.CockpitApprovalsOff()).FontSize(fsSmall).TextColor(pal.textMuted).MaxLines(2).MinWidth(0).FillWidth()
	if sizedButton(c, "ans-approvals-on", locales.CockpitApprovalsTurnOn(), "", false, hControl, rControl, pal) {
		a.ckTurnOnApprovals()
	}
}

func (a *App) ckTurnOnApprovals() {
	a.runSkill(approvalsHarness, installIfMissing, func(err error) {
		if err != nil {
			a.toast(err.Error())
			return
		}
		s := a.set.Clone()
		s.Approvals = true
		a.applySettings(s)
		a.ckPromptToast(locales.CockpitApprovalsOn())
	})
}

func installIfMissing(agent string) error {
	states := cli.SkillStates()
	if i := slices.IndexFunc(states, func(st cli.SkillState) bool { return st.Agent == agent }); i >= 0 && states[i].State == "missing" {
		return cli.InstallSkill(agent)
	}
	return nil
}
