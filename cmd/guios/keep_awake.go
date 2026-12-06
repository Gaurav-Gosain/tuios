package main

import (
	"github.com/Gaurav-Gosain/mygo/ui"

	"github.com/Gaurav-Gosain/tuios/internal/config"

	"github.com/Gaurav-Gosain/tuios/cmd/guios/locales"
)

type keepAwake struct {
	mode    string
	held    bool
	working int
	method  string
	err     string
	loaded  bool
	busy    bool
}

var keepAwakeCycle = []string{config.KeepAwakeOff, config.KeepAwakeAgents, config.KeepAwakeOn}

func keepAwakeName(mode string) string {
	switch mode {
	case config.KeepAwakeOn:
		return locales.KeepAwakeOn()
	case config.KeepAwakeAgents:
		return locales.KeepAwakeAgents()
	}
	return locales.KeepAwakeOff()
}

func (a *App) keepAwakeVerb(verb string, params map[string]any, done func()) {
	cl := a.cockpitClient()
	if cl == nil || a.ka.busy {
		return
	}
	a.ka.busy = true
	go func() {
		var st struct {
			Mode      string `json:"mode"`
			Held      bool   `json:"held"`
			Working   int    `json:"working"`
			Method    string `json:"method"`
			Error     string `json:"error,omitempty"`
			SaveError string `json:"save_error,omitempty"`
		}
		err := cl.VerbInto(verb, params, false, &st)
		a.update(func() {
			a.ka.busy = false
			if err != nil {
				a.toast(err.Error())
				return
			}
			a.ka = keepAwake{mode: st.Mode, held: st.Held, working: st.Working, method: st.Method, err: st.Error, loaded: true}
			if st.SaveError != "" {
				a.toast(locales.KeepAwakeNotSaved(st.SaveError))
			}
			if done != nil {
				done()
			}
		})
	}()
}

func (a *App) readKeepAwake() { a.keepAwakeVerb("get-keep-awake", map[string]any{}, nil) }

func (a *App) setKeepAwake(mode string) {
	a.keepAwakeVerb("set-keep-awake", map[string]any{"mode": mode}, func() {
		a.toast(locales.KeepAwakeSet(keepAwakeName(a.ka.mode)))
	})
}

func (a *App) cycleKeepAwake() {
	if !a.ka.loaded {
		a.keepAwakeVerb("get-keep-awake", map[string]any{}, a.cycleKeepAwake)
		return
	}
	i := 0
	for n, m := range keepAwakeCycle {
		if m == a.ka.mode {
			i = n
		}
	}
	a.setKeepAwake(keepAwakeCycle[(i+1)%len(keepAwakeCycle)])
}

func (a *App) keepAwakeDetail() string {
	switch {
	case !a.ka.loaded:
		return locales.KeepAwakeDetail()
	case a.ka.err != "":
		return locales.KeepAwakeCannot(a.ka.err)
	case a.ka.held:
		return locales.KeepAwakeHeld(a.ka.method)
	}
	return locales.KeepAwakeCanSleep()
}

func (a *App) keepAwakeRow(c *ui.Context, pal *palette) {
	if !a.ka.loaded && !a.ka.busy {
		a.readKeepAwake()
	}
	settingRow(c, pal, locales.KeepAwakeTitle(), a.keepAwakeDetail(), func() {
		mode := a.ka.mode
		if mode == "" {
			mode = config.KeepAwakeOff
		}
		segmented(c, "keep-awake", &mode, keepAwakeCycle,
			[]string{locales.KeepAwakeOff(), locales.KeepAwakeAgents(), locales.KeepAwakeOn()})
		if a.ka.loaded && mode != a.ka.mode && !a.ka.busy {
			a.setKeepAwake(mode)
		}
	})
}
