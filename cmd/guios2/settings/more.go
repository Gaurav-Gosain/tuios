package settings

import (
	"errors"
	"os"
	"slices"
	"strconv"
	"strings"

	s "github.com/Gaurav-Gosain/mygo/v2/style"
	"github.com/Gaurav-Gosain/mygo/v2/ui"

	"github.com/Gaurav-Gosain/tuios/cmd/guios/locales"
	"github.com/Gaurav-Gosain/tuios/cmd/guios2/dialog"
	"github.com/Gaurav-Gosain/tuios/cmd/guios2/theme"
	"github.com/Gaurav-Gosain/tuios/internal/config"
	"github.com/Gaurav-Gosain/tuios/internal/guios/adblock"
	"github.com/Gaurav-Gosain/tuios/internal/guios/cli"
	"github.com/Gaurav-Gosain/tuios/internal/guios/client"
	"github.com/Gaurav-Gosain/tuios/internal/guios/proto"
	"github.com/Gaurav-Gosain/tuios/internal/guios/settings"
	"github.com/Gaurav-Gosain/tuios/internal/guios/shell"
)

// Machine is a machine the tuios daemon links, as the machines page
// lists it.
type Machine struct {
	Name, Addr, Status string
}

// Skill is the tuios integration of a coding agent.
type Skill struct {
	Agent, Name, Dir, State string
}

var (
	codeWell   = s.Of(s.Padding(12, 16), s.Radius(8), s.Background(theme.Well), s.BorderWidth(1), s.BorderColor(theme.Line))
	codeText   = s.Of(s.Font(dialog.Mono), s.FontSize(12), s.LineHeight(1.55), s.TextColor(theme.Text2))
	fieldStyle = s.Of(s.Height(30), s.Padding(0, 10), s.Radius(8), s.FontSize(13), s.Background(theme.Fill), s.BorderWidth(1),
		s.BorderColor(theme.Line), s.TextColor(theme.Text), s.PlaceholderColor(theme.Text3), s.Focused(s.BorderColor(s.Palette.Accent)))
	formRow = s.Of(s.Direction(s.Horizontal), s.Gap(8), s.Align(s.Center), s.Padding(12, 16))
	errLine = s.Of(s.FontSize(12.5), s.TextColor(theme.Err), s.Padding(0, 16, 12, 16))
)

func code(text string) func() {
	return func() {
		ui.Column().Style(codeWell).Children(func() { ui.Text(text).Style(codeText).Selectable() })
	}
}

func field(value *ui.Signal[string], placeholder string, width float32, mono bool) *ui.TextInputElement {
	in := ui.TextInputBase(value).Placeholder(placeholder)
	in.Style(fieldStyle, s.Width(width)).FocusRing(false).Label(placeholder)
	if mono {
		in.Style(s.Font(dialog.Mono))
	}
	return in
}

func agents(w *Window) []group {
	skills := w.skills.Get()
	var rows []row
	missing := false
	for _, sk := range skills {
		if sk.Agent == "claude-code" && sk.State == "missing" {
			missing = true
		}
		state := map[string]string{"current": locales.SetSkillInstalled(), "outdated": locales.SetSkillOutdated(), "missing": locales.SetSkillMissing()}[sk.State]
		rows = append(rows, row{label: sk.Name, detail: state + " · " + proto.ShortDir(sk.Dir), words: sk.Agent, control: func() {
			if sk.State != "missing" {
				button(locales.CommonRemove(), func() { w.skill(cli.RemoveSkill, sk.Agent) })()
			}
			if sk.State != "current" {
				label := locales.CommonInstall()
				if sk.State == "outdated" {
					label = locales.CommonUpdate()
				}
				button(label, func() { w.skill(cli.InstallSkill, sk.Agent) })()
			}
		}})
	}
	detail := locales.SetApprovalsDetail()
	if missing {
		detail = locales.SetApprovalsNeedsIntegration()
	}
	out := []group{{title: locales.SetApprovals(), rows: []row{{label: locales.SetApprovalsRow(), detail: detail, words: "permission prompts",
		control: confToggle(w, locales.SetApprovalsRow(),
			func(c *config.UserConfig) bool { return c != nil && len(c.Agents.Approvals.Enabled) > 0 },
			func(c *config.UserConfig, on bool) {
				if !on {
					c.Agents.Approvals.Enabled = nil
				} else if !slices.Contains(c.Agents.Approvals.Enabled, "claude-code") {
					c.Agents.Approvals.Enabled = append(c.Agents.Approvals.Enabled, "claude-code")
				}
			})}}}}
	if len(rows) > 0 {
		out = append(out, group{title: locales.SetSkills(), detail: locales.SetSkillsDetail(), rows: rows})
	}
	out = append(out, group{title: locales.SetProgramStatus(), detail: locales.SetProgramStatusDetail(), words: "osc status",
		head: code("tuios status working --msg \"Deploying\" --progress 40\ntuios status blocked --kind permission --msg \"Approve the migration?\"\ntuios status done --msg \"Deployed\"")})
	return out
}

func (w *Window) skill(run func(string) error, agent string) {
	go func() {
		err := run(agent)
		if w.post != nil {
			w.post(func() {
				if err != nil {
					w.d.Notify(err.Error())
				}
				w.refreshSkills()
			})
		}
	}()
}

func (w *Window) refreshSkills() {
	read := w.d.Skills
	if read == nil {
		read = func() []Skill {
			var out []Skill
			for _, st := range cli.SkillStates() {
				out = append(out, Skill{Agent: st.Agent, Name: st.Name, Dir: st.Dir, State: st.State})
			}
			return out
		}
	}
	post := w.post
	go func() {
		sk := read()
		if post != nil {
			post(func() {
				w.skills.Set(sk)
				w.lists.Set(w.lists.Peek() + 1)
			})
		}
	}()
}

func machines(w *Window) []group {
	list := w.machines.Get()
	var rows []row
	for _, m := range list {
		rows = append(rows, row{label: m.Name, detail: m.Addr + " · " + m.Status, words: m.Addr,
			control: button(locales.CommonRemove(), func() { w.askRemoveHost(m.Name) })})
	}
	if len(rows) == 0 {
		rows = []row{{label: locales.SetHostsNone(), detail: locales.SetHostsNoneDetail()}}
	}
	return []group{
		{title: locales.SetHosts(), detail: locales.SetHostsDetail(), words: "machines ssh", rows: rows},
		{title: locales.SetHostAdd(), detail: locales.SetHostAddDetail(), words: "machine ssh", head: w.addHost},
		{rows: []row{
			{label: locales.SetRemoteUpdates(), detail: locales.SetRemoteUpdatesDetail(), control: toggle(w, locales.SetRemoteUpdates(), func(s *settings.Settings) *bool { return &s.RemoteUpdates })},
			{label: locales.SetHostSettingsSplit(), detail: locales.SetHostSettingsSplitDetail()},
		}},
	}
}

func (w *Window) addHost() {
	addr, name, problem := ui.NewSignal(""), ui.NewSignal(""), ui.NewSignal("")
	busy := ui.NewSignal(false)
	add := func() {
		a, n := strings.TrimSpace(addr.Peek()), strings.TrimSpace(name.Peek())
		if a == "" {
			problem.Set(locales.SetHostNeedsAddress())
			return
		}
		if n == "" {
			n = HostName(a)
		}
		if slices.ContainsFunc(w.machines.Peek(), func(m Machine) bool { return m.Name == n }) {
			problem.Set(locales.SetHostNameTaken(n))
			return
		}
		busy.Set(true)
		problem.Set("")
		w.runCLI(func(err error) {
			busy.Set(false)
			if err != nil {
				problem.Set(err.Error())
				return
			}
			addr.Set("")
			name.Set("")
			w.d.Notify(locales.HostAdded(n))
		}, "hosts", "add", n, a)
	}
	ui.Column().Style(rowsCard).Children(func() {
		ui.Row().Style(formRow).Children(func() {
			field(addr, locales.SetHostAddressPlaceholder(), 220, true).OnSubmit(add)
			ui.Dynamic(func() {
				field(name, locales.SetHostNamePlaceholder(HostName(addr.Get())), 160, false).OnSubmit(add)
			})
			ui.Box().Style(s.Grow(1))
			dialog.PrimaryButton(locales.CommonAdd(), "", add).Disabled(busy.Get)
		})
		ui.Show(func() bool { return problem.Get() != "" }, func() { ui.Text(problem.Get).Style(errLine) })
	})
}

func (w *Window) askRemoveHost(name string) {
	w.asker.Ask(dialog.Ask{
		Icon: dialog.IconTrash, Title: "Remove the host " + name + "?", Detail: "Its sessions stay on that machine.",
		Action: locales.CommonRemove(), Destroy: true,
		Run: func() {
			w.runCLI(func(err error) {
				if err != nil {
					w.d.Notify(err.Error())
				}
			}, "hosts", "remove", name)
		},
	})
}

func (w *Window) runCLI(done func(error), args ...string) {
	run := w.d.Run
	if run == nil {
		run = func(args ...string) error {
			out, err := cli.Output(args...)
			if err != nil {
				if msg := strings.TrimSpace(string(out)); msg != "" {
					return errors.New(msg)
				}
			}
			return err
		}
	}
	go func() {
		err := run(args...)
		if w.post != nil {
			w.post(func() {
				done(err)
				w.refreshMachines()
			})
		}
	}()
}

func (w *Window) refreshMachines() {
	read := w.d.Machines
	if read == nil {
		read = func() []Machine {
			c, err := client.Connect(true)
			if err != nil {
				return nil
			}
			defer c.Close()
			reps, _, err := c.Hosts()
			if err != nil {
				return nil
			}
			var out []Machine
			for _, r := range reps {
				out = append(out, Machine{Name: r.Host, Addr: r.Addr, Status: r.Status})
			}
			return out
		}
	}
	post := w.post
	go func() {
		m := read()
		if post != nil {
			post(func() {
				w.machines.Set(m)
				w.lists.Set(w.lists.Peek() + 1)
			})
		}
	}()
}

// HostName is the name a host takes from its address: me@devbox.lan
// is devbox.
func HostName(addr string) string {
	addr = strings.TrimSpace(addr)
	if i := strings.Index(addr, "://"); i >= 0 {
		addr = addr[i+3:]
	}
	if i := strings.LastIndex(addr, "@"); i >= 0 {
		addr = addr[i+1:]
	}
	addr, _, _ = strings.Cut(addr, ":")
	addr, _, _ = strings.Cut(addr, "/")
	addr, _, _ = strings.Cut(addr, ".")
	var b strings.Builder
	for _, r := range strings.ToLower(addr) {
		if r >= 'a' && r <= 'z' || r >= '0' && r <= '9' || r == '-' {
			b.WriteRune(r)
		}
	}
	if b.Len() == 0 {
		return "devbox"
	}
	return b.String()
}

func shellPage(w *Window) []group {
	login := os.Getenv("SHELL")
	if login == "" {
		login = shell.Login()
	}
	return []group{
		{title: locales.SetShellGroup(), detail: locales.SetShellGroupDetail(), rows: []row{
			{label: locales.SetShell(), detail: locales.SetShellDetail(proto.ShortDir(login)), words: "login zsh bash fish", control: func() { w.shellField(login) }},
			{label: locales.SetScrollback(), detail: locales.SetScrollbackDetail(), words: "history", control: choose(w, locales.SetScrollback(), func(s *settings.Settings) *int { return &s.Scrollback }, w.scrollbacks)},
		}},
		{title: locales.SetEnvironment(), detail: locales.SetEnvironmentDetail(), words: "env variables", head: w.envList},
	}
}

func (w *Window) shellField(login string) {
	cur := bindConf(w, func(c *config.UserConfig) string {
		if c == nil {
			return ""
		}
		return c.Appearance.PreferredShell
	}, func(c *config.UserConfig, v string) { c.Appearance.PreferredShell = v })
	draft := ui.NewSignal(cur.Peek())
	commit := func() {
		if v := strings.TrimSpace(draft.Peek()); v != cur.Peek() {
			cur.Set(v)
		}
	}
	in := field(draft, proto.ShortDir(login), 220, true).OnSubmit(commit)
	in.OnFocus(func(on bool) {
		if !on {
			commit()
		}
	})
}

func (w *Window) scrollbacks() []opt[int] {
	sizes := []int{0, 1, 4, 16, 64}
	if cur := w.d.Settings.Peek().Scrollback; !slices.Contains(sizes, cur) {
		sizes = append(sizes, cur)
		slices.Sort(sizes)
	}
	var out []opt[int]
	for _, mb := range sizes {
		label := strconv.Itoa(mb) + " MB"
		if mb == 0 {
			label = locales.CommonNone()
		}
		out = append(out, opt[int]{mb, label})
	}
	return out
}

func (w *Window) envList() {
	draft := ui.NewSignal("")
	add := func() {
		kv := strings.TrimSpace(draft.Peek())
		if !strings.Contains(kv, "=") || strings.HasPrefix(kv, "=") {
			return
		}
		w.update(func(s *settings.Settings) { s.Env = append(slices.Clone(s.Env), kv) })
		draft.Set("")
	}
	ui.Column().Style(rowsCard).Children(func() {
		ui.For(func() []string { return w.d.Settings.Get().Env }, func(kv string) string { return kv }, func(kv string) {
			k, v, _ := strings.Cut(kv, "=")
			ui.Row().Style(rowBox).Children(func() {
				ui.Text(k).Style(s.Font(dialog.Mono), s.FontSize(12.5), s.FontWeight(s.Semibold), s.NoShrink(true))
				ui.Text(v).Style(rowMono, s.Grow(1), s.MinWidth(0))
				button(locales.CommonRemove(), func() {
					w.update(func(s *settings.Settings) {
						if i := slices.Index(s.Env, kv); i >= 0 {
							s.Env = slices.Delete(slices.Clone(s.Env), i, i+1)
						}
					})
				})()
			})
			ui.Box().Style(rowDivider)
		})
		ui.Row().Style(formRow).Children(func() {
			field(draft, "NAME=value", 320, true).OnSubmit(add)
			ui.Box().Style(s.Grow(1))
			dialog.SecondaryButton(locales.CommonAdd(), "", add)
		})
	})
}

func browser(w *Window) []group {
	rows := []row{{label: locales.SetBlockAds(), detail: locales.SetBlockAdsDetail(), words: "ads trackers filter",
		control: toggle(w, locales.SetBlockAds(), func(s *settings.Settings) *bool { return &s.BlockAds })}}
	cur := w.d.Settings.Get()
	if cur.BlockAds {
		sources := slices.Clone(adblock.Catalog)
		for _, id := range cur.AdLists {
			if src, ok := adblock.Find(id); ok && !slices.ContainsFunc(sources, func(c adblock.Source) bool { return c.ID == id }) {
				sources = append(sources, src)
			}
		}
		for _, src := range sources {
			rows = append(rows, row{label: src.Name, detail: adListDetail(src), words: "filter list", control: func() { w.adListSwitch(src.ID, src.Name) }})
		}
	}
	note := ""
	if cur.BlockAds {
		note = locales.SetAdListsNote()
	}
	return []group{{title: locales.SetAdBlocking(), detail: note, rows: rows}}
}

func (w *Window) adListSwitch(id, name string) {
	on := ui.NewSignal(slices.Contains(w.d.Settings.Peek().AdLists, id))
	ui.Watch(func() bool { return slices.Contains(w.d.Settings.Get().AdLists, id) }, func(v, _ bool) { on.Set(v) })
	ui.Watch(on.Get, func(v, _ bool) {
		if slices.Contains(w.d.Settings.Peek().AdLists, id) == v {
			return
		}
		w.update(func(s *settings.Settings) {
			lists := slices.DeleteFunc(slices.Clone(s.AdLists), func(x string) bool { return x == id })
			if v {
				lists = append(lists, id)
			}
			s.AdLists = append([]string{}, lists...)
		})
	})
	ui.Switch(on, "").Label(name)
}

func adListDetail(src adblock.Source) string {
	switch src.ID {
	case "easylist":
		return locales.SetAdListEasylist()
	case "easyprivacy":
		return locales.SetAdListEasyprivacy()
	case "peter-lowe":
		return locales.SetAdListPeterLowe()
	case "easylist-china":
		return locales.SetAdListEasylistChina()
	case "fanboy-cookie":
		return locales.SetAdListFanboyCookie()
	case "fanboy-social":
		return locales.SetAdListFanboySocial()
	case "fanboy-annoyance":
		return locales.SetAdListFanboyAnnoyance()
	}
	return src.URL
}
