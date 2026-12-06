package main

import (
	"strconv"
	"strings"
	"time"

	"github.com/Gaurav-Gosain/mygo/ui"

	"github.com/Gaurav-Gosain/tuios/internal/guios/client"
	"github.com/Gaurav-Gosain/tuios/internal/guios/proto"
	"github.com/Gaurav-Gosain/tuios/internal/session"
	"github.com/Gaurav-Gosain/tuios/internal/units"

	"github.com/Gaurav-Gosain/tuios/cmd/guios/locales"
)

const ckRecapFiles = 2

type ckRecapView struct {
	key     string
	loading bool
	recap   *session.AgentActivityRecap
}

func (a *App) ckRecapFor(ag client.Agent) *ckRecapView {
	if ag.Host != "" || ag.Window == "" {
		return nil
	}
	key := ag.Key() + "\x00" + strconv.FormatInt(ag.StateAt, 10)
	v := &a.ck.recap
	if v.key == key {
		return v
	}
	cl := a.cockpitClient()
	if cl == nil {
		return nil
	}
	*v = ckRecapView{key: key, loading: true}
	go func() {
		var res struct {
			Recap *session.AgentActivityRecap `json:"recap"`
		}
		err := cl.VerbInto("agent-activity", map[string]any{"session": ag.Session, "window": ag.Window, "recap": true, "limit": 1}, false, &res)
		a.update(func() {
			if a.ck.recap.key != key {
				return
			}
			a.ck.recap.loading = false
			if err == nil {
				a.ck.recap.recap = res.Recap
			}
		})
	}()
	return v
}

func recapEmpty(rc *session.AgentActivityRecap) bool {
	return rc == nil || rc.Turns == 0 && rc.FilesTotal == 0 && rc.Commands == 0 && rc.Tests == nil && rc.LastSaid == ""
}

func (a *App) ckRecap(c *ui.Context, pal *palette, ag client.Agent) {
	v := a.ckRecapFor(ag)
	if v == nil || !v.loading && recapEmpty(v.recap) {
		return
	}
	ui.Text(c, locales.CockpitRecap()).FontSize(fsSmall).FontWeight(wMedium).TextColor(pal.textMuted).SingleLine().Margin(8, 0, 0, 0)
	line := func(s string) {
		ui.Text(c, s).FontSize(fsSmall).TextColor(pal.text)
	}
	if v.loading {
		line(locales.RecapReading(a.ckAgentName(ag)))
		return
	}
	for _, s := range recapSentences(v.recap, c.Now()) {
		line(s)
	}
}

func recapSentences(rc *session.AgentActivityRecap, now time.Time) []string {
	var out []string
	if rc.Since > 0 {
		out = append(out, locales.RecapSince(time.Unix(0, rc.Since).Format("15:04"), units.Waited(rc.Since, now)))
	}
	line := locales.RecapTurns(int(rc.Turns))
	if rc.FilesTotal > 0 {
		line += " " + locales.RecapFiles(rc.FilesTotal, recapFileNames(rc.Files, rc.FilesTotal, rc.Folder))
	}
	out = append(out, line)
	line = locales.RecapCommands(rc.Commands)
	if t := rc.Tests; t != nil {
		cmd, ago := recapTestCommand(t.Cmdline), units.Waited(t.At, now)
		switch {
		case t.OK == nil:
			line += " " + locales.RecapTestsRan(cmd, ago)
		case *t.OK:
			line += " " + locales.RecapTestsPassed(cmd, ago)
		default:
			line += " " + locales.RecapTestsFailed(cmd, ago)
		}
	}
	out = append(out, line)
	if rc.LastSaid != "" {
		out = append(out, locales.RecapLastSaid(flat(rc.LastSaid)))
	}
	return out
}

func recapFileNames(files []string, total int, root string) string {
	var names []string
	for _, f := range files {
		if len(names) == ckRecapFiles {
			break
		}
		names = append(names, recapPath(f, root))
	}
	list := strings.Join(names, ", ")
	if more := total - len(names); more > 0 {
		return locales.RecapFilesMore(list, itoa(more))
	}
	return list
}

func recapPath(f, root string) string {
	if root != "" && root != "/" {
		if rel, ok := strings.CutPrefix(f, strings.TrimSuffix(root, "/")+"/"); ok && rel != "" {
			return rel
		}
	}
	return proto.ShortDir(f)
}

func recapTestCommand(cmdline string) string {
	const most = 4
	var keep []string
	for w := range strings.FieldsSeq(flat(cmdline)) {
		if strings.ContainsAny(w, "|;&<>") {
			break
		}
		if strings.HasPrefix(w, "-") || len(keep) == 0 && strings.Contains(w, "=") {
			continue
		}
		if len(keep) == most {
			keep = append(keep, "…")
			break
		}
		keep = append(keep, w)
	}
	if len(keep) == 0 {
		return flat(cmdline)
	}
	return strings.Join(keep, " ")
}
