// Package commands is the one table of the commands a person can run by name.
// The terminal client and guios both read it for their command palette, their
// menus and their key help, so a command has one name in both.
package commands

import (
	"strings"
	"sync"

	"github.com/Gaurav-Gosain/tuios/internal/config"
	"github.com/Gaurav-Gosain/tuios/pkg/fuzzy"
)

// Groups of commands, as the palette's sections name them.
const (
	Run        = "Run"
	View       = "View"
	Window     = "Window"
	Clipboard  = "Clipboard"
	Layout     = "Layout"
	Navigation = "Navigation"
	Session    = "Session"
	Keybind    = "Keybind"
	Files      = "Files"
	Agents     = "Agents"
)

// When says on which condition a command is offered.
type When uint8

// Conditions of a command.
const (
	// Always offers the command every time.
	Always When = iota
	// WhenAgents needs an agent, or an installed agent integration.
	WhenAgents
	// WhenLocal needs a client on the machine that holds the integrations.
	WhenLocal
	// WhenLocalDaemon needs a daemon on this machine that the client may restart.
	WhenLocalDaemon
	// WhenMultifocus needs windows that take typing together.
	WhenMultifocus
)

// Facts are what a client knows about itself when it builds its palette.
type Facts struct {
	Agents, Local, LocalDaemon, Multifocus, WindowMode bool
}

// Command is one row of the table.
type Command struct {
	_ [0]func()

	// ID is the row's own name. It is the action, except for the rows that
	// share an action or have none.
	ID string
	// Action is the action the row runs, "" when the client runs it itself.
	Action string
	// Name is what the row says, and Also other words it is found by.
	Name, Also string
	// Hint is shown where the key goes, for a row whose key says too little.
	Hint string
	// Group is the section of the palette.
	Group string
	// Menu is the id of the guios menu command that does the same.
	Menu string
	// Label is the short name for a menu that is already about the window.
	Label string
	// When says when the row applies.
	When When
	// MenuOnly keeps the row out of the palette.
	MenuOnly bool
	// Ends marks a command that ends work.
	Ends bool
}

// Applies reports whether a client with the facts f offers the command.
func (c *Command) Applies(f Facts) bool {
	if !f.WindowMode && config.IsWindowModeAction(c.Action) {
		return false
	}
	switch c.When {
	case WhenAgents:
		return f.Agents
	case WhenLocal:
		return f.Local
	case WhenLocalDaemon:
		return f.LocalDaemon
	case WhenMultifocus:
		return f.Multifocus
	}
	return true
}

// Desktop returns the commands only guios has, in palette order. The caller
// must not change it.
func Desktop() []Command { return desktop }

var (
	indexOnce sync.Once
	byID      map[string]*Command
)

func index() {
	byID = make(map[string]*Command, 2*(len(All())+len(desktop)))
	for _, table := range [][]Command{All(), desktop} {
		for i := range table {
			c := &table[i]
			for _, id := range []string{c.ID, c.Action, c.Menu} {
				if id != "" && byID[id] == nil {
					byID[id] = c
				}
			}
		}
	}
}

// Lookup returns the command with an id, an action or a guios menu id, and
// nil for none.
func Lookup(id string) *Command {
	indexOnce.Do(index)
	return byID[id]
}

// Name returns the name of the command with an id, and "" for none.
func Name(id string) string {
	if c := Lookup(id); c != nil {
		return c.Name
	}
	return ""
}

// SharedName returns the name of the command of both clients with an action,
// and "" for none. An action of the leader key has the name of its twin
// without the leader key. The actions that move a window and follow it have
// none, because the table names them as the ones that only move it.
func SharedName(action string) string {
	action = strings.TrimPrefix(action, "prefix_")
	if action == "" || strings.HasPrefix(action, "move_and_follow_") {
		return ""
	}
	if action == "toggle_zoom" {
		action = "fullscreen"
	}
	for i := range All() {
		if c := &shared[i]; strings.TrimPrefix(c.Action, "prefix_") == action {
			return c.Name
		}
	}
	return ""
}

// Rows is a list that Rank and Order read by position.
type Rows struct {
	Len   int
	Name  func(i int) string
	Also  func(i int) string
	Group func(i int) string
}

// Hit is a row that a query found. Positions are the matched bytes of the
// name, nil when the row matched by its other words or its group.
type Hit struct {
	Index     int
	Positions []int
}

// Rank returns the rows a query finds, best first: the rows it matches by name
// or by other words, by score, and then the rows it matches only by group.
func Rank(query string, rows Rows) []Hit {
	var m fuzzy.Matcher
	n := rows.Len
	found := m.FilterIndex(query, 2*n, func(i int) string {
		if i < n {
			return rows.Name(i)
		}
		return rows.Also(i - n)
	})
	named := make([]bool, n)
	out := make([]Hit, 0, n)
	for _, h := range found {
		i := h.Index % n
		if named[i] {
			continue
		}
		named[i] = true
		hit := Hit{Index: i}
		if h.Index < n {
			hit.Positions = h.Positions
		}
		out = append(out, hit)
	}
	for i := range n {
		if g := rows.Group(i); !named[i] && g != "" && fuzzy.Match(query, g) {
			out = append(out, Hit{Index: i})
		}
	}
	return out
}

// Holds reports whether the words of a query stand as typed in a name or in
// the other words of a row.
func Holds(query, name, also string) bool {
	q := strings.ToLower(strings.TrimSpace(query))
	return strings.Contains(strings.ToLower(name), q) || strings.Contains(strings.ToLower(also), q)
}

// Order returns the positions of n rows with the rows of a group together, the
// groups in the order they first come.
func Order(n int, group func(i int) string) []int {
	out := make([]int, 0, n)
	taken := make([]bool, n)
	for i := range n {
		if taken[i] {
			continue
		}
		g := group(i)
		for j := i; j < n; j++ {
			if !taken[j] && group(j) == g {
				taken[j] = true
				out = append(out, j)
			}
		}
	}
	return out
}

var stateTokens = []struct {
	name   string
	states []string
}{
	{"attention", []string{"needs_input", "errored"}},
	{"working", []string{"working"}},
	{"needs_input", []string{"needs_input"}},
	{"done", []string{"done"}},
	{"idle", []string{"idle"}},
	{"errored", []string{"errored"}},
	{"limit_reached", []string{"limit_reached"}},
}

// SplitState takes a leading "@state" word off a query. filtered reports
// whether there was one. No states means every state, and an empty list means
// that no state has the name.
func SplitState(query string) (states []string, filtered bool, rest string) {
	tok, after, _ := strings.Cut(strings.TrimSpace(query), " ")
	if !strings.HasPrefix(tok, "@") {
		return nil, false, query
	}
	rest = strings.TrimSpace(after)
	name := strings.ToLower(tok[1:])
	if name == "" {
		return nil, true, rest
	}
	for _, t := range stateTokens {
		if strings.HasPrefix(t.name, name) {
			return t.states, true, rest
		}
	}
	return []string{}, true, rest
}
