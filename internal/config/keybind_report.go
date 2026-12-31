package config

import (
	"sort"
	"strings"

	"github.com/Gaurav-Gosain/tuios/internal/plural"
)

// PaneFacts is what the caller observed about the pane the report is about.
// Every field is optional; a zero PaneFacts produces a report with no
// observed-tier findings rather than a report with wrong ones.
type PaneFacts struct {
	// Command is the foreground process group's command name, or "" when it
	// could not be read (no pane, not Linux, the process went away).
	Command string `json:"command,omitempty"`
	// AltScreen is whether the pane's program is on the alternate screen, which
	// is the closest thing to "a full-screen program is running" that a
	// terminal emulator can observe.
	AltScreen bool `json:"alt_screen"`
	// GuestKittyFlags are the kitty keyboard protocol flags the pane's program
	// pushed. Non-zero means the program explicitly asked to be sent keys in a
	// disambiguated form, which is the strongest statement a guest ever makes
	// about what it wants from the keyboard.
	GuestKittyFlags int `json:"guest_kitty_flags"`
	// HostDisambiguates is whether the host terminal granted tuios key
	// disambiguation. It decides whether the ambiguous pairs are separable
	// here.
	HostDisambiguates bool `json:"host_disambiguates"`
	// HasForeground is whether anything beyond the pane's shell is running.
	HasForeground bool `json:"has_foreground_process"`
}

// Observation is one thing the report can state about the pane as fact.
type Observation struct {
	What     string   `json:"what"`
	Detail   string   `json:"detail"`
	Evidence Evidence `json:"evidence"`
}

// Observations turns the pane facts into sentences, each carrying the tier it
// was arrived at. Only facts that were actually available produce a line: an
// absent signal is left out rather than reported as a negative, because "no
// program detected" and "detection is not available on this platform" are
// different things and only one of them is true here.
func (f PaneFacts) Observations() []Observation {
	var out []Observation
	if f.Command != "" {
		detail := f.Command + " is the foreground process in this pane"
		if p, ok := GuestProgramByComm(f.Command); ok {
			detail += ". The program list has an entry for " + p.Name
		}
		out = append(out, Observation{What: "Running", Detail: detail, Evidence: EvidenceObserved})
	} else if f.HasForeground {
		out = append(out, Observation{
			What:     "Running",
			Detail:   "something beyond the shell is running, but its name could not be read",
			Evidence: EvidenceObserved,
		})
	}
	if f.AltScreen {
		out = append(out, Observation{
			What:     "Alt screen",
			Detail:   "a full-screen program is drawing in this pane. It probably wants most of the keyboard",
			Evidence: EvidenceObserved,
		})
	}
	if f.GuestKittyFlags != 0 {
		out = append(out, Observation{
			What:     "Guest keyboard",
			Detail:   "the program in this pane uses the kitty keyboard protocol. It asked for keys tuios must not take",
			Evidence: EvidenceObserved,
		})
	}
	if f.HostDisambiguates {
		out = append(out, Observation{
			What:     "Host keyboard",
			Detail:   "this terminal reports disambiguated keys, so Ctrl+I, Ctrl+M and Ctrl+[ are separable from Tab, Enter and Esc",
			Evidence: EvidenceObserved,
		})
	} else {
		out = append(out, Observation{
			What:     "Host keyboard",
			Detail:   "this terminal does not separate these keys. Ctrl+I is Tab, Ctrl+M is Enter and Ctrl+[ is Esc",
			Evidence: EvidenceObserved,
		})
	}
	return out
}

// Collision is two tuios actions competing for one key inside one scope. It is
// the certain tier: it is decided entirely by tuios's own lookup order, so it
// is not a guess about anything.
type Collision struct {
	Scope     string `json:"scope"`
	ScopeName string `json:"scope_name"`
	Key       string `json:"key"`
	Press     string `json:"press"`
	// Winner is the action the key actually runs.
	Winner     string `json:"winner"`
	WinnerDesc string `json:"winner_description"`
	// Losers are the actions bound to the same key that never run.
	Losers []CollisionLoser `json:"losers"`
	// CrossSection is true when the competing actions came from different
	// tables in config.toml. Those are the ones worth flagging loudest: the two
	// bindings look unrelated in the file, and nothing in the TOML hints that
	// one of them is dead.
	CrossSection bool     `json:"cross_section"`
	Evidence     Evidence `json:"evidence"`
	// WinnerSource is where the winning binding is set.
	WinnerSource KeySource `json:"winner_source"`
}

// CollisionLoser is one action that lost a key.
type CollisionLoser struct {
	Action  string `json:"action"`
	Desc    string `json:"description"`
	Section string `json:"section"`
	// Source is where this binding is set.
	Source KeySource `json:"source"`
}

// Collisions returns every key claimed more than once inside a single scope.
func (r *KeybindRegistry) Collisions() []Collision {
	return r.collisionsFrom(r.Bindings())
}

func (r *KeybindRegistry) collisionsFrom(bindings []Binding) []Collision {
	scopeNames := map[string]Scope{}
	for _, s := range ScopesFor(&r.config.Keybindings) {
		scopeNames[s.ID] = s
	}

	type group struct {
		winner       Binding
		losers       []Binding
		firstSection string
		crossSection bool
	}
	groups := make(map[string]*group, len(bindings))
	var order []string

	for _, b := range bindings {
		if b.Unbound {
			continue
		}
		id := b.Scope + "\x00" + lookupForm(b.Key)
		g := groups[id]
		if g == nil {
			g = &group{firstSection: b.Section}
			groups[id] = g
			order = append(order, id)
		} else if b.Section != g.firstSection {
			g.crossSection = true
		}
		if b.Shadowed {
			g.losers = append(g.losers, b)
		} else {
			g.winner = b
		}
	}

	var out []Collision
	for _, id := range order {
		g := groups[id]
		if len(g.losers) == 0 {
			continue
		}
		if g.winner.Action == "" {
			l := g.losers[0]
			g.winner = Binding{Scope: l.Scope, Key: l.Key, Press: l.Press, Action: l.ShadowedBy,
				Desc: describeAction(l.ShadowedBy), Section: SectionGlobal}
			if SectionGlobal != g.firstSection {
				g.crossSection = true
			}
		}
		scope := scopeNames[g.winner.Scope]
		c := Collision{
			Scope:        g.winner.Scope,
			ScopeName:    scope.Name,
			Key:          g.winner.Key,
			Press:        g.winner.Press,
			Winner:       g.winner.Action,
			WinnerDesc:   g.winner.Desc,
			CrossSection: g.crossSection,
			Evidence:     EvidenceCertain,
			WinnerSource: r.config.BindingSource(g.winner.Section, g.winner.Action),
		}
		for _, l := range g.losers {
			c.Losers = append(c.Losers, CollisionLoser{Action: l.Action, Desc: l.Desc, Section: l.Section,
				Source: r.config.BindingSource(l.Section, l.Action)})
		}
		out = append(out, c)
	}

	sort.SliceStable(out, func(i, j int) bool {
		if out[i].CrossSection != out[j].CrossSection {
			return out[i].CrossSection
		}
		return false
	})
	return out
}

// LeaderClash is a key in global, window or terminal mode that runs an
// action and is also the leader, which starts the prefix chord. The two
// bindings are in different places, so the collisions do not show it.
type LeaderClash struct {
	ScopeName string    `json:"scope_name"`
	Press     string    `json:"press"`
	Action    string    `json:"action"`
	Section   string    `json:"section"`
	Source    KeySource `json:"source"`
	// LeaderSource is where the leader is set.
	LeaderSource KeySource `json:"leader_source"`
}

// LeaderClashes returns every binding the leader key also claims.
func (r *KeybindRegistry) LeaderClashes() []LeaderClash {
	return r.leaderClashesFrom(r.Bindings())
}

func (r *KeybindRegistry) leaderClashesFrom(bindings []Binding) []LeaderClash {
	leader := r.config.Keybindings.LeaderKey
	if leader == "" {
		leader = DefaultLeaderKey
	}
	leaderForm := lookupForm(leader)
	var out []LeaderClash
	for _, b := range bindings {
		if b.Unbound || (b.Shadowed && b.ShadowedBy != LeaderAction) || lookupForm(b.Press) != leaderForm ||
			b.Scope != ScopeGlobal && b.Scope != ScopeWindowMode && b.Scope != ScopeTerminalMode {
			continue
		}
		name := b.Scope
		for _, s := range Scopes(leader) {
			if s.ID == b.Scope {
				name = s.Name
			}
		}
		out = append(out, LeaderClash{ScopeName: name, Press: b.Press, Action: b.Action, Section: b.Section,
			Source: r.config.BindingSource(b.Section, b.Action), LeaderSource: r.config.BindingSource("keybindings", "leader_key")})
	}
	return out
}

// KeyFate is what tuios does with one key, everywhere it could do something.
// It is what the recorder answers with, and it is deliberately the whole
// picture rather than the first match: a key can be a window-mode action and a
// prefix action and be swallowed in terminal mode all at once, and knowing only
// one of those is how a user ends up rebinding the wrong one.
type KeyFate struct {
	Key string `json:"key"`
	// ReadAs is the spelling tuios matches the key in, when it differs from
	// Key by more than case: opt+f12 is read as alt+f12.
	ReadAs string `json:"read_as,omitempty"`
	// Acts is every scope the key does something in.
	Acts []Binding `json:"acts"`
	// SwallowedInTerminal is set when the key does not reach the pane's program
	// while typing, with the reason.
	SwallowedInTerminal bool   `json:"swallowed_in_terminal"`
	SwallowReason       string `json:"swallow_reason,omitempty"`
	// Ambiguity is the terminal-level pair the key belongs to, if any.
	Ambiguity string `json:"ambiguity,omitempty"`
	// GuestWants is every curated program that binds this key.
	GuestWants []GuestClash `json:"guest_wants,omitempty"`
	// USLayoutActs is every scope where the key runs a binding written for
	// another key, because the two are one key on a US layout: alt+& runs a
	// binding on alt+shift+7. That happens when the terminal does not report
	// the layout, and never with keybindings.keyboard_layout = "other". A
	// scope where the key has a binding of its own is not listed, since that
	// binding wins.
	USLayoutActs []Binding `json:"us_layout_acts,omitempty"`
	// Free is true when nothing in tuios claims the key in any scope.
	Free bool `json:"free"`
}

// Fate returns everything tuios knows about one key.
func (r *KeybindRegistry) Fate(key string, facts PaneFacts) KeyFate {
	want := lookupForm(key)
	fate := KeyFate{Key: key, ReadAs: readAs(key)}

	for _, b := range r.Bindings() {
		if !b.Unbound && lookupForm(b.Key) == want {
			fate.Acts = append(fate.Acts, b)
		}
	}

	if r.config.Keybindings.KeyboardLayout != KeyboardLayoutOther {
		aliases := map[string]bool{}
		for _, a := range r.normalizer.USAliasKeys(key) {
			aliases[lookupForm(a)] = true
		}
		own := map[string]bool{}
		for _, a := range fate.Acts {
			own[a.Scope] = true
		}
		for _, b := range r.Bindings() {
			if !b.Unbound && !b.Shadowed && !own[b.Scope] && aliases[lookupForm(b.Key)] {
				fate.USLayoutActs = append(fate.USLayoutActs, b)
			}
		}
	}

	for _, s := range r.TerminalModeSwallowed() {
		if lookupForm(s.Key) != want {
			continue
		}
		fate.SwallowedInTerminal = true
		fate.SwallowReason = s.Desc
		if s.Origin == "built-in" {
			fate.SwallowReason += " (built in, not configurable)"
		}
		break
	}

	if !fate.SwallowedInTerminal && reservedTerminalChord(key) {
		for _, a := range fate.USLayoutActs {
			if a.Scope == ScopeWindowMode && TerminalSafeAction(a.Action) {
				fate.SwallowedInTerminal = true
				fate.SwallowReason = a.Desc + " (on a US layout)"
				break
			}
		}
	}

	fate.Ambiguity = AmbiguityVerdict(want, facts.HostDisambiguates)

	if fate.SwallowedInTerminal {
		live, _ := GuestProgramByComm(facts.Command)
		for _, p := range GuestPrograms() {
			use, wants := p.Keys[want]
			if !wants {
				continue
			}
			fate.GuestWants = append(fate.GuestWants, GuestClash{
				Key:         key,
				TuiosAction: fate.SwallowReason,
				Program:     p.Name,
				ProgramUse:  use,
				Note:        p.Note,
				Evidence:    EvidenceReference,
				Running:     p.Name == live.Name,
			})
		}
		sort.SliceStable(fate.GuestWants, func(i, j int) bool {
			if fate.GuestWants[i].Running != fate.GuestWants[j].Running {
				return fate.GuestWants[i].Running
			}
			return false
		})
	}

	fate.Free = len(fate.Acts) == 0 && len(fate.USLayoutActs) == 0 && !fate.SwallowedInTerminal
	return fate
}

// KeybindReport is the whole analysis as data. The overlay and `tuios keybinds
// doctor --json` render the same value, so what an agent reads and what a human
// sees cannot drift apart.
type KeybindReport struct {
	Leader string `json:"leader"`
	// LeaderReadAs is the spelling tuios matches the leader in, when it
	// differs from Leader by more than case.
	LeaderReadAs string `json:"leader_read_as,omitempty"`
	// KeyProblems are the keys in config.toml that tuios cannot read.
	KeyProblems []KeyProblem `json:"key_problems"`
	// OptionKeys are the opt+ and option+ keys tuios reads as alt+ off
	// macOS. They are information, not problems: a config.toml shared with a
	// Mac works as it is.
	OptionKeys []KeyReadAs `json:"option_keys_read_as_alt,omitempty"`
	// CommandProblems are the [[keybindings.command]] entries tuios ignores
	// or warns about, in the validator's words.
	CommandProblems []CommandProblem `json:"command_problems"`
	// CopyModeProblems are the [keybindings.copy_mode] keys that a copy pipe
	// entry or one of copy mode's own keys also uses.
	CopyModeProblems []CopyModeProblem `json:"copy_mode_problems"`
	// ReviewProblems are the [keybindings.review] keys that the review
	// overlay also reads itself.
	ReviewProblems []ReviewProblem `json:"review_problems"`
	// EvidenceNote is the report explaining its own tiers. It ships inside the
	// payload because a consumer that only ever sees the JSON has nowhere else
	// to learn that one third of it is a curated list.
	EvidenceNote map[Evidence]string `json:"evidence_note"`
	Pane         PaneFacts           `json:"pane"`
	Observations []Observation       `json:"observations"`
	Bindings     []Binding           `json:"bindings"`
	Collisions   []Collision         `json:"collisions"`
	// LeaderClashes are the keys that run an action and are the leader too.
	LeaderClashes []LeaderClash `json:"leader_clashes"`
	// Reserved are the bindings on keys the system takes before tuios.
	Reserved []ReservedBinding `json:"os_reserved,omitempty"`
	// GUISteals are the [keybindings.gui] keys the program in the pane
	// loses.
	GUISteals    []GUISteal         `json:"gui_steals,omitempty"`
	Swallowed    []Swallow          `json:"terminal_mode_swallowed"`
	GuestClashes []GuestClash       `json:"guest_clashes"`
	Ambiguous    []AmbiguousBinding `json:"ambiguous_bindings"`
	// Yielded are new default bindings tuios left off because the key was
	// already bound to another action in the same table.
	Yielded []YieldedDefault `json:"yielded_defaults,omitempty"`
	// Retired are the user's bindings dropped on load: to an action tuios no
	// longer has, or a key another action took as its default.
	Retired []RetiredKeybind `json:"retired,omitempty"`
}

// AmbiguousBinding is a binding whose key is half of a pair the terminal cannot
// always tell apart.
type AmbiguousBinding struct {
	Scope    string   `json:"scope"`
	Action   string   `json:"action"`
	Key      string   `json:"key"`
	Partners []string `json:"partners"`
	Verdict  string   `json:"verdict"`
	Evidence Evidence `json:"evidence"`
}

// Report builds the whole analysis for the given pane.
func (r *KeybindRegistry) Report(facts PaneFacts) KeybindReport {
	leader := r.config.Keybindings.LeaderKey
	if leader == "" {
		leader = DefaultLeaderKey
	}
	rep := KeybindReport{
		Leader: leader,
		EvidenceNote: map[Evidence]string{
			EvidenceCertain:   "Derived from tuios's own keybind registry and dispatch order. If this is wrong, tuios has a bug.",
			EvidenceObserved:  "Read from the pane when this report was built. True then, and possibly stale now.",
			EvidenceReference: "A fixed list of what these programs bind by default. Nothing was detected. If you rebound the program, this entry is wrong for you.",
		},
		Pane:          facts,
		Yielded:       r.config.YieldedDefaults,
		Retired:       r.config.RetiredKeybinds,
		Observations:  facts.Observations(),
		Bindings:      r.Bindings(),
		Collisions:    r.Collisions(),
		LeaderClashes: r.LeaderClashes(),
		Reserved:      r.Reserved(),
		GUISteals:     r.GUISteals(),
		Swallowed:     r.TerminalModeSwallowed(),
		GuestClashes:  r.GuestClashes(facts.Command),
		LeaderReadAs:  readAs(leader),
		KeyProblems:   r.KeyProblems(),
		OptionKeys:    r.OptionKeys(),

		CommandProblems:  r.config.Keybindings.CommandProblems(),
		CopyModeProblems: r.config.Keybindings.CopyModeProblems(),
		ReviewProblems:   r.config.Keybindings.ReviewProblems(),
	}

	seen := map[string]bool{}
	for _, b := range rep.Bindings {
		if !AmbiguitySurprises(b.Key) {
			continue
		}
		partners := AmbiguityPartners(b.Key)
		if len(partners) == 0 {
			continue
		}
		id := b.Scope + "\x00" + lookupForm(b.Key)
		if seen[id] {
			continue
		}
		seen[id] = true
		rep.Ambiguous = append(rep.Ambiguous, AmbiguousBinding{
			Scope:    b.Scope,
			Action:   b.Action,
			Key:      b.Key,
			Partners: partners,
			Verdict:  AmbiguityVerdict(b.Key, facts.HostDisambiguates),
			Evidence: EvidenceCertain,
		})
	}
	return rep
}

// Summary is the one line a report leads with.
func (rep KeybindReport) Summary() string {
	var parts []string
	if n := len(rep.KeyProblems); n > 0 {
		parts = append(parts, plural.CountAs(n, "key tuios cannot read", "keys tuios cannot read"))
	}
	ignored := 0
	for _, p := range rep.CommandProblems {
		if p.Ignored {
			ignored++
		}
	}
	if ignored > 0 {
		parts = append(parts, plural.CountAs(ignored, "command entry tuios ignores", "command entries tuios ignores"))
	}
	if n := len(rep.CopyModeProblems); n > 0 {
		parts = append(parts, plural.CountAs(n, "copy mode key used twice", "copy mode keys used twice"))
	}
	if n := len(rep.ReviewProblems); n > 0 {
		parts = append(parts, plural.CountAs(n, "review key used twice", "review keys used twice"))
	}
	if n := len(rep.Collisions); n > 0 {
		parts = append(parts, plural.CountAs(n, "key claimed twice", "keys claimed twice"))
	}
	if n := len(rep.LeaderClashes); n > 0 {
		parts = append(parts, plural.CountAs(n, "key that is also the leader", "keys that are also the leader"))
	}
	if n := len(rep.Reserved); n > 0 {
		parts = append(parts, plural.CountAs(n, "key the system keeps", "keys the system keeps"))
	}
	if n := len(rep.GUISteals); n > 0 {
		parts = append(parts, plural.CountAs(n, "GUI key the pane loses", "GUI keys the pane loses"))
	}
	if n := len(rep.GuestClashes); n > 0 {
		parts = append(parts, plural.CountAs(n, "key a guest wants", "keys a guest wants"))
	}
	if n := len(rep.Ambiguous); n > 0 {
		parts = append(parts, plural.CountAs(n, "ambiguous key", "ambiguous keys"))
	}
	if len(parts) == 0 {
		return "No conflicts found"
	}
	return strings.Join(parts, ", ")
}

func readAs(key string) string {
	trimmed := strings.TrimSpace(key)
	if ok, _ := (&KeyNormalizer{isMacOS: macOSHost}).ValidateKey(trimmed); !ok {
		return ""
	}
	canonical := CanonicalKey(trimmed)
	if canonical == trimmed || canonical == strings.ToLower(trimmed) {
		return ""
	}
	return canonical
}

// KeyProblem is one key in config.toml that tuios cannot read, so it never
// matches a key press.
type KeyProblem struct {
	// Section is the config table, or "keybindings" for the leader.
	Section string `json:"section"`
	// Action is the action the key is bound to, or "leader_key".
	Action string `json:"action"`
	Key    string `json:"key"`
	// Problem is what is wrong, in the validator's words.
	Problem string `json:"problem"`
	// File is the config file that sets the key.
	File string `json:"file"`
	// Outcome says what tuios does instead: the action uses its default
	// key, the leader is the default leader, or no key press matches.
	Outcome  string   `json:"outcome"`
	Evidence Evidence `json:"evidence"`
}

// KeyReadAs is one key that tuios reads in another spelling.
type KeyReadAs struct {
	// Section is the config table, or "keybindings" for the leader.
	Section string `json:"section"`
	// Action is the action the key is bound to, or "leader_key".
	Action string `json:"action"`
	Key    string `json:"key"`
	ReadAs string `json:"read_as"`
}

// OptionKeys returns every opt+ or option+ key in the leader and the binding
// tables, with the alt+ spelling tuios reads it as. It is empty on macOS,
// where opt+ is the native name of the key and needs no note.
func (r *KeybindRegistry) OptionKeys() []KeyReadAs {
	if macOSHost {
		return nil
	}
	kb := &r.config.Keybindings
	var out []KeyReadAs
	check := func(section, action, key string) {
		lower := strings.ToLower(strings.TrimSpace(key))
		if !strings.Contains(lower, "opt+") && !strings.Contains(lower, "option+") {
			return
		}
		if as := readAs(key); as != "" {
			out = append(out, KeyReadAs{Section: section, Action: action, Key: key, ReadAs: as})
		}
	}
	if kb.LeaderKey != "" {
		check("keybindings", "leader_key", kb.LeaderKey)
	}
	if kb.NestExitKey != "" {
		check("keybindings", "nest_exit_key", kb.NestExitKey)
	}
	for _, name := range kb.SectionNamesFor() {
		section := kb.section(name)
		actions := make([]string, 0, len(section))
		for action := range section {
			actions = append(actions, action)
		}
		sort.Strings(actions)
		for _, action := range actions {
			for _, key := range section[action] {
				check(name, action, key)
			}
		}
	}
	return out
}

// KeyProblems returns every key in the leader and the binding tables that the
// validator rejects. Such a key is loaded but no key press ever matches it, so
// without this the only sign of it is a binding that does nothing.
//
// A config that went through DropUnreadableKeys has no such key left, and its
// DroppedKeys are reported instead, with the file and what tuios does now.
func (r *KeybindRegistry) KeyProblems() []KeyProblem {
	kb := &r.config.Keybindings
	normalizer := &KeyNormalizer{isMacOS: macOSHost}
	var out []KeyProblem
	for _, d := range r.config.DroppedKeys {
		out = append(out, KeyProblem{
			Section: d.Section, Action: d.Action, Key: d.Key, Problem: d.Problem,
			File: d.File, Outcome: d.Outcome(), Evidence: EvidenceCertain,
		})
	}
	check := func(section, action, key string) {
		if strings.TrimSpace(key) == "" {
			return
		}
		if ok, msg := normalizer.ValidateSectionKey(section, key); !ok {
			out = append(out, KeyProblem{
				Section: section, Action: action, Key: key,
				Problem: msg, File: "config.toml",
				Outcome: "No key press matches this key.", Evidence: EvidenceCertain,
			})
		}
	}
	if kb.LeaderKey != "" {
		check("keybindings", "leader_key", kb.LeaderKey)
	}
	if kb.NestExitKey != "" {
		check("keybindings", "nest_exit_key", kb.NestExitKey)
	}
	for _, name := range kb.SectionNamesFor() {
		section := kb.section(name)
		actions := make([]string, 0, len(section))
		for action := range section {
			actions = append(actions, action)
		}
		sort.Strings(actions)
		for _, action := range actions {
			for _, key := range section[action] {
				check(name, action, key)
			}
		}
	}
	return out
}
