package phone

import (
	"cmp"
	"context"
	"errors"
	"strings"

	s "github.com/Gaurav-Gosain/mygo/v2/style"
	"github.com/Gaurav-Gosain/mygo/v2/ui"

	"github.com/Gaurav-Gosain/tuios/internal/appui"
	dc "github.com/Gaurav-Gosain/tuios/internal/daemonclient"
)

var shownRights = []string{"list", "write", "open", "respond", "mail", "transcripts", "preview"}

const accessRefused = "refused"

type whyNot struct {
	title, body string
	setting     []string
	after       string
	wait        bool
	grant       bool
	missing     []string
}

func missingGrant(machine, title string, g appui.Grant) *whyNot {
	return &whyNot{
		title:   title,
		body:    "To allow it, run tuios config edit on " + machine + ". Add " + quotedGrants(g.Missing) + " to this list:",
		setting: []string{cmp.Or(g.Table, `[hosts."*"]`), "allow = [..., " + strings.ReplaceAll(quotedGrants(g.Missing), " and ", ", ") + "]"},
		after:   "Save the file. Then run tuios config apply.",
		missing: g.Missing,
		grant:   true,
	}
}

func (a *App) reconnects(machine string) bool {
	m := a.machineOf(machine)
	return m != nil && m.Status.Text == reconnecting
}

func (a *App) fail(machine, what string, err error) {
	if g := appui.MissingGrant(err); len(g.Missing) > 0 {
		a.later(func() { a.offerAccess(machine, g) })
		return
	}
	if _, old := errors.AsType[oldDaemon](err); old {
		a.later(func() {
			a.tellOld(err)
			a.feel(FeelWrong)
		})
		return
	}
	a.Toast(what + ": " + refusedWords(machine, "write", err))
	a.later(func() { a.feel(FeelWrong) })
}

func (a *App) offerAccess(machine string, g appui.Grant) {
	w := missingGrant(machine, deniedTitle(machine, g.Missing), g)
	q := &dialog{title: w.title, ok: "OK", run: func(string) {}, why: w}
	if a.Hooks.AskAccess != nil {
		q.note = "Ask " + machine + ". tuios shows a request on its screen. Choose Yes there, then try again here."
		q.ok = "Ask " + machine
		w.body = "Or change the config. Run tuios config edit on " + machine + ". Add " + quotedGrants(g.Missing) + " to this list:"
		q.run = func(string) { a.requestAccess(machine, g.Missing) }
	}
	a.dialog.Set(q)
	go func() {
		if len(a.B.AskRights(machine).Missing(g.Missing...)) > 0 || len(g.Missing) == 0 {
			return
		}
		if m := a.B.Snapshot().machine(machine); m == nil || !m.Rights.May[g.Missing[0]] {
			return
		}
		a.later(func() {
			if a.dialog.Peek() == q {
				a.dialog.Set(nil)
				a.say(allowedNow(machine), nil)
			}
		})
	}()
}

func allowedNow(machine string) string { return machine + " allows it now. Try again." }

func (a *App) grantOf(machine string, rights ...string) appui.Grant {
	if m := a.machineOf(machine); m == nil || !m.Up() {
		return appui.Grant{}
	}
	return a.lastGrantOf(machine, rights...)
}

func (a *App) lastGrantOf(machine string, rights ...string) appui.Grant {
	m := a.machineOf(machine)
	if m == nil {
		return appui.Grant{}
	}
	return appui.Grant{Missing: m.Rights.Missing(rights...), Table: m.Rights.Table}
}

func (a *App) may(machine string, rights ...string) bool {
	g := a.grantOf(machine, rights...)
	if len(g.Missing) == 0 {
		return true
	}
	a.offerAccess(machine, g)
	return false
}

func (a *App) viewOnly(machine string) bool {
	return len(a.lastGrantOf(machine, "write").Missing) > 0
}

func (a *App) awaitRights(machine string, missing []string) {
	for end := a.workerNow().Add(rightsWait); a.workerNow().Before(end); {
		rights := a.B.AskRights(machine)
		if rights.May == nil {
			return
		}
		if len(rights.Missing(missing...)) == 0 {
			a.Toast(allowedNow(machine))
			return
		}
		if !a.waitFor(context.Background(), rightsPoll) {
			return
		}
	}
}

func messageRight(harness string) string {
	if harness == "" {
		return "mail"
	}
	return "write"
}

const shortNotice = 12

func (a *App) lookOnly(machine string, words func() string, grant func() appui.Grant) {
	long := func() bool { return a.scale() >= hugeText || a.scale() >= largeText && len(words()) > shortNotice }
	ui.Show(func() bool { return words() != "" }, func() {
		row(s.Padding(8, 8, 8, 16), s.Gap(10), s.MinHeight(touch), s.Radius(appui.PhoneSelRadius), s.Background(tone.Well), s.NoShrink(true), s.Wrap(long)).Children(func() {
			ui.Show(func() bool { return a.scale() < largeText || long() }, needDot)
			txt(words, font.Small, tone.Text2).Style(s.Grow(1), s.Basis(0), s.MinWidth(func() s.Length {
				if long() {
					return s.Percent(80)
				}
				return s.Px(0)
			}))
			ui.Show(func() bool { return len(grant().Missing) > 0 }, func() {
				button(howToAllow, lookPlain, func() { a.offerAccess(machine, ui.Untrack(grant)) })
			})
		})
	})
}

func (a *App) lacks(machine, right string) {
	grant := func() appui.Grant {
		a.on()
		return a.lastGrantOf(machine, right)
	}
	a.lookOnly(machine, func() string {
		g := grant()
		if len(g.Missing) == 0 {
			return ""
		}
		return deniedTitle(machine, g.Missing)
	}, grant)
}

func (a *App) typingRefused(machine string, refusal func() error) {
	grant := func() appui.Grant {
		a.on()
		if g := a.lastGrantOf(machine, "write"); len(g.Missing) > 0 {
			return g
		}
		return appui.MissingGrant(refusal())
	}
	brief := func(short, title string) string {
		if a.scale() >= largeText {
			return short
		}
		return short + " " + title
	}
	a.lookOnly(machine, func() string {
		a.on()
		if g := a.lastGrantOf(machine, "write"); len(g.Missing) > 0 {
			return brief("View only.", deniedTitle(machine, g.Missing))
		}
		err := refusal()
		if err == nil {
			return ""
		}
		if g := appui.MissingGrant(err); len(g.Missing) > 0 {
			return brief("Not typed.", deniedTitle(machine, g.Missing))
		}
		return refusedWords(machine, "write", err)
	}, grant)
}

func sentence(words string) string { return strings.ToUpper(words[:1]) + words[1:] }

func (a *App) requestAccess(machine string, missing []string) {
	said := "allowed"
	for _, access := range missing {
		st, err := a.Hooks.AskAccess(machine, access)
		switch {
		case dc.VerbErrCode(err) == dc.ErrVerbUnknownVerb:
			a.Toast("The tuios on " + machine + " cannot show the request. Change its config, or update it.")
			return
		case err != nil:
			a.Toast("The request did not reach " + machine + ": " + refusedWords(machine, access, err))
			return
		case st != "allowed" && said != accessRefused:
			said = st
		}
	}
	switch said {
	case "allowed":
		a.Toast(allowedNow(machine))
		a.B.AskRights(machine)
	case accessRefused:
		a.Toast("The answer on " + machine + " was No. To change it, open Settings, Daemon, Access in tuios on " + machine + ".")
	default:
		a.Toast("tuios shows the request on " + machine + ". Choose Yes there, then try again here.")
		a.awaitRights(machine, missing)
	}
}

func (a *App) machineRights(of func() Machine) {
	ui.Show(func() bool {
		m := of()
		return m.Up() && m.Rights.May != nil
	}, func() {
		section("What this device may do", "")
		card(func() {
			rights := shownRights
			if ui.Untrack(of).State.AgentsDisabled {
				rights = []string{"list", "write", "open", "files", "preview"}
			}
			for i, right := range rights {
				if i > 0 {
					hairline(18)
				}
				a.rightRow(of, right)
			}
		})
	})
}

func (a *App) rightRow(of func() Machine, right string) {
	name := sentence(grantWords[right])
	if right == "list" && ui.Untrack(of).State.AgentsDisabled {
		name = "See terminals"
	}
	say := func() string {
		switch may, known := of().Rights.May[right]; {
		case !known:
			return "Not known"
		case may:
			return "Yes"
		}
		return "No"
	}
	words := func(clr s.Color) {
		txt(name, font.Name, tone.Text).Style(s.Grow(1), s.Basis(0))
		txt(say, font.Line, clr).Style(s.NoShrink(true))
	}
	look := s.Of(s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(12), s.MinHeight(52), s.Padding(12, 18))
	ui.Show(func() bool { return say() == "No" }, func() {
		tap(name+", No", func() {
			m := ui.Untrack(of)
			a.offerAccess(m.Name, appui.Grant{Missing: []string{right}, Table: m.Rights.Table})
		}).Style(look, s.PaddingRight(14)).Children(func() {
			words(tone.Text2)
			Icon("chevron-right", 18, tone.Text3)
		})
	}, func() {
		ui.Row().Style(look).Children(func() { words(tone.Text2) })
	})
}
