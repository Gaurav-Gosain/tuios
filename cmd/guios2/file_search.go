package main

import (
	"github.com/Gaurav-Gosain/mygo/v2/ui"

	"github.com/Gaurav-Gosain/tuios/cmd/guios2/files"
	"github.com/Gaurav-Gosain/tuios/cmd/guios2/keys"
	"github.com/Gaurav-Gosain/tuios/cmd/guios2/palette"
	"github.com/Gaurav-Gosain/tuios/internal/config"
	"github.com/Gaurav-Gosain/tuios/internal/session"
)

func (a *app) findFile(ev ui.KeyEvent, m files.MachineSource) bool {
	key, ok := keys.KeyString(ev.Mods, ev.Key)
	if !ok || a.router.Registry().Action(config.TableFiles, key) != "files_find" {
		return false
	}
	host, dir := m.Host, m.Root
	sc := a.Files()
	cl := a.client()
	remote := a.ag.Remote(host)
	if host != "" && remote == nil || host == "" && cl == nil {
		a.notify("The machine is offline. Reconnect and try again.")
		return true
	}
	a.ch.palette.ShowFileSearch(func(query string) ([]*palette.Item, string) {
		var res struct {
			Capped  bool                `json:"capped"`
			Entries []session.FoundFile `json:"entries"`
		}
		args := map[string]any{"dir": dir, "query": query}
		var err error
		if host != "" {
			err = remote.Call("file-find", args, &res)
		} else {
			err = cl.VerbInto("file-find", args, false, &res)
		}
		if err != nil {
			return nil, "Cannot search this folder. Check the connection and try again."
		}
		items := make([]*palette.Item, 0, len(res.Entries))
		for _, entry := range res.Entries {
			path := entry.Rel
			item := &palette.Item{Key: path, Title: entry.Rel, Kind: palette.KindCommand, NoDot: true}
			items = append(items, item.OnRun(func() {
				if sc.Active.Peek() == host {
					sc.OpenResult(m, path)
				}
			}))
		}
		if res.Capped && len(items) > 0 {
			items[0].Trail = "Partial results"
		}
		return items, "No files match. Try another name."
	})
	return true
}
