package config

import (
	_ "embed"
	"slices"
	"strconv"
	"strings"
	"sync"

	"github.com/Gaurav-Gosain/tuios/internal/sortx"
)

//go:generate go run gen_tables.go

// Action is an action name as config.toml, tape and the protocol spell it.
type Action = string

// RunScope says what runs an action.
type RunScope uint8

const (
	// RunDispatch: the input dispatcher, from any key table that binds it.
	RunDispatch RunScope = iota
	// RunView: the view whose key table holds the action (the Inbox, the
	// review, the rail's lists, copy mode's exit), not the dispatcher.
	RunView
	// RunMotion: a copy-mode motion.
	RunMotion
)

// ActionSpec is one action: its name and the line that describes it. It is
// the one declaration of the action. ActionDescriptions, LookupAction,
// Actions and the handler tables (HandlerTable) are derived from it.
type ActionSpec struct {
	Name Action
	// Desc is one line of plain English, the help and keybinds list text.
	// In a numbered family it holds one %d, the number.
	Desc string
	// Count > 0 makes a numbered family: Name is a prefix, and the actions
	// are Name+"1" to Name+Count.
	Count uint8
	Run   RunScope
	// Hidden keeps the action out of the lists a person reads.
	Hidden bool
	// Aliases are the action's older names. Config, presets, tapes and the
	// protocol may still use one: the loader rewrites a keybinding to Name,
	// and LookupAction, the dispatcher and the registry answer an alias as
	// the action itself.
	Aliases []Action
	// GUI lets the GUI bridge's action command run it (see
	// internal/guibridge). The bridge has no screen, so these are the actions
	// that change the session: its panes, their layout, the workspaces and
	// the focus.
	GUI bool
	// Repeat keeps the prefix armed after the action when
	// keybindings.repeat is unset (DefaultPrefixRepeat): the same key again
	// continues.
	Repeat bool
	// Mobile puts the action on the web client's phone bar.
	Mobile MobileButton
}

// MobileButton is an action's button on the web client's phone bar: its
// label, and its place from the left. A zero Order means no button.
type MobileButton struct {
	Label string
	Order uint8
}

//go:embed actions.bin.gz
var actionsBinGZ []byte

var (
	actionsOnce sync.Once
	actionsList []ActionSpec
)

func loadActions() []ActionSpec {
	actionsOnce.Do(func() {
		r := newGZBinReader(actionsBinGZ)
		n := int(r.uvarint())
		out := make([]ActionSpec, n)
		for i := range out {
			name := r.str()
			desc := r.str()
			count := r.byte()
			flags := r.byte()
			spec := ActionSpec{
				Name:   name,
				Desc:   desc,
				Count:  count,
				Run:    RunScope(flags & 0x3),
				Hidden: flags&(1<<2) != 0,
				GUI:    flags&(1<<3) != 0,
				Repeat: flags&(1<<4) != 0,
			}
			if flags&(1<<6) != 0 {
				spec.Aliases = r.strs()
			}
			if flags&(1<<5) != 0 {
				spec.Mobile = MobileButton{
					Label: r.str(),
					Order: r.byte(),
				}
			}
			out[i] = spec
		}
		actionsList = out
	})
	return actionsList
}

// Actions returns the table, with each numbered family as one entry.
func Actions() []ActionSpec { return loadActions() }

// LookupAction returns the action a name names: an entry of the table, one
// of its aliases (the spec is the action's, with its own Name), or one member
// of a numbered family, with its number in Desc.
func LookupAction(name string) (ActionSpec, bool) {
	spec, ok := actionIndex()[name]
	return spec, ok
}

// ActionAliases are the older names of the action name names, or nil.
func ActionAliases(name string) []Action {
	spec, ok := LookupAction(name)
	if !ok {
		return nil
	}
	return spec.Aliases
}

// CanonicalAction is the name of the action name names: the name itself, or
// for an alias the action's own name. A name the table does not hold is
// returned as it is.
func CanonicalAction(name string) string {
	if spec, ok := LookupAction(name); ok && spec.Count == 0 {
		return spec.Name
	}
	if action, ok := GUIMenuIDs()[name]; ok {
		return action
	}
	return name
}

var (
	actionIndexOnce sync.Once
	actionIndexMap  map[string]ActionSpec
)

func actionIndex() map[string]ActionSpec {
	actionIndexOnce.Do(func() {
		table := loadActions()
		idx := make(map[string]ActionSpec, len(table)+40)
		for _, spec := range table {
			if spec.Count == 0 {
				idx[spec.Name] = spec
				for _, alias := range spec.Aliases {
					idx[alias] = spec
				}
				continue
			}
			for n := 1; n <= int(spec.Count); n++ {
				member := spec
				member.Name = spec.Name + strconv.Itoa(n)
				member.Desc = strings.Replace(spec.Desc, "%d", strconv.Itoa(n), 1)
				member.Count = 0
				idx[member.Name] = member
			}
		}
		actionIndexMap = idx
	})
	return actionIndexMap
}

// VisibleActions returns every action a person reads in a list: each entry of
// the table that is not Hidden, with each numbered family as its members.
func VisibleActions() []ActionSpec {
	var out []ActionSpec
	for _, spec := range loadActions() {
		if spec.Hidden {
			continue
		}
		if spec.Count == 0 {
			out = append(out, spec)
			continue
		}
		for n := 1; n <= int(spec.Count); n++ {
			member := spec
			member.Name = spec.Name + strconv.Itoa(n)
			member.Desc = strings.Replace(spec.Desc, "%d", strconv.Itoa(n), 1)
			member.Count = 0
			out = append(out, member)
		}
	}
	return out
}

// GUIRunnable reports whether the GUI bridge's action command runs name: an
// action of the table, or a member of a numbered family, with GUI set.
func GUIRunnable(name string) bool {
	spec, ok := LookupAction(name)
	return ok && spec.GUI
}

func prefixRepeatActions() []string {
	var names []string
	for _, spec := range loadActions() {
		if !spec.Repeat {
			continue
		}
		if spec.Count == 0 {
			names = append(names, spec.Name)
			continue
		}
		for n := 1; n <= int(spec.Count); n++ {
			names = append(names, spec.Name+strconv.Itoa(n))
		}
	}
	return names
}

// MobileCommand is one button of the web client's phone bar.
type MobileCommand struct {
	Label, Action string
}

// MobileCommands are the phone bar's buttons, left to right: the actions
// with a Mobile button, by its Order.
func MobileCommands() []MobileCommand {
	var spec []ActionSpec
	for _, s := range loadActions() {
		if s.Mobile.Order > 0 {
			spec = append(spec, s)
		}
	}
	sortx.SortFunc(spec, func(a, b ActionSpec) int { return int(a.Mobile.Order) - int(b.Mobile.Order) })
	out := make([]MobileCommand, len(spec))
	for i, s := range spec {
		out[i] = MobileCommand{Label: s.Mobile.Label, Action: s.Name}
	}
	return out
}

func actionDescriptions() map[string]string {
	idx := actionIndex()
	out := make(map[string]string, len(idx))
	for name, spec := range idx {
		if !spec.Hidden && name == spec.Name {
			out[name] = spec.Desc
		}
	}
	return out
}

// HandlerTable binds a function to each action of one RunScope. Bind panics
// on a name that is not in the action table or not of the table's scope, so
// a handler cannot be bound under a name nothing else knows. Missing lists
// the actions of the scope that have no function.
type HandlerTable[H any] struct {
	scope RunScope
	fns   map[Action]H
}

// NewHandlerTable returns an empty table for the actions of scope.
func NewHandlerTable[H any](scope RunScope) *HandlerTable[H] {
	return &HandlerTable[H]{scope: scope, fns: make(map[Action]H)}
}

// Bind binds fn to the action a, a table entry or one member of a numbered
// family.
func (t *HandlerTable[H]) Bind(a Action, fn H) {
	spec, ok := LookupAction(a)
	if !ok {
		panic("config: action " + a + " is bound to a handler but is not in the action table")
	}
	if spec.Name != a {
		panic("config: action " + a + " is an alias of " + spec.Name + ". Bind the action by its name")
	}
	if spec.Run != t.scope {
		panic("config: action " + a + " is bound in a handler table of another scope")
	}
	t.fns[a] = fn
}

// Lookup returns the function bound to name or to the action name is an
// alias of.
func (t *HandlerTable[H]) Lookup(name string) (H, bool) {
	fn, ok := t.fns[CanonicalAction(name)]
	return fn, ok
}

// Missing lists, sorted, the actions of the table's scope with no function.
func (t *HandlerTable[H]) Missing() []Action {
	var missing []Action
	for name, spec := range actionIndex() {
		if spec.Run != t.scope || name != spec.Name && spec.Count == 0 {
			continue
		}
		if _, ok := t.fns[name]; !ok {
			missing = append(missing, name)
		}
	}
	slices.Sort(missing)
	return missing
}
