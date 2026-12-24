package phone

import (
	"errors"
	"strings"
	"time"

	"github.com/Gaurav-Gosain/mygo/ui"

	"github.com/Gaurav-Gosain/tuios/internal/appui"
	dc "github.com/Gaurav-Gosain/tuios/internal/daemonclient"
)

var grantWords = map[string]string{
	"list":        "read panes and agents",
	"mail":        "send messages to agents",
	"open":        "start programs",
	"write":       "type in panes or change them",
	"respond":     "answer agents",
	"files":       "copy files",
	"preview":     "open pages",
	"transcripts": "read conversations",
}

const (
	reconnecting = "Reconnecting"
	howToAllow   = "How to allow"
	rightsWait   = 2 * time.Minute
	rightsPoll   = 4 * time.Second
)

var shownRights = []string{"list", "write", "open", "respond", "mail", "transcripts", "preview"}

func (a *App) reconnects(machine string) bool {
	for _, m := range a.snap.Machines {
		if m.Name == machine {
			return m.Status.Text == reconnecting
		}
	}
	return false
}

func deniedTitle(machine string, missing []string) string {
	var may []string
	for _, m := range missing {
		if w := grantWords[m]; w != "" {
			may = append(may, w)
		}
	}
	if len(may) == 0 {
		return machine + " does not let this device do this."
	}
	return machine + " does not let this device " + strings.Join(may, " or ") + "."
}

func quotedGrants(missing []string) string {
	return "\"" + strings.Join(missing, "\" and \"") + "\""
}

func grantLine(machine string, g appui.Grant) string {
	where := "the allow list of this device"
	if g.Table != "" {
		where = "allow in " + g.Table
	}
	return "Add " + quotedGrants(g.Missing) + " to " + where + " in the config of tuios on " + machine + ". Then run tuios config apply there."
}

func missingGrant(machine, title string, g appui.Grant) *whyNot {
	table := g.Table
	if table == "" {
		table = `[hosts."*"]`
	}
	return &whyNot{
		title:   title,
		body:    "To allow it, run tuios config edit on " + machine + ". Add " + quotedGrants(g.Missing) + " to this list:",
		setting: []string{table, "allow = [..., " + strings.ReplaceAll(quotedGrants(g.Missing), " and ", ", ") + "]"},
		after:   "Save the file. Then run tuios config apply.",
		missing: g.Missing,
		grant:   true,
	}
}

// Refused says in plain words why machine did not do what the app asked for.
// grant is the access that the call needs, for an answer that names none.
func Refused(machine, grant string, err error) string { return refusedWords(machine, grant, err) }

func (a *App) fail(machine, what string, err error) {
	if g := appui.MissingGrant(err); len(g.Missing) > 0 {
		a.pending <- func() { a.offerAccess(machine, g) }
		a.redraw()
		return
	}
	a.Toast(what + ": " + refusedWords(machine, "write", err))
}

func (a *App) offerAccess(machine string, g appui.Grant) {
	w := missingGrant(machine, deniedTitle(machine, g.Missing), g)
	q := &askState{title: w.title, ok: "OK", run: func(string) {}, why: w}
	if a.Hooks.AskAccess != nil {
		q.note = "Ask " + machine + ". tuios shows a question on its screen. Choose Yes there, then try again here."
		q.ok = "Ask " + machine
		w.body = "Or change the config. Run tuios config edit on " + machine + ". Add " + quotedGrants(g.Missing) + " to this list:"
		q.run = func(string) { a.requestAccess(machine, g.Missing) }
	}
	a.ask = q
	go func() {
		if len(a.B.AskRights(machine).Missing(g.Missing...)) > 0 || len(g.Missing) == 0 {
			return
		}
		if m := a.B.Snapshot().machine(machine); m == nil || !m.Rights.May[g.Missing[0]] {
			return
		}
		a.pending <- func() {
			if a.ask == q {
				a.ask = nil
				a.toast, a.toastAt = allowedNow(machine), a.now()
			}
		}
		a.redraw()
	}()
}

func allowedNow(machine string) string { return machine + " allows it now. Try again." }

func (a *App) grantOf(machine string, rights ...string) appui.Grant {
	m := a.machineOf(machine)
	if m == nil || !m.Up() {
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
	a.redraw()
	return false
}

func (a *App) viewOnly(machine string) bool { return len(a.grantOf(machine, "write").Missing) > 0 }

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

func (a *App) lacks(c *ui.Context, s *Style, machine, right string) bool {
	g := a.grantOf(machine, right)
	if len(g.Missing) == 0 {
		return false
	}
	a.lookOnly(c.Key("look-only"), s, machine, deniedTitle(machine, g.Missing), g).Margin(8, 12, 12, 12)
	return true
}

func (a *App) lookOnly(c *ui.Context, s *Style, machine, words string, g appui.Grant) ui.Element {
	return ui.Row(c).Padding(8, 8, 8, 16).Gap(10).AlignItems(ui.Center).Radius(appui.PhoneSelRadius).Background(s.Well).Shrink(0).Children(func() {
		ui.Box(c).Size(8, 8).Radius(4).Background(s.Need).Shrink(0)
		s.Txt(c, words, s.Type.Meta, s.Text2).Wrap().Grow(1).Basis(0)
		if len(g.Missing) > 0 && s.Pill(c.Key("allow"), howToAllow, btnSecondary, 48).Clicked() {
			a.offerAccess(machine, g)
			c.Invalidate()
		}
	})
}

func (a *App) machineRights(c *ui.Context, s *Style, m *Machine) {
	if !m.Up() || m.Rights.May == nil {
		return
	}
	s.Section(c, "What this device may do", 0)
	a.group(c, s, func() {
		for i, right := range shownRights {
			if i > 0 {
				s.Hairline(c, 16).MarginRight(16)
			}
			may, known := m.Rights.May[right]
			var row ui.Element
			if known && !may {
				row = ui.ButtonBase(c.Key("right-" + right)).Row().Label(sentence(grantWords[right]) + ", No")
			} else {
				row = ui.Row(c.Key("right-" + right))
			}
			row.MinHeight(52).Padding(14, 16).Gap(12).AlignItems(ui.Center).Children(func() {
				s.Txt(c, sentence(grantWords[right]), s.Type.RowName, s.Text).Wrap().TextAlign(ui.Start).Grow(1).Basis(0)
				switch {
				case !known:
					s.Txt(c, "Not known", s.Type.RowLine, s.Text3).Shrink(0)
				case may:
					s.Txt(c, "Yes", s.Type.RowLine, s.Text2).Shrink(0)
				default:
					s.Txt(c, "No", s.Type.RowLine, s.Need).Shrink(0)
					Icon(c, "chevron-right", 18, s.Text3)
				}
			})
			if known && !may && row.Clicked() {
				a.offerAccess(m.Name, appui.Grant{Missing: []string{right}, Table: m.Rights.Table})
				c.Invalidate()
			}
		}
	})
}

func sentence(words string) string { return strings.ToUpper(words[:1]) + words[1:] }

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

func (a *App) typingRefused(c *ui.Context, s *Style, r Route, p Pane) {
	if g := a.grantOf(r.Machine, "write"); len(g.Missing) > 0 {
		a.lookOnly(c.Key("typing-refused"), s, r.Machine, "View only. "+deniedTitle(r.Machine, g.Missing), g).Margin(4, 12, 8, 12)
		return
	}
	err := p.Refusal()
	if err == nil {
		return
	}
	g := appui.MissingGrant(err)
	words := refusedWords(r.Machine, "write", err)
	if len(g.Missing) > 0 {
		words = "Not typed. " + deniedTitle(r.Machine, g.Missing)
	}
	a.lookOnly(c.Key("typing-refused"), s, r.Machine, words, g).Margin(4, 12, 8, 12)
}

func forbiddenWords(machine, grant string, err error) string {
	g := appui.MissingGrant(err)
	if ve, ok := errors.AsType[*dc.VerbCallError](err); ok && len(g.Missing) == 0 && ve.Hint != nil && ve.Hint.Detail != "" {
		return machine + " refused this device. " + strings.TrimPrefix(ve.Hint.Detail, "Nothing was done. ")
	}
	if len(g.Missing) == 0 {
		g.Missing = []string{grant}
	}
	return deniedTitle(machine, g.Missing) + " " + grantLine(machine, g)
}
