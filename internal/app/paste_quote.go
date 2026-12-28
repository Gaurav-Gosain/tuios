package app

import (
	"runtime"
	"strings"

	"github.com/Gaurav-Gosain/tuios/internal/pastequote"
	"github.com/Gaurav-Gosain/tuios/internal/terminal"
)

func (m *OS) paneDialect(w *terminal.Window) pastequote.Dialect {
	t := pastequote.Target{Program: w.ForegroundCmd, Dir: remoteFolder(w.Cwd), Agent: w.AgentHarness != ""}
	if m.paneIsLocal(w) {
		t.GOOS, t.Program = runtime.GOOS, paneProgram(w)
	} else if v, ok := m.attachedView(); ok && w.Host == "" {
		t.GOOS = v.OS
	}
	return t.Dialect()
}

func quotePaths(d pastequote.Dialect, paths []string) (text, refusal string) {
	quoted := make([]string, len(paths))
	for i, p := range paths {
		if quoted[i], refusal = pastequote.Path(d, p); refusal != "" {
			return "", refusal
		}
	}
	return strings.Join(quoted, " "), ""
}
