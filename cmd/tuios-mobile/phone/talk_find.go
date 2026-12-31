package phone

import (
	"context"
	"slices"
	"strings"

	s "github.com/Gaurav-Gosain/mygo/v2/style"
	"github.com/Gaurav-Gosain/mygo/v2/ui"
	"github.com/Gaurav-Gosain/tuios/internal/appui"
)

type talkHit struct{ key, text string }

func (a *App) findInTalk(t *talk, turns *ui.Memo[[]turn]) {
	const title = "Find in conversation"
	ui.Shortcut(ui.Ctrl, ui.KeyF, func() { t.finding.Set(true) })
	a.sheetOver(t.finding, title, fixed(title), .85, func() (func(), func()) {
		type search struct {
			text  string
			rows  []turn
			at    map[string]*talkRow
			shape turnShape
		}
		query := ui.NewSignal("")
		matches := ui.NewAsyncFunc(func() search {
			return search{strings.ToLower(strings.TrimSpace(query.Get())), turns.Get(), t.at, t.shape}
		}, func(ctx context.Context, q search) ([]talkHit, error) {
			return findTalkRows(ctx, q.rows, q.at, q.text), nil
		}, func(a, b search) bool { return a.text == b.text && a.shape == b.shape })
		field := func() { pill("Search messages", "Search messages", query).ReturnKey(ui.ReturnSearch).AutoFocus() }
		return field, func() {
			ui.Loading(func() { txt("Searching…", font.Line, tone.Text2) }, func() {
				ui.Dynamic(func() {
					hits := matches.Get()
					if strings.TrimSpace(query.Get()) != "" {
						t.searchResults(hits)
					}
				})
			})
		}
	})
}

func (t *talk) searchResults(hits []talkHit) {
	if len(hits) == 0 {
		txt("No matches.", font.Line, tone.Text2)
		return
	}
	const count = 10
	page := ui.NewSignal(0)
	ui.DynamicOn(page.Get, func(from int) {
		to := min(from+count, len(hits))
		if len(hits) > count {
			row(s.Gap(8)).Children(func() {
				button("Newer", lookPlain, func() { page.Set(from - count) }).Disabled(func() bool { return from == 0 })
				button("Older", lookPlain, func() { page.Set(to) }).Disabled(func() bool { return to == len(hits) })
			})
		}
		card(func() {
			for i, h := range hits[from:to] {
				goTo := func() {
					t.finding.Set(false)
					if n := slices.IndexFunc(t.rows, func(v turn) bool { return v.key == h.key }); n >= 0 && t.list != nil {
						t.marks.current = ""
						t.list.ScrollTo(n, s.Start)
					}
				}
				item{First: i == 0, Name: fixed(h.text), Icon: "message-square", Tap: goTo}.show()
			}
		})
	})
}

func findTalkRows(ctx context.Context, rows []turn, at map[string]*talkRow, query string) []talkHit {
	if query == "" {
		return nil
	}
	var hits []talkHit
	for i := len(rows) - 1; i >= 0; i-- {
		if ctx.Err() != nil {
			return nil
		}
		r := rows[i]
		v := at[r.key]
		if v == nil || r.kind == rowFoot || r.kind == rowChanged {
			continue
		}
		match := findEntryText(&v.entry, query)
		steps := v.steps
		if r.kind == rowWork && v.work != nil {
			steps = v.work.steps
		}
		for j := range steps {
			if match != "" {
				break
			}
			st := &steps[j]
			if r.kind == rowWork && at["step-"+st.ID] != nil {
				continue
			}
			match = findEntryText(&st.Entry, query)
			if match == "" && st.Result != nil {
				match = findEntryText(st.Result, query)
			}
		}
		if match != "" {
			hits = append(hits, talkHit{r.key, match})
		}
	}
	return hits
}

func findEntryText(e *appui.Entry, query string) string {
	snippet := func(text string) string {
		lower := strings.ToLower(text)
		i := strings.Index(lower, query)
		if i < 0 {
			return ""
		}
		if i > 36 {
			start := len([]rune(lower[:i])) - 28
			text = "…" + string([]rune(text)[start:])
		}
		return oneLine(text, 120)
	}
	for _, text := range []string{e.Text, e.Plan, e.Command, e.Target, e.Description} {
		if hit := snippet(text); hit != "" {
			return hit
		}
	}
	if e.Diff != nil {
		for _, h := range e.Diff.Hunks {
			for i := range h.Lines {
				if hit := snippet(h.Lines[i].Text); hit != "" {
					return hit
				}
			}
		}
	}
	return ""
}
