package ui

import (
	"strings"
	"sync"
	"sync/atomic"

	"tuios.dev/cell"
)

// Ref names a colour relative to where a part draws: the ground and state
// of its container (Frame.G and Frame.S, combined with the part's own state)
// and the tone of its slot.
type Ref uint8

const (
	// Default is the terminal's default colour.
	Default Ref = iota
	// Fill is the ground in the current state: a row that is hovered or
	// selected gets its state fill.
	Fill
	// Rest is the ground at rest, whatever the state.
	Rest
	// Down is one level down the ramp at rest: the well of a field.
	Down
	// Up is one level up the ramp: a card on a panel.
	Up
	// Step is one full step toward the ink: a key chip or a quiet button.
	Step
	// Ink is body text that reads on the slot's background.
	Ink
	// Muted is secondary text: labels and column heads.
	Muted
	// Faint is marks, times, counts and disabled text.
	Faint
	// Tint is the tone carried most of the way into the ground: a badge.
	Tint
	// Solid is the tone as a fill: a primary button.
	Solid
	// OnSolid is text on Solid.
	OnSolid
	// Text is the tone as text that reads on the ground.
	Text
	// Shadow is the drop shadow colour.
	Shadow
	// Border is a structure line, at 1.4:1.
	Border
	// Strong is a line that must be seen, at 3:1.
	Strong
	// Ring marks keyboard focus.
	Ring
	// Mark is the tone's Text colour for a glyph such as a dot, a bar or an
	// icon. It leaves out the bold and underline that stand in for colour on
	// text, because a line under a glyph reads as a stray edge.
	Mark
)

// Tone is the colour family of a slot.
type Tone uint8

const (
	// Neutral has no hue: Tint and Solid are a step off the ground.
	Neutral Tone = iota
	Accent
	Success
	Warning
	Danger
	Info
	nTone = 8
)

// Spec says how a slot draws: a foreground, a background, a tone and
// attributes. A look is a table of specs.
type Spec struct {
	Fg, Bg Ref
	Tone   Tone
	Attrs  cell.Attr
	Line   cell.Underline
}

// Slot is an interned slot name, with a tone in its low bits. Declare a slot
// once, as a package variable, with DefineSlot.
type Slot uint32

// Tone is s drawn in tone t.
func (s Slot) Tone(t Tone) Slot { return s&^(nTone-1) | Slot(t+1) }

func (s Slot) index() int { return int(s / nTone) }

func (s Slot) tone() (Tone, bool) {
	t := s & (nTone - 1)
	if t == 0 {
		return 0, false
	}
	return Tone(t - 1), true
}

type registry struct {
	mu      sync.RWMutex
	names   []string
	specs   []Spec
	defined []bool
	byName  map[string]int
}

var slots = registry{byName: map[string]int{}}

func (r *registry) intern(name string) int {
	if i, ok := r.byName[name]; ok {
		return i
	}
	i := len(r.names)
	r.names = append(r.names, name)
	r.specs = append(r.specs, Spec{})
	r.defined = append(r.defined, false)
	r.byName[name] = i
	return i
}

// DefineSlot declares the slot name with the spec the look gives it. A
// later DefineSlot of the same name replaces the spec: that is how a look
// restyles a part. Names are dotted, component first: "list.row",
// "dialog.button.danger".
func DefineSlot(name string, spec Spec) Slot {
	slots.mu.Lock()
	defer slots.mu.Unlock()
	i := slots.intern(name)
	slots.specs[i] = spec
	slots.defined[i] = true
	slotGen.Add(1)
	return Slot(i * nTone) // #nosec G115 -- slot counts are small.
}

// SlotOf is the slot named name. A name with no spec of its own takes the
// spec of the nearest defined parent: "dialog.button.danger", then
// "dialog.button", then "dialog".
func SlotOf(name string) Slot {
	slots.mu.Lock()
	defer slots.mu.Unlock()
	return Slot(slots.intern(name) * nTone) // #nosec G115 -- slot counts are small.
}

// Name is the dotted name of s.
func (s Slot) Name() string {
	slots.mu.RLock()
	defer slots.mu.RUnlock()
	if i := s.index(); i < len(slots.names) {
		return slots.names[i]
	}
	return ""
}

var slotGen atomic.Uint32

func specOf(s Slot) Spec {
	slots.mu.RLock()
	defer slots.mu.RUnlock()
	i := s.index()
	if i >= len(slots.names) {
		return Spec{Fg: Ink, Bg: Fill}
	}
	name := slots.names[i]
	for {
		if j, ok := slots.byName[name]; ok && slots.defined[j] {
			return slots.specs[j]
		}
		k := strings.LastIndexByte(name, '.')
		if k < 0 {
			return Spec{Fg: Ink, Bg: Fill}
		}
		name = name[:k]
	}
}
