package session

import (
	"slices"
	"sync"

	"tuios.dev/harness"
)

var (
	savedHarnessesOnce sync.Once
	savedHarnessesVal  *harness.Registry
)

func savedHarnesses() *harness.Registry {
	savedHarnessesOnce.Do(func() {

		reg, _ := harness.Load()
		savedHarnessesVal = reg
		return
	})
	return savedHarnessesVal
}

func optionNames(groups ...[]string) []string {
	var out []string
	for _, group := range groups {
		for _, tok := range group {
			if name := harness.OptionName(tok); name != "" && !slices.Contains(out, name) {
				out = append(out, name)
			}
		}
	}
	return out
}

func cleanLaunch(l *AgentLaunch) *AgentLaunch {
	if l == nil {
		return nil
	}
	next := *l
	var omitted []string
	if m := savedHarnesses().Lookup(l.Harness); m != nil {
		at := min(max(l.ServerAt, 0), len(l.Options))
		before, left := m.LaunchOptions(l.Options[:at])
		next.Options, omitted = m.LaunchOptions(l.Options[at:])
		next.Options, omitted = slices.Concat(before, next.Options), append(left, omitted...)
		next.ServerAt = len(before)
	} else {
		next.Options = nil
	}
	next.Left = optionNames(l.Left, omitted)
	if slices.Equal(l.Left, next.Left) && slices.Equal(l.Options, next.Options) {
		return l
	}
	return &next
}

func cleanFlags(hid string, flags, left []string) ([]string, []string, bool) {
	var kept, omitted []string
	if m := savedHarnesses().Lookup(hid); m != nil {
		kept, omitted = m.Resume.ShellOptions(flags)
	}
	names := optionNames(left, omitted)
	return kept, names, !slices.Equal(flags, kept) || !slices.Equal(names, left)
}

func cleanResumeState(st *SessionState) bool {
	changed := false
	for i := range st.Windows {
		w := &st.Windows[i]
		if l := cleanLaunch(w.AgentLaunch); l != w.AgentLaunch {
			w.AgentLaunch = l
			changed = true
		}
		if k := w.AgentFlags; k != nil {
			if flags, left, dirty := cleanFlags(k.Harness, k.Flags, k.Left); dirty {
				next := *k
				next.Flags, next.Left = flags, left
				w.AgentFlags = &next
				changed = true
			}
		}
	}
	return changed
}

func (c *Conversation) cleanOptions() bool {
	flags, left, dirty := cleanFlags(c.Harness, c.Flags, c.Left)
	l := cleanLaunch(c.Launch)
	changed := dirty || l != c.Launch
	c.Flags, c.Left, c.Launch = flags, left, l
	return changed
}
