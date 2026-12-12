package settings

import (
	"github.com/Gaurav-Gosain/mygo/v2/ui"

	"github.com/Gaurav-Gosain/tuios/cmd/guios/locales"
	"github.com/Gaurav-Gosain/tuios/internal/config"
)

func (w *Window) loadConf() {
	cfg, err := w.d.LoadConfig()
	if err != nil || cfg == nil {
		cfg = config.DefaultConfig()
	}
	w.conf.Set(cfg)
}

func (w *Window) editConf(fn func(*config.UserConfig)) bool {
	cfg, err := w.d.LoadConfig()
	if err != nil || cfg == nil {
		w.d.Notify(locales.ToastSaveSettingsFailed(errText(err)))
		return false
	}
	fn(cfg)
	if err := w.d.SaveConfig(cfg); err != nil {
		w.d.Notify(locales.ToastSaveSettingsFailed(err.Error()))
		return false
	}
	w.conf.Set(cfg)
	if w.d.Reload != nil {
		w.d.Reload()
	}
	return true
}

func errText(err error) string {
	if err == nil {
		return "no config"
	}
	return err.Error()
}

func bindConf[T comparable](w *Window, read func(*config.UserConfig) T, write func(*config.UserConfig, T)) *ui.Signal[T] {
	sig := ui.NewSignal(read(w.conf.Peek()))
	ui.Watch(func() T { return read(w.conf.Get()) }, func(v, _ T) { sig.Set(v) })
	ui.Watch(sig.Get, func(v, _ T) {
		if read(w.conf.Peek()) != v {
			w.editConf(func(c *config.UserConfig) { write(c, v) })
		}
	})
	return sig
}

func confToggle(w *Window, label string, read func(*config.UserConfig) bool, write func(*config.UserConfig, bool)) func() {
	return func() { ui.Switch(bindConf(w, read, write), "").Label(label) }
}

func confChoose[T comparable](w *Window, label string, read func(*config.UserConfig) T, write func(*config.UserConfig, T), choices func() []opt[T]) func() {
	return func() { chooseSig(bindConf(w, read, write), label, choices) }
}
