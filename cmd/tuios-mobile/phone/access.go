package phone

import (
	"errors"
	"strings"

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

const reconnecting = "Reconnecting"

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
}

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
		a.Toast(machine + " allows it now. Try again.")
	case accessRefused:
		a.Toast("The answer on " + machine + " was No. To change it, open Settings, Daemon, Access in tuios on " + machine + ".")
	default:
		a.Toast("tuios shows the question on " + machine + ". Choose Yes there, then try again here.")
	}
}

func (a *App) typingRefused(c *ui.Context, s *Style, r Route, p Pane) {
	err := p.Refusal()
	if err == nil {
		return
	}
	g := appui.MissingGrant(err)
	words := refusedWords(r.Machine, "write", err)
	if len(g.Missing) > 0 {
		words = "Not typed. " + deniedTitle(r.Machine, g.Missing)
	}
	ui.Row(c.Key("typing-refused")).Margin(4, 12, 8, 12).Padding(8, 8, 8, 16).Gap(10).AlignItems(ui.Center).Radius(appui.PhoneSelRadius).Background(s.Well).Shrink(0).Children(func() {
		ui.Box(c).Size(8, 8).Radius(4).Background(s.Need).Shrink(0)
		s.Txt(c, words, s.Type.Meta, s.Text2).Wrap().Grow(1).Basis(0)
		if len(g.Missing) > 0 && s.Pill(c.Key("allow"), "How to allow", btnSecondary, 48).Clicked() {
			a.offerAccess(r.Machine, g)
			c.Invalidate()
		}
	})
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
