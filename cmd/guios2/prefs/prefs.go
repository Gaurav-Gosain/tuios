// Package prefs loads guios's settings file, follows it as it changes, and
// applies what the shell shows of it: the appearance and the chrome hue of
// the tuios theme. Panes and other streams read Settings for the rest.
package prefs

import (
	"context"
	"os"
	"path/filepath"
	"reflect"

	"github.com/Gaurav-Gosain/mygo/v2"
	s "github.com/Gaurav-Gosain/mygo/v2/style"
	"github.com/Gaurav-Gosain/mygo/v2/ui"

	"github.com/Gaurav-Gosain/tuios/cmd/guios2/theme"
	"github.com/Gaurav-Gosain/tuios/internal/config"
	"github.com/Gaurav-Gosain/tuios/internal/guios/roles"
	"github.com/Gaurav-Gosain/tuios/internal/guios/settings"
)

// Prefs holds the settings as signals.
type Prefs struct {
	// Settings is the settings file as it last read.
	Settings *ui.Signal[settings.Settings]
	// TuiosTheme is the theme of the tuios config, for a setting of
	// "tuios": the dark one and the light one ("" for the dark one).
	TuiosTheme *ui.Signal[[2]string]
	// Dock is the dock section of the tuios config, for the dock cells.
	Dock *ui.Signal[config.DockConfig]
}

// Load reads the settings file and the tuios theme.
func Load() *Prefs {
	t, d := readTuios()
	return &Prefs{
		Settings:   ui.NewSignalFunc(settings.Load(), func(a, b settings.Settings) bool { return reflect.DeepEqual(a, b) }),
		TuiosTheme: ui.NewSignal(t),
		Dock:       ui.NewSignalFunc(d, func(a, b config.DockConfig) bool { return reflect.DeepEqual(a, b) }),
	}
}

func readTuios() ([2]string, config.DockConfig) {
	if _, err := config.GetConfigPath(); err != nil {
		return [2]string{}, config.DockConfig{}
	}
	cfg, err := config.LoadUserConfig()
	if err != nil {
		return [2]string{}, config.DockConfig{}
	}
	return [2]string{cfg.Appearance.Theme, cfg.Appearance.ThemeLight}, cfg.Dock
}

// Apply follows the settings in the current window: the appearance and the
// chrome hue. It reloads the settings and the tuios config as their files
// change. Call it once in the window's view.
func (p *Prefs) Apply() {
	c := ui.Current()
	ui.Watch(func() string { return p.Settings.Get().Appearance }, func(a, _ string) {
		mygo.Theme.SetSource(mygo.ThemeSource(a))
	})
	ui.Watch(func() string { return p.Settings.Get().Accent }, func(a, _ string) {
		h, ok := theme.Accents[a]
		if !ok {
			h = theme.DefaultAccent
		}
		theme.AccentHue.Set(h)
	})
	ui.Watch(func() string { return p.darkThemeID() }, func(id, _ string) {
		h := float32(theme.DefaultHue)
		if t, ok := roles.FromTheme(id); ok {
			if x, ok := theme.HueOf(s.RGB(t.Background.R, t.Background.G, t.Background.B)); ok {
				h = x
			}
		}
		theme.Hue.Set(h)
	})
	ctx, stop := context.WithCancel(context.Background())
	ui.OnCleanup(stop)
	go watch(ctx, filepath.Dir(settings.Path()), func() {
		cur := settings.Load()
		c.Post(func() { p.Settings.Set(cur) })
	})
	if path, err := config.GetConfigPath(); err == nil {
		go watch(ctx, filepath.Dir(path), func() {
			t, d := readTuios()
			c.Post(func() {
				p.TuiosTheme.Set(t)
				p.Dock.Set(d)
			})
		})
	}
}

func (p *Prefs) darkThemeID() string {
	_, dark := p.ThemeIDs()
	return dark
}

// ThemeIDs returns the ids of the tuios themes of the light and the dark
// appearance: those the settings pick, or the tuios config's where they
// pick "tuios" or none. The config's dark theme serves both where it sets
// no light one.
func (p *Prefs) ThemeIDs() (light, dark string) {
	set, cfg := p.Settings.Get(), p.TuiosTheme.Get()
	pick := func(id, tuios string) string {
		if id == "" || id == "tuios" {
			return tuios
		}
		return id
	}
	cfgLight := cfg[1]
	if cfgLight == "" {
		cfgLight = cfg[0]
	}
	return pick(set.LightTheme, cfgLight), pick(set.DarkTheme, cfg[0])
}

func watch(ctx context.Context, dir string, changed func()) {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return
	}
	w, err := mygo.WatchFiles(ctx, dir, mygo.FileWatchOptions{HintsOnly: true})
	if err != nil {
		return
	}
	defer w.Close()
	for {
		if _, err := w.Next(ctx); err != nil {
			return
		}
		changed()
	}
}
