package chromekit

import "tuios.dev/ui/token"

import "sync/atomic"

var ascii atomic.Bool

// SetASCII records whether rendering must avoid non-ASCII glyphs.
func SetASCII(v bool) {
	ascii.Store(v)
}

// UseASCII reports whether rendering must avoid non-ASCII glyphs.
func UseASCII() bool {
	return ascii.Load()
}

// Chrome is the handful of characters the overlay family draws its own
// furniture with. A host that lets the user choose a glyph set pushes one in;
// with none pushed every helper draws what it always drew.
//
// It is pushed rather than pulled for the same reason SetASCII is: this package
// depends on nothing inside tuios so that it can be lifted out, and the registry
// that resolves a named set lives above it. An empty field means "keep the
// built-in", so a set that renames two glyphs is two fields rather than a full
// table.
type Chrome struct {
	Ellipsis   string // truncation marker
	Sigil      string // the mark fronting an input or a cursor row
	ArrowLeft  string // cycler and tab-strip overflow, pointing back
	ArrowRight string // the same, pointing on
	Rule       string // a panel's solid divider
	DashRule   string // a dialog's lighter divider
}

var chrome atomic.Pointer[Chrome]

// SetChrome records the glyphs the overlay furniture is drawn with. A nil
// argument clears back to the built-ins.
func SetChrome(c *Chrome) { chrome.Store(c) }

func chromeOr(role func(*Chrome) string, def string) string {
	if c := chrome.Load(); c != nil {
		if g := role(c); g != "" && (!UseASCII() || IsASCII(g)) {
			return g
		}
	}
	return def
}

// IsASCII reports whether every rune of s is 7-bit, which is the test for
// whether a glyph can be drawn in a terminal that has told us it cannot manage
// more.
func IsASCII(s string) bool {
	for _, r := range s {
		if r > 127 {
			return false
		}
	}
	return true
}

// ArrowLeft and ArrowRight are the pair a cycler and an overflowing tab strip
// point back and on with.
func ArrowLeft() string {
	def := "‹"
	if UseASCII() {
		def = "<"
	}
	return chromeOr(func(c *Chrome) string { return c.ArrowLeft }, def)
}

// ArrowRight is ArrowLeft pointing the other way.
func ArrowRight() string {
	def := "›"
	if UseASCII() {
		def = ">"
	}
	return chromeOr(func(c *Chrome) string { return c.ArrowRight }, def)
}

// Ellipsis returns the truncation marker for the current ASCII setting.
func Ellipsis() string {
	def := "…"
	if UseASCII() {
		def = "..."
	}
	return chromeOr(func(c *Chrome) string { return c.Ellipsis }, def)
}

// RuleGlyph is the one cell a panel's solid rule repeats.
func RuleGlyph() string {
	ch := "─"
	if UseASCII() {
		ch = "-"
	}
	return chromeOr(func(c *Chrome) string { return c.Rule }, ch)
}

// DashRuleGlyph is the one cell DashRule repeats, exposed so a host reporting
// what a glyph set draws can read the same answer the dialog does.
func DashRuleGlyph() string {
	def := "╌"
	if UseASCII() {
		def = "-"
	}
	return chromeOr(func(c *Chrome) string { return c.DashRule }, def)
}

// SigilMark is the one-cell marker fronting an input field or the row a cursor
// is on. Sigil is the same mark plus its trailing space, which is the two-cell
// form list rows and search lines use.
func SigilMark() string {
	if CurrentLook().Select != token.SelectDefault {
		return " "
	}
	return fieldMark()
}

// FieldSigil is the mark and space before a text field. A style that drops
// the row marker keeps it: it says where typing goes.
func FieldSigil() string { return fieldMark() + " " }

func fieldMark() string {
	def := "›"
	if UseASCII() {
		def = ">"
	}
	return chromeOr(func(c *Chrome) string { return c.Sigil }, def)
}

// Sigil is SigilMark plus a space.
func Sigil() string { return SigilMark() + " " }

// DefaultPanelPadding is the surface cells padding each side of a panel's
// content, and MaxPanelPadding is as wide as it is allowed to get: past this
// the padding is wider than the narrowest panel the family will draw, so the
// frame would be mostly margin.
const (
	DefaultPanelPadding = 2
	MaxPanelPadding     = 6
)

var panelPadding atomic.Int64

// SetPanelPadding sets the cells of surface padding each side of a panel's
// content. Out-of-range and zero take the default, so a config that has never
// mentioned it draws what it always drew.
func SetPanelPadding(cells int) {
	if cells <= 0 || cells > MaxPanelPadding {
		cells = DefaultPanelPadding
	}
	panelPadding.Store(int64(cells))
}

// PanelPadding is the cells of surface padding each side of a panel's
// content, as SetPanelPadding last set it.
func PanelPadding() int {
	if v := panelPadding.Load(); v > 0 {
		return int(v)
	}
	return DefaultPanelPadding
}
