package main

import (
	"strings"

	"github.com/Gaurav-Gosain/tuios/cmd/guios2/palette"
	"github.com/Gaurav-Gosain/tuios/cmd/guios2/reader"
	"github.com/Gaurav-Gosain/tuios/internal/releasenotes"
	"github.com/Gaurav-Gosain/tuios/skills"
)

func (a *app) wireReading() {
	a.ch.palette.Help = a.helpRows
	a.ch.reg.Handle(func() { a.ch.palette.ShowWith(palette.HelpToken) }, "search_help")
	a.ch.reg.Handle(a.openReleaseNotes, "release_notes")
}

func (a *app) openReleaseNotes() {
	version, text := releasenotes.Current()
	if text == "" {
		a.say("This build has no release notes.")
		return
	}
	a.ch.reader.Show([]reader.Page{{Title: "What is new in tuios " + version, Text: text}}, 0, nil)
}

func (a *app) helpRows(query string, n int) []*palette.Item {
	found := skills.Search(query, n)
	rows := make([]*palette.Item, 0, len(found))
	for i, sec := range found {
		rows = append(rows, (&palette.Item{
			Key: "help:" + sec.Topic + ":" + sec.Heading, Kind: palette.KindCommand, Group: "Help", Title: helpHeading(sec), Trail: "help",
			About: "Read this part of the help.", Enter: "Read",
		}).OnRun(func() { a.openHelp(query, found, i) }))
	}
	return rows
}

func helpHeading(sec skills.Section) string {
	if sec.Heading == "" {
		return sec.Topic
	}
	return sec.Heading
}

func (a *app) openHelp(query string, found []skills.Section, at int) {
	pages := make([]reader.Page, len(found))
	for i, sec := range found {
		text := sec.Text
		if first, rest, ok := strings.Cut(text, "\n"); ok && strings.HasPrefix(first, "#") {
			text = strings.TrimLeft(rest, "\n")
		}
		pages[i] = reader.Page{Title: "Help: " + helpHeading(sec), Note: "tuios --skill " + sec.Topic, Text: text}
	}
	a.ch.reader.Show(pages, at, func(i int) {
		sec := found[i]
		if strings.TrimSpace(a.ch.spawn.Task.Peek()) == "" {
			a.ch.spawn.Task.Set("Answer this question about tuios: " + query + "\n\nThis part of the tuios skill (tuios --skill " + sec.Topic +
				") may help:\n\n" + sec.Text)
			a.ch.spawn.FollowTask()
		}
		a.ch.spawn.Show()
	})
}
