package start

import (
	"strings"

	s "github.com/Gaurav-Gosain/mygo/v2/style"
	"github.com/Gaurav-Gosain/mygo/v2/ui"

	"github.com/Gaurav-Gosain/tuios/cmd/guios/locales"
	"github.com/Gaurav-Gosain/tuios/cmd/guios2/actions"
	"github.com/Gaurav-Gosain/tuios/cmd/guios2/dialog"
	"github.com/Gaurav-Gosain/tuios/cmd/guios2/theme"
	"github.com/Gaurav-Gosain/tuios/internal/config"
	"github.com/Gaurav-Gosain/tuios/pkg/fuzzy"
)

type helpRow struct {
	group, keys, what string
}

type helpGroup struct {
	title string
	rows  []helpRow
}

// OpenHelp shows the keys list.
func (st *Start) OpenHelp() {
	st.query.Set("")
	st.Help.Set(true)
}

func (st *Start) helpRows() []helpRow {
	cfg := st.d.Config()
	if cfg == nil {
		cfg = config.DefaultConfig()
	}
	var rows []helpRow
	for _, e := range actions.Catalog() {
		if w, _ := actions.KeysFor(nil, cfg, e, st.d.OS); w != "" {
			rows = append(rows, helpRow{"guios", w, strings.TrimSuffix(e.Title, "…")})
		}
	}
	reg := config.NewKeybindRegistry(cfg)
	rep := reg.Report(config.PaneFacts{})
	names := map[string]string{}
	for _, sc := range config.ScopesFor(&reg.GetConfig().Keybindings) {
		names[sc.ID] = sc.Name
	}
	lead := actions.ChordFor(rep.Leader, st.d.OS)
	rows = append(rows, helpRow{"tuios", lead, "Leader key: press it before a prefix key"})
	for _, b := range rep.Bindings {
		if b.Unbound || b.Shadowed || b.Key == "" || b.Section == config.SectionGUI {
			continue
		}
		what := b.Desc
		if what == "" {
			what = b.Action
		}
		keys := b.Press
		if keys == "" {
			keys = b.Key
		}
		group := "tuios"
		if n := names[b.Scope]; n != "" {
			group = "tuios · " + n
		}
		rows = append(rows, helpRow{group, chordsFor(keys, st.d.OS), what})
	}
	return rows
}

func chordsFor(keys, targetOS string) string {
	var out []string
	for k := range strings.FieldsSeq(keys) {
		if c := actions.ChordFor(k, targetOS); c != "" {
			out = append(out, c)
		} else {
			out = append(out, k)
		}
	}
	return strings.Join(out, " ")
}

func filterRows(rows []helpRow, q string) []helpGroup {
	q = strings.TrimSpace(q)
	var out []helpGroup
	for _, r := range rows {
		if q != "" && !fuzzy.Match(q, r.what) && !strings.Contains(strings.ToLower(r.keys), strings.ToLower(q)) && !fuzzy.Match(q, r.group) {
			continue
		}
		if len(out) == 0 || out[len(out)-1].title != r.group {
			out = append(out, helpGroup{title: r.group})
		}
		g := &out[len(out)-1]
		g.rows = append(g.rows, r)
	}
	return out
}

var (
	findRow   = s.Of(s.Direction(s.Horizontal), s.Gap(10), s.Align(s.Center))
	findIcon  = s.Of(s.Width(15), s.Height(15), s.TextColor(theme.Text3), s.NoShrink(true))
	list      = s.Of(s.MaxHeight(420), s.MarginTop(4))
	groupHead = s.Of(s.FontSize(12), s.FontWeight(s.Medium), s.TextColor(theme.Text3), s.Padding(12, 2, 4, 2), s.SingleLine(true))
	keyRow    = s.Of(s.Direction(s.Horizontal), s.Height(30), s.Gap(12), s.Align(s.Center), s.Padding(0, 2))
	keyBox    = s.Of(s.Width(130), s.NoShrink(true), s.Direction(s.Horizontal))
	whatText  = s.Of(s.FontSize(13), s.TextColor(theme.Text), s.SingleLine(true), s.Ellipsis("…"), s.Shrink(1))
	noRows    = s.Of(s.FontSize(13), s.TextColor(theme.Text3), s.Padding(12, 2))
)

// HelpView shows the keys list while Help is true.
func (st *Start) HelpView() {
	dialog.Show(st.Help, dialog.Frame{Title: locales.HelpTitle(), Width: 720, Cancel: "Close", FocusBody: true}, func() {
		rows := st.helpRows()
		ui.Row().Style(findRow).Children(func() {
			ui.Icon(iconSearch).Style(findIcon)
			dialog.Input(st.query, locales.HelpPlaceholder(), true).Style(s.Grow(1))
		})
		ui.ScrollView().Style(list).Children(func() {
			ui.DynamicOn(st.query.Get, func(q string) {
				groups := filterRows(rows, q)
				if len(groups) == 0 {
					ui.Text(locales.PaletteNoMatches()).Style(noRows)
					return
				}
				for _, g := range groups {
					ui.Text(g.title).Style(groupHead)
					for _, r := range g.rows {
						ui.Row().Style(keyRow).Children(func() {
							ui.Row().Style(keyBox).Children(func() { ui.Text(r.keys).Style(keyCap) })
							ui.Text(r.what).Style(whatText)
						})
					}
				}
			})
		})
		dialog.Note(locales.HelpFooter())
	})
}
