package main

import (
	"encoding/json"
	"errors"
	"strings"

	"github.com/Gaurav-Gosain/mygo/ui"

	"github.com/Gaurav-Gosain/tuios/internal/daemonclient"
	"github.com/Gaurav-Gosain/tuios/internal/guios/client"
	"github.com/Gaurav-Gosain/tuios/internal/jsonx"

	"github.com/Gaurav-Gosain/tuios/cmd/guios/locales"
)

const (
	scopeAll         = ""
	scopeUncommitted = "uncommitted"
)

func (a *App) shipBar(c *ui.Context, pal *palette, ag client.Agent, d *ckDiff) {
	ui.Row(c.Key("ship-bar")).Height(40).Shrink(0).Padding(10, 24, 0, 24).Gap(8).AlignItems(ui.Center).Children(func() {
		segmented(c, "diff-scope", &d.scope, []string{scopeAll, scopeUncommitted},
			[]string{locales.CockpitScopeAll(), locales.CockpitScopeUncommitted()})
		if d.scope != d.fetched {
			a.refetchChanges(ag, d)
		}
		base := d.base
		if d.against != "" {
			base = d.against
		}
		label := locales.CockpitBaseNone()
		if base != "" {
			label = locales.CockpitAgainst(base)
		}
		if sizedButton(c, "diff-base", label, "", false, 26, 7, pal) {
			a.askBase(ag, d, base)
		}
		ui.Spacer(c)
		if sizedButton(c, "ship-commit", locales.CockpitShipCommit(), "", false, 26, 7, pal) {
			a.shipCommit(ag, d)
		}
		if sizedButton(c, "ship-push", locales.CockpitShipPush(), "", false, 26, 7, pal) {
			a.shipOut(ag, d, "ship-push", "")
		}
	})
}

func (a *App) shipSelected() {
	ag, ok := a.ckSelectedAgent()
	if !ok || ag.Host != "" {
		return
	}
	a.ckSetTab(tabChanges)
	a.shipOut(ag, a.ck.tabs.changes[ag.Key()], "ship-push", "")
}

func (a *App) refetchChanges(ag client.Agent, d *ckDiff) {
	d.files, d.err = nil, ""
	d.loading = false
	a.fetchAgentChanges(ag)
}

func (a *App) askBase(ag client.Agent, d *ckDiff, cur string) {
	a.openPrompt(&promptState{open: true, title: locales.CockpitBaseTitle(), detail: locales.CockpitBaseDetail(),
		value: cur, placeholder: cur, action: locales.CockpitBaseAction(),
		run: func(base string) {
			d.against = strings.TrimSpace(base)
			a.refetchChanges(ag, d)
		}})
}

func (a *App) shipCommit(ag client.Agent, d *ckDiff) {
	a.openPrompt(&promptState{open: true, title: locales.CockpitShipCommitTitle(), detail: locales.CockpitShipCommitDetail(),
		placeholder: locales.CockpitShipCommitPlaceholder(), action: locales.CockpitShipCommit(),
		run: func(msg string) {
			msg = strings.TrimSpace(msg)
			if msg == "" {
				a.toast(locales.CockpitShipNeedsMessage())
				return
			}
			a.shipCall(ag, "ship-commit", map[string]any{"message": msg}, func(raw json.RawMessage) {
				var out struct {
					Branch string `json:"branch"`
					Commit string `json:"commit"`
				}
				_ = jsonx.Unmarshal(raw, &out)
				a.toast(locales.CockpitShipCommitted(shortSHA(out.Commit), out.Branch))
				a.refetchChanges(ag, d)
			}, nil)
		}})
}

func (a *App) shipOut(ag client.Agent, d *ckDiff, verb, confirm string) {
	params := map[string]any{}
	if confirm != "" {
		params["confirm"] = confirm
	}
	a.shipCall(ag, verb, params, func(raw json.RawMessage) {
		var out struct {
			Branch string `json:"branch"`
			Remote string `json:"remote"`
			PR     *struct {
				URL string `json:"url"`
			} `json:"pr"`
		}
		_ = jsonx.Unmarshal(raw, &out)
		if verb == "ship-pr" && out.PR != nil && out.PR.URL != "" {
			a.copyText = out.PR.URL
			a.copyNote = locales.CockpitShipPROpened(out.PR.URL)
			return
		}
		a.toast(locales.CockpitShipPushed(out.Branch, out.Remote))
	}, func(h *daemonclient.VerbHint) bool {
		if h == nil || h.Confirm == "" || confirm != "" {
			return false
		}
		token := h.Confirm
		title := locales.CockpitShipPushTitle()
		action := locales.CockpitShipPushAction()
		if verb == "ship-pr" {
			title, action = locales.CockpitShipPRTitle(), locales.CockpitShipPRAction()
		}
		cf := &confirmation{
			open:   true,
			title:  title,
			detail: strings.Join(h.Available, "\n"),
			action: action,
			run:    func() { a.shipOut(ag, d, verb, token) },
		}
		if verb == "ship-push" {
			cf.alt = locales.CockpitShipPRAction()
			cf.altRun = func() { a.shipOut(ag, d, "ship-pr", "") }
		}
		a.confirm = cf
		return true
	})
}

func (a *App) shipCall(ag client.Agent, verb string, params map[string]any, done func(json.RawMessage), confirm func(*daemonclient.VerbHint) bool) {
	cl := a.cockpitClient()
	if cl == nil {
		return
	}
	params["session"], params["window"] = ag.Session, ag.Window
	go func() {
		raw, err := cl.Verb(verb, params, false)
		a.update(func() {
			if err == nil {
				done(raw)
				return
			}
			var ve *daemonclient.VerbCallError
			if !errors.As(err, &ve) {
				a.toast(err.Error())
				return
			}
			if ve.Code == "confirm_required" && confirm != nil && confirm(ve.Hint) {
				return
			}
			msg := ve.Message
			if ve.Hint != nil && ve.Hint.Detail != "" {
				msg += ". " + ve.Hint.Detail
			}
			a.toast(msg)
		})
	}()
}

func shortSHA(s string) string {
	if len(s) > 9 {
		return s[:9]
	}
	return s
}
