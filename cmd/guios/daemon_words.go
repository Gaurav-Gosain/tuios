package main

import (
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/Gaurav-Gosain/tuios/internal/config"

	"github.com/Gaurav-Gosain/tuios/cmd/guios/locales"
)

var (
	daemonCode    = regexp.MustCompile(` \([a-z]+(?:_[a-z]+)+\)$`)
	daemonSession = regexp.MustCompile(`\bsession-[0-9a-f]{6,}\b`)
	cliHints      = []struct {
		old string
		new func() string
	}{
		{"Mark a pane with mark_pane first", func() string {
			return "Mark a pane first, with \"" + tuiDesc("mark_pane", config.ActionDescriptions["mark_pane"]) + "\" in the command palette"
		}},
		{"Save one with layout-template save", func() string {
			return "Save one first, with \"" + strings.TrimSuffix(locales.ActionLayoutSave(), "…") + "\" in the command palette"
		}},
		{". Run 'tuios run-command --list' for the command names, or 'tuios keybinds list' for the action names", func() string { return "" }},
	}
)

func daemonStyle(msg string) bool {
	if daemonCode.MatchString(msg) {
		return true
	}
	r, _ := utf8.DecodeRuneInString(msg)
	return r < utf8.RuneSelf && unicode.IsLower(r) && !strings.HasPrefix(msg, "guios") && !strings.HasPrefix(msg, "tuios")
}

func (a *App) plainText(msg string) string {
	if !daemonStyle(msg) {
		return msg
	}
	msg = daemonCode.ReplaceAllString(msg, "")
	for _, h := range cliHints {
		msg = strings.Replace(msg, h.old, h.new(), 1)
	}
	msg = daemonSession.ReplaceAllStringFunc(msg, func(name string) string {
		for i := range a.st.Sessions {
			if s := &a.st.Sessions[i]; s.Name == name || a.sessionName(s.ID) == name {
				return "\"" + a.railName(s) + "\""
			}
		}
		return name
	})
	msg = tuiDesc("", msg)
	if r, n := utf8.DecodeRuneInString(msg); unicode.IsLower(r) && !strings.HasPrefix(msg, "guios") && !strings.HasPrefix(msg, "tuios") {
		msg = string(unicode.ToUpper(r)) + msg[n:]
	}
	if r, _ := utf8.DecodeLastRuneInString(msg); r < utf8.RuneSelf && (unicode.IsLetter(r) || unicode.IsDigit(r)) {
		msg += "."
	}
	return msg
}
