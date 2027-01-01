package main

import (
	"net/url"
	"path/filepath"
	"strings"

	"github.com/Gaurav-Gosain/tuios/cmd/guios/locales"
	"github.com/Gaurav-Gosain/tuios/internal/hints"
	"github.com/Gaurav-Gosain/tuios/internal/pathroot"
)

type outputPlace struct {
	host, path string
	line       int
}

func (a *app) openOutputPath(id, link string) bool {
	if hints.OpenableScheme(link) {
		return false
	}
	if bare, _, _ := hints.SplitLineCol(link); strings.Contains(link, ":") && !strings.HasPrefix(strings.ToLower(bare), "file://") {
		if _, _, ok := hints.PathAt(bare, 0); !ok {
			return false
		}
	}
	at, ok := a.outputPath(id, link)
	if !ok {
		return true
	}
	if at.host == "" {
		a.openQuickLookAt(at.path, at.line)
		a.lookPanel.OnClose = func() {
			a.lookPanel.OnClose = nil
			if s := a.st.Active(); s != nil && s.Focus.Peek() == id && a.mode.Peek() == "" {
				a.panes.Pane(id).Focus()
			}
		}
		return true
	}
	a.openMode("files")
	sc := a.Files()
	sc.SelectMachine(at.host)
	if sc.Active.Peek() == at.host {
		sc.OpenFile(at.path)
	}
	return true
}

func (a *app) outputPath(id, link string) (at outputPlace, ok bool) {
	path, line, _ := hints.SplitLineCol(link)
	if strings.HasPrefix(strings.ToLower(path), "file://") {
		u, err := url.Parse(path)
		if err != nil || u.Host != "" && u.Host != "localhost" || !filepath.IsAbs(u.Path) {
			a.notify(locales.HintNoFile(link))
			return at, false
		}
		path = u.Path
	} else if _, _, ok := hints.PathAt(path, 0); !ok {
		a.notify(locales.HintNotOpenable())
		return at, false
	}
	pane := a.st.Pane(id)
	if pane == nil {
		return at, false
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
			return at, false
		}
		path = filepath.Join(data.WorkDir(), path)
	}
	return outputPlace{host: host, path: path, line: line}, true
}
