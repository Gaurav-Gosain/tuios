package phone

import (
	"cmp"
	"strings"
	"time"

	s "github.com/Gaurav-Gosain/mygo/v2/style"
	"github.com/Gaurav-Gosain/mygo/v2/ui"

	"github.com/Gaurav-Gosain/tuios/internal/appui"
	dc "github.com/Gaurav-Gosain/tuios/internal/daemonclient"
)

var shownRights = []string{"list", "write", "open", "respond", "mail", "transcripts", "preview"}

const accessRefused = "refused"

// whyNot is why the app cannot do something, and what the person changes so
// that it can: a setting to copy, or a right to ask for.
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

// fail says that what did not work, or offers to ask for the right that is
// missing. It is safe on any goroutine.
func (a *App) fail(machine, what string, err error) {
	if g := appui.MissingGrant(err); len(g.Missing) > 0 {
		a.later(func() { a.offerAccess(machine, g) })
		return
	}
	a.Toast(what + ": " + refusedWords(machine, "write", err))
}

// offerAccess shows which right is missing and how to give it. The dialog goes
// when the machine gives the right.
func (a *App) offerAccess(machine string, g appui.Grant) {
	w := missingGrant(machine, deniedTitle(machine, g.Missing), g)
	q := &dialog{title: w.title, ok: "OK", run: func(string) {}, why: w}
	if a.Hooks.AskAccess != nil {
		q.note = "Ask " + machine + ". tuios shows a question on its screen. Choose Yes there, then try again here."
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

// grantOf is what this device misses of rights on machine. It is empty while
// the machine is not connected. In a view, call a.on first.
func (a *App) grantOf(machine string, rights ...string) appui.Grant {
	if m := a.machineOf(machine); m == nil || !m.Up() {
		return appui.Grant{}
	}
	return a.lastGrantOf(machine, rights...)
}

// lastGrantOf is like grantOf, and while the machine is not connected it says
// what the machine allowed last.
func (a *App) lastGrantOf(machine string, rights ...string) appui.Grant {
	m := a.machineOf(machine)
	if m == nil {
		return appui.Grant{}
	}
	return appui.Grant{Missing: m.Rights.Missing(rights...), Table: m.Rights.Table}
}

// may reports whether this device has rights on machine, and shows how to give
// them when it does not. It is for a handler.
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
	for end := time.Now().Add(rightsWait); time.Now().Before(end); time.Sleep(rightsPoll) {
		rights := a.B.AskRights(machine)
		if rights.May == nil {
			return
		}
		if len(rights.Missing(missing...)) == 0 {
			a.Toast(allowedNow(machine))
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

// lookOnly is the line that says what this device may not do here, with the
// way to allow it. It shows nothing while words is empty.
func (a *App) lookOnly(machine string, words func() string, grant func() appui.Grant) {
	ui.Show(func() bool { return words() != "" }, func() {
		row(s.Padding(8, 8, 8, 16), s.Gap(10), s.MinHeight(touch), s.Radius(appui.PhoneSelRadius), s.Background(tone.Well), s.NoShrink(true)).Children(func() {
			ui.Box().Style(s.Size(s.Px(8)), s.Radius(4), s.Background(tone.Need), s.NoShrink(true))
			txt(words, font.Small, tone.Text2).Style(s.Grow(1), s.Basis(0))
			ui.Show(func() bool { return len(grant().Missing) > 0 }, func() {
				button(howToAllow, lookPlain, func() { a.offerAccess(machine, ui.Untrack(grant)) })
			})
		})
	})
}

// lacks says in place of a control that this device has no right on machine.
func (a *App) lacks(machine, right string) {
	grant := func() appui.Grant {
		a.on()
		return a.grantOf(machine, right)
	}
	a.lookOnly(machine, func() string {
		g := grant()
		if len(g.Missing) == 0 {
			return ""
		}
		return deniedTitle(machine, g.Missing)
	}, grant)
}

// typingRefused says why a pane takes no typing. refusal is what the pane
// answered last.
func (a *App) typingRefused(machine string, refusal func() error) {
	grant := func() appui.Grant {
		a.on()
		if g := a.lastGrantOf(machine, "write"); len(g.Missing) > 0 {
			return g
		}
		return appui.MissingGrant(refusal())
	}
	a.lookOnly(machine, func() string {
		a.on()
		if g := a.lastGrantOf(machine, "write"); len(g.Missing) > 0 {
			return "View only. " + deniedTitle(machine, g.Missing)
		}
		err := refusal()
		if err == nil {
			return ""
		}
		if g := appui.MissingGrant(err); len(g.Missing) > 0 {
			return "Not typed. " + deniedTitle(machine, g.Missing)
		}
		return refusedWords(machine, "write", err)
	}, grant)
}

func sentence(words string) string { return strings.ToUpper(words[:1]) + words[1:] }

// requestAccess asks the person at machine for the rights, and waits for the
// answer. It is not for the main thread.
func (a *App) requestAccess(machine string, missing []string) {
	said := "allowed"
	for _, access := range missing {
		st, err := a.Hooks.AskAccess(machine, access)
		switch {
		case dc.VerbErrCode(err) == dc.ErrVerbUnknownVerb:
			a.Toast("The tuios on " + machine + " cannot show the question. Change its config, or update it.")
			return
		case err != nil:
			a.Toast("The question did not reach " + machine + ": " + refusedWords(machine, access, err))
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
		a.Toast("tuios shows the question on " + machine + ". Choose Yes there, then try again here.")
		a.awaitRights(machine, missing)
	}
}

// machineRights lists what this device may do on a machine. A right that is
// missing leads to how to give it.
func (a *App) machineRights(of func() Machine) {
	ui.Show(func() bool {
		m := of()
		return m.Up() && m.Rights.May != nil
	}, func() {
		section("What this device may do", "")
		card(func() {
			for i, right := range shownRights {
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
