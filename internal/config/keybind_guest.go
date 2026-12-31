package config

import (
	"sort"
	"strings"
	"unicode/utf8"
)

// Evidence says how much weight a finding carries. tuios sits between the
// keyboard and someone else's program, and the three tiers are the three
// genuinely different things it can say about that program: what tuios itself
// does (it decided it), what this pane has asserted (it was told), and what a
// program of that name usually binds (nobody checked).
//
// The tier travels with every finding rather than being implied by the section
// it is printed under, because the whole point of the guest half of this
// analysis is that its weakest tier must never be read as its strongest.
type Evidence string

const (
	// EvidenceCertain is a fact about tuios's own routing, derived from the
	// registry and the dispatch order. If it is wrong, tuios has a bug.
	EvidenceCertain Evidence = "certain"
	// EvidenceObserved is a fact the pane asserted at the moment it was read:
	// the alternate screen is on, the kitty keyboard protocol was pushed with
	// these flags, this is the foreground process group's command name. True
	// when read, and possibly stale a second later.
	EvidenceObserved Evidence = "observed"
	// EvidenceReference is a curated list of what a program of that name binds
	// by default. It is not detection: the program is not asked, its config is
	// not read, and a user who rebound it is not accounted for. It is here
	// because a curated list of the six prefixes that actually collide is worth
	// more than silence, and it is labelled so it is never mistaken for the
	// tier above.
	EvidenceReference Evidence = "reference"
)

var hardcodedTerminalKeys = map[string]string{}

// Swallow is one key terminal mode takes before the pane's program can see it.
type Swallow struct {
	Key    string `json:"key"`
	Action string `json:"action"`
	Desc   string `json:"description"`
	// Origin says where the claim comes from: a config section, or "built-in"
	// for the keys the input path spells literally.
	Origin string `json:"origin"`
}

// TerminalModeSwallowed returns every key that does not reach the program
// running in the focused pane while the user is typing into it.
//
// This is the honest half of the guest question. tuios cannot know what the
// guest wants, but it knows exactly what it withholds, and that set is small
// enough to read: the leader, the terminal_mode table, the handful of
// navigation actions that survive into terminal mode on a reserved chord, and
// the literals above. Everything absent from this list is forwarded.
func (r *KeybindRegistry) TerminalModeSwallowed() []Swallow {
	kb := &r.config.Keybindings
	seen := map[string]bool{}
	var out []Swallow
	add := func(key, action, desc, origin string) {
		key = strings.TrimSpace(key)
		if key == "" || seen[lookupForm(key)] {
			return
		}
		seen[lookupForm(key)] = true
		out = append(out, Swallow{Key: key, Action: action, Desc: desc, Origin: origin})
	}

	leader := kb.LeaderKey
	if leader == "" {
		leader = DefaultLeaderKey
	}
	add(leader, "leader", "Start a prefix chord", "built-in")

	for _, name := range []string{SectionGlobal, SectionTerminalMode} {
		section := kb.section(name)
		actions := make([]string, 0, len(section))
		for action := range section {
			actions = append(actions, action)
		}
		sort.Strings(actions)
		for _, action := range actions {
			for _, key := range section[action] {
				add(key, action, describeAction(action), name)
			}
		}
	}

	for _, e := range r.config.keyedEntries() {
		if e.section == SectionGlobal && r.Action(TableGlobal, lookupForm(e.key)) == e.action {
			add(e.key, e.action, e.desc, e.report)
		}
	}

	for _, name := range []string{
		SectionWindowManagement, SectionWorkspaces, SectionLayout,
		SectionModeControl, SectionSystem, SectionNavigation,
		SectionRestoreMinimized,
	} {
		section := kb.section(name)
		actions := make([]string, 0, len(section))
		for action := range section {
			actions = append(actions, action)
		}
		sort.Strings(actions)
		for _, action := range actions {
			if !TerminalSafeAction(action) {
				continue
			}
			for _, key := range section[action] {
				if !reservedTerminalChord(key) {
					continue
				}
				add(key, action, describeAction(action), name)
			}
		}
	}

	for _, key := range sortedKeys(hardcodedTerminalKeys) {
		add(key, "", hardcodedTerminalKeys[key], "built-in")
	}

	for _, key := range kb.section(SectionModeControl)["hold_window_mode"] {
		add(key, "hold_window_mode", describeAction("hold_window_mode"), SectionModeControl)
	}

	return out
}

// TerminalSafeAction reports whether a window-mode action may also run from
// terminal mode, on a chord the shell would never want as literal input:
// moving between workspaces, sessions, hosts and agents. The input path and
// the keybind report both read it, so the report says exactly which keys the
// pane loses.
func TerminalSafeAction(action string) bool {
	return strings.HasPrefix(action, "switch_workspace_") ||
		strings.HasPrefix(action, "move_and_follow_") ||
		strings.HasPrefix(action, "send_to_workspace_") ||
		strings.HasPrefix(action, "switch_session_") ||
		action == "next_workspace" || action == "prev_workspace" ||
		action == "next_session" || action == "prev_session" ||
		action == "next_host" || action == "prev_host" ||
		action == "next_agent" || action == "prev_agent"
}

func reservedTerminalChord(key string) bool {
	lower := strings.ToLower(strings.TrimSpace(key))
	for _, mod := range []string{"alt+", "opt+", "option+", "ctrl+", "control+"} {
		if strings.Contains(lower, mod) {
			return true
		}
	}
	if utf8.RuneCountInString(key) == 1 {
		r, _ := utf8.DecodeRuneInString(key)
		if _, ok := MacOSOptionChord(r); ok {
			return true
		}
	}
	return false
}

// GuestProgram is one entry in the curated table: a program that runs inside a
// pane and the keys it claims by default.
type GuestProgram struct {
	// Name is what to call it on screen.
	Name string
	// Comms are the process names it appears under in the foreground process
	// group, used to raise an entry from reference to "this is what is running".
	Comms []string
	// Keys maps a key to what the program does with it. Deliberately short: the
	// entries earn their place by colliding with something tuios binds or by
	// being the program's prefix, not by being complete. A complete keymap for
	// vim would be a lie told at length.
	Keys map[string]string
	// Note is the one sentence a user needs about this program's claim.
	Note string
}

// GuestProgramByComm returns the curated entry whose process names include comm,
// and whether one was found. The comparison is on the base name lowercased, so
// /usr/bin/nvim and NVIM both land on the vim entry.
func GuestProgramByComm(comm string) (GuestProgram, bool) {
	comm = strings.ToLower(strings.TrimSpace(comm))
	if i := strings.LastIndexByte(comm, '/'); i >= 0 {
		comm = comm[i+1:]
	}
	if comm == "" {
		return GuestProgram{}, false
	}
	for _, p := range GuestPrograms() {
		for _, c := range p.Comms {
			if strings.ToLower(c) == comm {
				return p, true
			}
		}
	}
	return GuestProgram{}, false
}

// GuestClash is one key tuios withholds that a curated program is known to want.
type GuestClash struct {
	Key string `json:"key"`
	// TuiosAction is what tuios does with the key instead.
	TuiosAction string `json:"tuios_action"`
	TuiosDesc   string `json:"tuios_description"`
	Program     string `json:"program"`
	// ProgramUse is what the program would have done with it.
	ProgramUse string `json:"program_use"`
	Note       string `json:"note"`
	// Evidence is EvidenceReference for every entry here, and it is carried
	// explicitly so a consumer never has to infer it from the field's name.
	Evidence Evidence `json:"evidence"`
	// Running is true when the pane that was inspected is actually running this
	// program, which lifts the finding from "some day" to "right now". The
	// clash itself stays reference-tier either way: knowing nvim is running is
	// observation, knowing nvim wants ctrl+w is not.
	Running bool `json:"running"`
}

// GuestClashes crosses the terminal-mode swallow set with the curated table.
//
// Only the swallow set is crossed, because a key tuios forwards costs the guest
// nothing no matter who else binds it. That is what keeps the output to the
// handful of rows that are actually about a program being broken.
//
// running is the foreground process name of the pane being inspected, or "" when
// it is not known; it only marks rows, it does not filter them.
func (r *KeybindRegistry) GuestClashes(running string) []GuestClash {
	live, _ := GuestProgramByComm(running)
	var out []GuestClash
	for _, s := range r.TerminalModeSwallowed() {
		key := lookupForm(s.Key)
		for _, p := range GuestPrograms() {
			use, wants := p.Keys[key]
			if !wants {
				continue
			}
			out = append(out, GuestClash{
				Key:         s.Key,
				TuiosAction: s.Action,
				TuiosDesc:   s.Desc,
				Program:     p.Name,
				ProgramUse:  use,
				Note:        p.Note,
				Evidence:    EvidenceReference,
				Running:     p.Name == live.Name,
			})
		}
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].Running != out[j].Running {
			return out[i].Running
		}
		return false
	})
	return out
}

func sortedKeys(m map[string]string) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}
