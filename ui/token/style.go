package token

import "strings"

// Look is the shape of the parts that float: menus, popups, dialogs,
// pickers, toasts and tooltips. A theme gives the colours. A look gives the
// structure: how far the surface sits from the ground, what draws its edge,
// where the title goes, how much air is inside, and how a selected row, a
// group break and a key hint are drawn. The zero Look draws what the kit drew
// before looks existed.
type Look struct {
	// Name is the preset the look started from, or "" for a custom one.
	Name string
	// Surface is how far the panel sits from the ground: a positive value
	// lifts it toward the ink, a negative one sinks it below the ground, and
	// zero keeps the ground. The unit is one elevation step.
	Surface Lift
	Edge    Edge
	Title   Title
	Pad     Pad
	Select  Select
	Rule    Rule
	Keys    Keys
}

// Lift is the panel's distance from the ground, in elevation steps.
type Lift int8

// LiftDefault is the elevation the kit used before looks: the overlay ground.
const LiftDefault Lift = 0

// Edge is what draws the outline of a panel.
type Edge uint8

const (
	// EdgeDefault is the kit's own edge: none on a fill, a frame at 16 colours.
	EdgeDefault Edge = iota
	// EdgeNone draws no outline: the fill alone sets the panel apart.
	EdgeNone
	// EdgeHairline draws a thin neutral frame with square corners.
	EdgeHairline
	// EdgeRounded draws a thin neutral frame with round corners.
	EdgeRounded
	// EdgeSpine draws one accent bar down the left side.
	EdgeSpine
)

// Title is where and how a panel shows its title.
type Title uint8

const (
	// TitleDefault is a bold title on the first row inside the panel.
	TitleDefault Title = iota
	// TitleTab is a small tab on a raised tone, muted ink.
	TitleTab
	// TitleEdge sits in the top edge of a framed panel, in muted ink.
	TitleEdge
	// TitleAccent is plain text in the accent colour.
	TitleAccent
	// TitlePlain is plain text in muted ink.
	TitlePlain
)

// Pad is the air inside a panel.
type Pad uint8

const (
	// PadDefault is the kit's padding: 2 cells at the sides, 1 row.
	PadDefault Pad = iota
	// PadCompact is 1 cell at the sides and no extra rows.
	PadCompact
	// PadNormal is 2 cells at the sides and 1 row at the top and bottom.
	PadNormal
	// PadRoomy is 2 cells at the sides and 2 rows at the top and bottom.
	PadRoomy
)

// Rows is the number of blank rows above and below the body for p.
func (p Pad) Rows() int {
	switch p {
	case PadCompact:
		return 0
	case PadRoomy:
		return 2
	}
	return 1
}

// Select is how the row under the cursor is drawn.
type Select uint8

const (
	// SelectDefault is the kit's row: the selection fill with a bar.
	SelectDefault Select = iota
	// SelectFill is a quiet neutral fill and no mark.
	SelectFill
	// SelectBar is an accent wash with an accent bar at the left.
	SelectBar
	// SelectText is accent text on a faint wash.
	SelectText
	// SelectPill is a fill with round ends.
	SelectPill
)

// Rule is how a break between two groups of rows is drawn.
type Rule uint8

const (
	// RuleDefault is a blank row on a fill and a line at 16 colours.
	RuleDefault Rule = iota
	// RuleDashed is a faint dashed line, inset one cell.
	RuleDashed
	// RuleSolid is a faint solid line.
	RuleSolid
	// RuleBlank is a blank row.
	RuleBlank
)

// Keys is how a key hint shows its key.
type Keys uint8

const (
	// KeysDefault draws each key as a chip.
	KeysDefault Keys = iota
	// KeysChips draws each key as a chip.
	KeysChips
	// KeysText draws each key as accent text with no chip.
	KeysText
)

// The presets. Card is the default of tuios.
var (
	// LookCard is one tone a step off the ground, no edge, the title as a
	// small tab, a quiet fill on the selected row, dashed group breaks and
	// text keys.
	LookCard = Look{Name: "card", Surface: 1, Edge: EdgeNone, Title: TitleTab, Pad: PadNormal, Select: SelectFill, Rule: RuleDashed, Keys: KeysText}
	// LookHairline is the ground itself in a round hairline frame, with the
	// title in the edge and an accent bar on the selected row.
	LookHairline = Look{Name: "hairline", Surface: 0, Edge: EdgeRounded, Title: TitleEdge, Pad: PadNormal, Select: SelectBar, Rule: RuleSolid, Keys: KeysText}
	// LookSlab is a raised slab two steps off the ground, a pill on the
	// selected row, blank group breaks and key chips.
	LookSlab = Look{Name: "slab", Surface: 2, Edge: EdgeNone, Title: TitlePlain, Pad: PadNormal, Select: SelectPill, Rule: RuleBlank, Keys: KeysChips}
)

// Looks are the presets, in the order a picker shows them.
var Looks = []Look{LookCard, LookHairline, LookSlab}

// LookNamed returns the preset called name, ignoring case.
func LookNamed(name string) (Look, bool) {
	for _, l := range Looks {
		if strings.EqualFold(l.Name, name) {
			return l, true
		}
	}
	return Look{}, false
}

// Framed reports whether the look draws a frame around the panel.
func (l Look) Framed() bool { return l.Edge == EdgeHairline || l.Edge == EdgeRounded }
