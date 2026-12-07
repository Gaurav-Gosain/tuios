package main

import (
	"context"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"

	"github.com/Gaurav-Gosain/mygo"
	"github.com/Gaurav-Gosain/mygo/plugins/terminal"
	"tuios.dev/swatch"

	"github.com/Gaurav-Gosain/tuios/cmd/guios/locales"
	"github.com/Gaurav-Gosain/tuios/internal/config"
	"github.com/Gaurav-Gosain/tuios/internal/guios/client"
	"github.com/Gaurav-Gosain/tuios/internal/guios/roles"
	"github.com/Gaurav-Gosain/tuios/internal/theme"
)

const tuiosThemeName = "tuios"

type tuiosSource struct {
	mu   sync.Mutex
	file [2]string
	told [2]*string
}

var tuiosSrc tuiosSource

var omarchyGen atomic.Uint64

func init() {
	tuiosSrc.file[0], tuiosSrc.file[1] = readTuiosFile()
}

func readTuiosFile() (string, string) {
	path, err := config.GetConfigPath()
	if err != nil {
		return "", ""
	}
	if _, err := os.Stat(path); err != nil {
		return "", ""
	}
	cfg, err := config.LoadUserConfig()
	if err != nil {
		return "", ""
	}
	return cfg.Appearance.Theme, cfg.Appearance.ThemeLight
}

func (s *tuiosSource) resolve(dark bool) string {
	pick := func(i int) string {
		if s.told[i] != nil {
			return *s.told[i]
		}
		return s.file[i]
	}
	id := pick(0)
	if l := pick(1); !dark && l != "" {
		id = l
	}
	if theme.FollowsOmarchy(id) {
		id = theme.OmarchyID
	}
	if id == theme.NoneID {
		id = ""
	}
	return id
}

func tuiosThemeID(dark bool) string {
	tuiosSrc.mu.Lock()
	defer tuiosSrc.mu.Unlock()
	return tuiosSrc.resolve(dark)
}

func themeID(setting string, dark bool) string {
	if setting != tuiosThemeName && tuiosThemeExists(setting) {
		return setting
	}
	return tuiosThemeID(dark)
}

func tuiosThemeExists(id string) bool {
	if id == "" {
		return false
	}
	theme.EnsureRegistry()
	return theme.Exists(id)
}

func (a *App) themeKey() string {
	ids := [2]string{themeID(a.set.LightTheme, false), themeID(a.set.DarkTheme, true)}
	key := ids[0] + "\x00" + ids[1]
	if ids[0] == theme.OmarchyID || ids[1] == theme.OmarchyID {
		key += "\x00" + itoa(int(omarchyGen.Load()))
	}
	if n := themeEditGen.Load(); n > 0 {
		key += "\x00e" + itoa(int(n))
	}
	return key
}

func tuiosLook(id string) *look {
	th := tuiosTermTheme(id)
	if th == nil {
		return nil
	}
	return ghosttyLook(th)
}

func tuiosTermTheme(id string) *terminal.Theme {
	th, ok := roles.FromTheme(id)
	if !ok {
		return nil
	}
	return toTerm(th)
}

var previewLooks struct {
	sync.Mutex
	gen     uint64
	looks   map[string]*look
	termGen uint64
	terms   map[string]*terminal.Theme
}

func swatchTheme(id string) *terminal.Theme {
	gen := omarchyGen.Load() + themeEditGen.Load()
	previewLooks.Lock()
	defer previewLooks.Unlock()
	if previewLooks.terms == nil || previewLooks.termGen != gen {
		previewLooks.terms, previewLooks.termGen = map[string]*terminal.Theme{}, gen
	}
	th, ok := previewLooks.terms[id]
	if !ok {
		th = tuiosTermTheme(id)
		previewLooks.terms[id] = th
	}
	return th
}

func previewLook(id string, dark bool) *look {
	gen := omarchyGen.Load() + themeEditGen.Load()
	previewLooks.Lock()
	defer previewLooks.Unlock()
	if previewLooks.looks == nil || previewLooks.gen != gen {
		previewLooks.looks, previewLooks.gen = map[string]*look{}, gen
	}
	key := id
	if id == "" {
		key = "\x00" + string(rune('0'+b2i(dark)))
	}
	if l, ok := previewLooks.looks[key]; ok {
		return l
	}
	l := tuiosLook(id)
	if l == nil {
		l = ownLook(dark)
	}
	previewLooks.looks[key] = l
	return l
}

func (a *App) tuiosOptionSet(key, value string) {
	i := 0
	if key == "appearance.theme_light" {
		i = 1
	}
	tuiosSrc.mu.Lock()
	v := value
	tuiosSrc.told[i] = &v
	tuiosSrc.mu.Unlock()
	a.retheme()
}

func (a *App) shareTheme(id string, dark bool) {
	key := client.ThemeOptions[0]
	if !dark {
		key = client.ThemeOptions[1]
	}
	cl := a.local().cl
	go func() {
		applied := false
		if cl != nil {
			applied, _ = cl.SetThemeOption(key, id)
		}
		if applied {
			return
		}
		if err := saveTuiosTheme(key, id); err != nil {
			a.update(func() { a.toast(locales.ToastThemeNotSaved(err.Error())) })
		}
	}()
}

func saveTuiosTheme(key, value string) error {
	cfg, err := config.LoadUserConfig()
	if err != nil {
		return err
	}
	if err := config.SetOptionValue(cfg, key, value); err != nil {
		return err
	}
	_, err = config.SaveUserConfig(cfg)
	return err
}

func (a *App) followTuiosTheme() {
	if path, err := config.GetConfigPath(); err == nil {
		go func() {
			w, err := mygo.WatchFiles(context.Background(), filepath.Dir(path), mygo.FileWatchOptions{HintsOnly: true})
			if err != nil {
				return
			}
			defer w.Close()
			for {
				if _, err := w.Next(context.Background()); err != nil {
					return
				}
				a.update(a.loadKeys)
				th, light := readTuiosFile()
				tuiosSrc.mu.Lock()
				moved := false
				for i, v := range [2]string{th, light} {
					if v != tuiosSrc.file[i] {
						tuiosSrc.file[i], tuiosSrc.told[i], moved = v, nil, true
					}
				}
				tuiosSrc.mu.Unlock()
				if moved {
					a.update(a.retheme)
				}
			}
		}()
	}
	if theme.OmarchyInstalled() {
		if w, err := swatch.Watch(theme.OmarchySource()); err == nil {
			go func() {
				for p := range w.Changes() {
					if theme.SetOmarchyPalette(p) {
						omarchyGen.Add(1)
						a.update(a.retheme)
					}
				}
			}()
		}
	}
}

func (a *App) retheme() {
	old := currentLooks.Load()
	if l := a.looks(); l == old {
		return
	}
	light, dark := a.termThemes()
	for _, e := range a.terms {
		if e.term != nil {
			e.term.SetTheme(light, dark)
		}
	}
	if t := a.quickTermFor(a.quick.pane); t != nil {
		t.SetTheme(light, dark)
	}
	for _, w := range []*mygo.Window{a.win, a.setWin, a.quick.win} {
		if w != nil {
			w.Invalidate()
		}
	}
}

func b2i(b bool) int {
	if b {
		return 1
	}
	return 0
}
