package session

import (
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/Gaurav-Gosain/tuios/internal/config"
	"github.com/Gaurav-Gosain/tuios/internal/jsonx"
	"github.com/Gaurav-Gosain/tuios/internal/rexclient"
	"github.com/Gaurav-Gosain/tuios/internal/theme"
)

const rexImportWait = 5 * time.Second

// SetRexTheme gives the Rex bridge the theme of config.toml. The bridge sets
// the colours of each block that shows a tuios pane, and asks each Rex app to
// import the theme once per theme.
func (d *Daemon) SetRexTheme(id string) {
	d.rex.mu.Lock()
	changed := d.rex.theme != id
	d.rex.theme = id
	d.rex.mu.Unlock()
	if b := d.rex.cur.Load(); b != nil && changed {
		select {
		case b.kick <- struct{}{}:
		default:
		}
	}
}

func (d *Daemon) rexTheme() string {
	d.rex.mu.Lock()
	defer d.rex.mu.Unlock()
	if d.rex.theme == "none" {
		return ""
	}
	return d.rex.theme
}

func (l *rexLink) paint() {
	id := l.b.d.rexTheme()
	if id == "" {
		return
	}
	if l.colorsID != id {
		c, err := theme.Terminal(id)
		if err != nil {
			logPrintf("[REX] The bridge did not read the theme %s: %v", id, err)
			return
		}
		l.colors, l.colorsID = c, id
	}
	for block := range l.shown {
		if l.painted[block] == id {
			continue
		}
		b, _, ok := l.find(block)
		if !ok {
			continue
		}
		if !l.ctl.Supports("com.superlogical.terminal.set_theme") {
			return
		}
		l.painted[block] = id
		if err := l.ctl.SetTheme(b, l.colors, rexCallWait); err != nil {
			logPrintf("[REX] The bridge did not set the colours of block %s: %v", block, err)
		}
	}
	l.importTheme(id)
}

func rexImportedPath() string {
	return filepath.Join(getResurrectionDir(), "rex", "theme-imported")
}

func (l *rexLink) importTheme(id string) {
	if l.imported == id {
		return
	}
	var previous map[string]string
	if b, err := os.ReadFile(rexImportedPath()); err == nil {
		if jsonx.Unmarshal(b, &previous) != nil {
			previous = nil
		}
	}
	if !l.ctl.Supports("client.perform") || !l.ctl.Supports("client.list") {
		return
	}
	apps, err := l.ctl.Clients([]string{"app"}, rexCallWait)
	if err != nil {
		logPrintf("[REX] The bridge did not list the Rex apps: %v", err)
		return
	}
	asked := map[string]string{}
	done := map[string]string{}
	var targets []rexclient.ClientInfo
	for _, a := range apps {
		switch {
		case strings.HasPrefix(a.Info.Name, "tuios"):
		case previous[a.ID] == id:
			done[a.ID] = id
			asked[a.ID] = id
		case l.tried[a.ID] == id:
			asked[a.ID] = id
		default:
			asked[a.ID] = id
			targets = append(targets, a)
		}
	}
	l.tried = asked
	if len(targets) == 0 {
		if len(done) > 0 {
			l.imported = id
		}
		return
	}
	path, err := writeRexTheme(id)
	if err != nil {
		logPrintf("[REX] The bridge did not write the theme %s for Rex: %v", id, err)
		return
	}
	imported := false
	for _, a := range targets {
		err := l.ctl.Perform(a.ID, "client.theme.import", map[string]string{"path": path}, rexImportWait)
		if err == nil {
			done[a.ID] = id
			imported = true
			continue
		}
		logPrintf("[REX] The Rex app %s did not import the theme %s (%v). Turn on Remote Control in the app to let tuios set its theme.", a.ID, id, err)
	}
	if !imported {
		return
	}
	l.imported = id
	p := rexImportedPath()
	if data, err := jsonx.Marshal(done); err == nil && os.MkdirAll(filepath.Dir(p), 0o700) == nil {
		_ = os.WriteFile(p, data, 0o600)
	}
	logPrintf("[REX] The Rex app imported the theme %s.", id)
}

func writeRexTheme(id string) (string, error) {
	text, err := theme.ExportGhostty(id)
	if err != nil {
		return "", err
	}
	cfg, err := config.GetConfigPath()
	if err != nil {
		return "", err
	}
	dir := filepath.Join(filepath.Dir(cfg), "rex-themes")
	if err := os.MkdirAll(dir, 0o750); err != nil {
		return "", err
	}
	path := filepath.Join(dir, "tuios-"+id)
	return path, os.WriteFile(path, text, 0o600)
}
