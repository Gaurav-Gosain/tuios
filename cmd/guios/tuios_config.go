package main

import (
	"log"
	"slices"

	"github.com/Gaurav-Gosain/tuios/internal/config"
	"github.com/Gaurav-Gosain/tuios/internal/guios/settings"
)

func tuiosHeld(dst *settings.Settings, src settings.Settings) {
	dst.KeepHistory, dst.ResumeAgents, dst.Shell = src.KeepHistory, src.ResumeAgents, src.Shell
	dst.Approvals, dst.ReplyRows = src.Approvals, src.ReplyRows
	dst.RailSections, dst.RailCustom, dst.RailPane = src.RailSections, src.RailCustom, src.RailPane
	dst.Dock = src.Dock
	dst.MultiFormat = src.MultiFormat
	dst.AltDrag = src.AltDrag
	dst.ShowKeys, dst.ShowKeyCount = src.ShowKeys, src.ShowKeyCount
	dst.SaverOn, dst.SaverIdle, dst.SaverEffect, dst.SaverBusy = src.SaverOn, src.SaverIdle, src.SaverEffect, src.SaverBusy
}

const approvalsHarness = "claude-code"

func loadTuiosSettings(s *settings.Settings) {
	cfg, err := config.LoadUserConfig()
	if err != nil || cfg == nil {
		return
	}
	tuiosFromConfig(s, cfg)
}

func tuiosFromConfig(s *settings.Settings, cfg *config.UserConfig) {
	s.KeepHistory = cfg.Daemon.PersistScrollback == nil || *cfg.Daemon.PersistScrollback
	switch cfg.Daemon.ResumeAgents {
	case "auto", "off":
		s.ResumeAgents = cfg.Daemon.ResumeAgents
	default:
		s.ResumeAgents = "ask"
	}
	s.Shell = cfg.Appearance.PreferredShell
	s.Approvals = len(cfg.Agents.Approvals.Enabled) > 0
	s.RailSections = cfg.Appearance.Sidebar.Sections
	s.RailCustom, s.RailPane = cfg.Appearance.Sidebar.Custom, cfg.Appearance.Sidebar.Pane
	s.ReplyRows = cfg.Agents.ReplyRowsOr(0)
	s.Dock = cfg.Dock
	s.HintsOpen = cfg.Hints.OpenEnabled()
	s.AltDrag = cfg.Appearance.AltDrag == nil || *cfg.Appearance.AltDrag
	s.MultiFormat = config.MultiCopyFormatPlain
	if slices.Contains(config.MultiCopyFormats, cfg.Appearance.Selection.MultiFormat) {
		s.MultiFormat = cfg.Appearance.Selection.MultiFormat
	}
	s.ShowKeys, s.ShowKeyCount = cfg.Debug.ShowKeyEvents, cfg.Debug.ShowKeyCount
	sv := cfg.Screensaver
	s.SaverOn, s.SaverIdle, s.SaverEffect, s.SaverBusy = sv.IsEnabled(), sv.IdleDelayMinutes(), sv.EffectName(), sv.RunsWhileBusy()
}

func (a *App) followTuiosConfig() {
	path, err := config.GetConfigPath()
	if err != nil {
		return
	}
	w, err := config.NewWatcherWithOptions(path, func(cfg *config.UserConfig, err error) {
		if err != nil || cfg == nil {
			return
		}
		a.update(func() {
			var s settings.Settings
			tuiosFromConfig(&s, cfg)
			tuiosHeld(&a.set, s)
			tuiosHeld(&a.applied, s)
			if a.win != nil {
				a.win.Invalidate()
			}
		})
	}, config.WatcherOptions{})
	if err != nil {
		log.Printf("Warning: guios cannot follow config.toml, its tuios settings change at the next start: %v", err)
		return
	}
	a.cfgWatch = w
}

func saveTuiosSettings(old, s settings.Settings) error {
	if old.KeepHistory == s.KeepHistory && old.ResumeAgents == s.ResumeAgents && old.Shell == s.Shell && old.Approvals == s.Approvals &&
		old.MultiFormat == s.MultiFormat && !keycastChanged(old, s) && !saverChanged(old, s) {
		return nil
	}
	cfg, err := config.LoadUserConfig()
	if err != nil {
		return err
	}
	if old.KeepHistory != s.KeepHistory {
		keep := s.KeepHistory
		cfg.Daemon.PersistScrollback = &keep
	}
	if old.ResumeAgents != s.ResumeAgents {
		cfg.Daemon.ResumeAgents = s.ResumeAgents
	}
	if old.Shell != s.Shell {
		cfg.Appearance.PreferredShell = s.Shell
	}
	if old.Approvals != s.Approvals {
		if s.Approvals {
			if !slices.Contains(cfg.Agents.Approvals.Enabled, approvalsHarness) {
				cfg.Agents.Approvals.Enabled = append(cfg.Agents.Approvals.Enabled, approvalsHarness)
			}
		} else {
			cfg.Agents.Approvals.Enabled = nil
		}
	}
	if old.MultiFormat != s.MultiFormat {
		cfg.Appearance.Selection.MultiFormat = s.MultiFormat
	}
	if keycastChanged(old, s) {
		cfg.Debug.ShowKeyEvents, cfg.Debug.ShowKeyCount = s.ShowKeys, s.ShowKeyCount
	}
	if saverChanged(old, s) {
		on, busy := s.SaverOn, s.SaverBusy
		cfg.Screensaver = config.ScreensaverConfig{Enabled: &on, IdleMinutes: s.SaverIdle, Effect: s.SaverEffect, WhileBusy: &busy}
	}
	_, err = config.SaveUserConfig(cfg)
	return err
}

func keycastChanged(old, s settings.Settings) bool {
	return old.ShowKeys != s.ShowKeys || old.ShowKeyCount != s.ShowKeyCount
}

func saverChanged(old, s settings.Settings) bool {
	return old.SaverOn != s.SaverOn || old.SaverIdle != s.SaverIdle || old.SaverEffect != s.SaverEffect || old.SaverBusy != s.SaverBusy
}

func (a *App) replyRows(def int) int {
	if a.set.ReplyRows > 0 {
		return a.set.ReplyRows
	}
	return def
}
