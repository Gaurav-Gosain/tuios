package main

import (
	"net/url"
	"path/filepath"
	"strings"

	"github.com/Gaurav-Gosain/tuios/cmd/guios/locales"
	"github.com/Gaurav-Gosain/tuios/internal/hints"
	"github.com/Gaurav-Gosain/tuios/internal/pathroot"
)

func (a *app) openOutputPath(id, link string) bool {
	if hints.OpenableScheme(link) {
		return false
	}
	path, line, _ := hints.SplitLineCol(link)
	if strings.HasPrefix(strings.ToLower(path), "file://") {
		u, err := url.Parse(path)
		if err != nil || u.Host != "" && u.Host != "localhost" || !filepath.IsAbs(u.Path) {
			a.notify(locales.HintNoFile(link))
			return true
		}
		path = u.Path
	} else if _, _, ok := hints.PathAt(path, 0); !ok {
		if !strings.Contains(link, ":") {
			a.notify(locales.HintNotOpenable())
			return true
		}
		return false
	}
	pane := a.st.Pane(id)
	if pane == nil {
		return true
	}
	data := pane.Data.Peek()
	host := pane.Host
	if data.Host != "" {
		host = data.Host
	}
	if host == "" {
		path = pathroot.ExpandHome(path)
	}
	if !filepath.IsAbs(path) && !strings.HasPrefix(path, "~/") {
		if data.WorkDir() == "" {
			a.notify(locales.HintNoFile(link))
			return true
		}
		path = filepath.Join(data.WorkDir(), path)
	}
	if host == "" {
		a.openQuickLookAt(path, line)
		a.lookPanel.OnClose = func() {
			a.lookPanel.OnClose = nil
			if s := a.st.Session(a.st.Selected.Peek()); s != nil && s.Focus.Peek() == id && a.mode.Peek() == "" {
				a.panes.Pane(id).Focus()
			}
		}
		return true
	}
	a.openMode("files")
	sc := a.Files()
	sc.SelectMachine(host)
	if sc.Active.Peek() == host {
		sc.OpenFile(path)
	}
	return true
}
