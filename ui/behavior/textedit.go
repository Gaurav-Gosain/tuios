package behavior

import (
	"sort"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"tuios.dev/cellstr"
)

// Defaults for TextEdit.
const (
	// DefaultMaxBytes bounds a draft, chips included.
	DefaultMaxBytes = 1 << 20
	// TabWidth is the width a tab takes on screen.
	TabWidth = 4

	undoSteps = 200
	undoBytes = 1 << 20

	chipBase = 0x100000
	chipMax  = 0xFFFD
)

// WordRule says where a word ends for word moves and word deletes.
type WordRule uint8

const (
	// WordPunct ends a word at a blank or a punctuation mark, as a shell's
	// alt+backspace does: "src/dir1/dir2" loses "dir2", then "dir1/". It is
	// the rule for short fields.
	WordPunct WordRule = iota
	// WordSpace ends a word at a blank only. It is the rule for prose, such
	// as a message to an agent.
	WordSpace
)

// Intent is what a key asks the component that owns the editor to do.
type Intent uint8

const (
	// IntentNone: the editor handled the key itself, or did nothing.
	IntentNone Intent = iota
	// IntentCopy: the person copied the selection. Clip holds the text.
	IntentCopy
	// IntentCut: as IntentCopy, and the selection is gone from the text.
	IntentCut
	// IntentEdgeUp: up was pressed on the first row. A component with a
	// history steps back in it.
	IntentEdgeUp
	// IntentEdgeDown: down was pressed on the last row.
	IntentEdgeDown
	// IntentPaste: the person pressed a paste key, such as ctrl+v. The host
	// reads its clipboard and pastes the text with Paste.
	IntentPaste
)

// Result is what one key did.
type Result struct {
	// Handled reports whether the key was an editor key at all. A key that
	// is not handled belongs to the host: enter, esc, tab.
	Handled bool
	// Changed reports whether the text changed.
	Changed bool
	Intent  Intent
}

// Chip is a large paste kept as one unit in the text. It is drawn as its
// label, the caret steps over it in one move, and a delete takes all of it.
// Value puts Text back in its place.
type Chip struct {
	Label string
	Text  string
	// W is the width the chip takes on screen: the label and two caps.
	W int
}

// Glyph is one grapheme cluster of the text, as the editor lays it out.
type Glyph struct {
	// Off is the byte offset of the cluster in the text.
	Off uint32
	// W is its width in cells. A newline is 0, a tab TabWidth, a chip its W.
	W    uint16
	Kind GlyphKind
}

// GlyphKind classifies a glyph for word moves and drawing.
type GlyphKind uint8

const (
	GlyphWord GlyphKind = iota
	GlyphPunct
	GlyphSpace
	GlyphTab
	GlyphNewline
	GlyphChip
)

func (k GlyphKind) blank() bool { return k == GlyphSpace || k == GlyphTab || k == GlyphNewline }

// Row is one row of the laid out text: glyphs [Start, End). Soft reports a
// wrap rather than a line break at its end.
type Row struct {
	Start, End int
	Soft       bool
}

// Draft is the text of an editor with its chips, for a history entry or a
// draft kept while another one is edited.
type Draft struct {
	text  string
	chips []Chip
}

// String is the draft with every chip's text in its place.
func (d Draft) String() string { return expand(d.text, d.chips) }

// Empty reports whether the draft holds nothing.
func (d Draft) Empty() bool { return d.text == "" }

func (d Draft) equal(o Draft) bool { return d.String() == o.String() }

// TextEdit is the state and the editing rules of a text field: the text, a
// caret, a selection, undo and redo, and chips for large pastes. It steps in
// grapheme clusters, so no edit cuts a character in two and a wide or
// combined character moves as one.
//
// It holds no colours and draws nothing. A component feeds it keys and
// pastes, reads Glyphs, Rows and Selection to draw, and acts on the Intent a
// key returns.
//
// The zero value is an empty one-line-or-more editor with the WordPunct rule.
type TextEdit struct {
	// SingleLine makes a one-line field: the new line keys do nothing and a
	// paste's line breaks become spaces.
	SingleLine bool
	// Words is the word rule.
	Words WordRule
	// Secret is a password field: word moves go to the ends, and copy and cut
	// do nothing, so the text never leaves the field.
	Secret bool
	// MaxBytes bounds the text. Zero is DefaultMaxBytes.
	MaxBytes int
	// ChipLines and ChipChars: a paste of more lines or more characters than
	// these becomes a chip. Zero turns chips off.
	ChipLines, ChipChars int
	// Readline makes ctrl+a go to the start of the row, as in a shell. By
	// default ctrl+a selects all, as in a GUI text field. ctrl+e goes to
	// the end of the row either way.
	Readline bool
	// ReadOnly makes a text the person reads and selects but does not edit:
	// moves, selection, select all and copy work, and keys that would change
	// the text are not handled. Insert, Paste and AddChip do nothing.
	// SetValue still sets the text.
	ReadOnly bool

	text   string
	caret  int
	anchor int
	sel    bool
	drag   int
	span   [2]int
	unit   uint8
	goal   int
	goalOK bool
	vert   bool
	ver    uint64
	tver   uint64
	notice string

	chips []Chip
	clip  string

	undo, redo []edit
	undoSize   int
	joinTyping bool
	tookSel    bool

	glyphs  []Glyph
	glyphAt uint64
	rows    []Row
	rowsAt  uint64
	rowsW   int
	width   int
}

type edit struct {
	pos           int
	del, ins      string
	before, after int
	typing        bool
	selected      bool
}

func (e *edit) size() int { return len(e.del) + len(e.ins) }

// Value is the text, with every chip's text in its place.
func (e *TextEdit) Value() string { return expand(e.text, e.chips) }

// Len is the length of the text in bytes, chips counted as one rune each.
func (e *TextEdit) Len() int { return len(e.text) }

// Empty reports whether the text is empty.
func (e *TextEdit) Empty() bool { return e.text == "" }

// Ver changes each time the text, the caret or the selection changes. A
// component keys its caches on it.
func (e *TextEdit) Ver() uint64 { return e.ver }

// Notice is a line for the person after the last edit failed, such as a
// paste over the size limit. An edit that succeeds clears it.
func (e *TextEdit) Notice() string { return e.notice }

// Clip is the text the last IntentCopy or IntentCut took.
func (e *TextEdit) Clip() string { return e.clip }

// Chip is chip number i, as a GlyphChip glyph names it (ChipAt).
func (e *TextEdit) Chip(i int) Chip { return e.chips[i] }

// Chips is how many chips the text holds.
func (e *TextEdit) Chips() int {
	n := 0
	for i := 0; i < len(e.text); {
		r, size := utf8.DecodeRuneInString(e.text[i:])
		if isChip(r) {
			n++
		}
		i += size
	}
	return n
}

// ChipAt is the chip a GlyphChip glyph stands for.
func (e *TextEdit) ChipAt(g Glyph) (Chip, bool) {
	if g.Kind != GlyphChip {
		return Chip{}, false
	}
	r, _ := utf8.DecodeRuneInString(e.text[g.Off:])
	return e.chips[r-chipBase], true
}

// Cluster is the text of glyph g. It does not allocate.
func (e *TextEdit) Cluster(i int) string {
	gs := e.Glyphs()
	end := len(e.text)
	if i+1 < len(gs) {
		end = int(gs[i+1].Off)
	}
	return e.text[gs[i].Off:end]
}

// Clusters is the text of glyphs i to j, not including j. It does not
// allocate. Chips in the range come back as their placeholder runes, so a
// caller passes only ranges without chips.
func (e *TextEdit) Clusters(i, j int) string { return e.text[e.Offset(i):e.Offset(j)] }

// Caret is the caret's byte offset into the text.
func (e *TextEdit) Caret() int { return e.caret }

// Selection is the selected text as byte offsets [lo, hi). ok is false when
// nothing is selected.
func (e *TextEdit) Selection() (lo, hi int, ok bool) {
	if !e.sel || e.anchor == e.caret {
		return e.caret, e.caret, false
	}
	return min(e.anchor, e.caret), max(e.anchor, e.caret), true
}

// SelectedText is the selected text with chips expanded, "" for none.
func (e *TextEdit) SelectedText() string {
	lo, hi, ok := e.Selection()
	if !ok {
		return ""
	}
	return expand(e.text[lo:hi], e.chips)
}

// SetValue replaces the text, puts the caret at its end and drops the undo
// history and the chips. A field that opens on what it held before uses it.
func (e *TextEdit) SetValue(s string) {
	e.text = e.clean(s)
	if len(e.text) > e.maxBytes() {
		e.text = e.text[:snapBack(e.text, e.maxBytes())]
	}
	e.chips = e.chips[:0]
	e.caret, e.sel, e.goalOK = len(e.text), false, false
	e.dropHistory()
	e.notice = ""
	e.ver++
	e.tver++
}

// Reset empties the editor and its undo history.
func (e *TextEdit) Reset() { e.SetValue("") }

// Draft is the text with its chips, for a history entry.
func (e *TextEdit) Draft() Draft {
	if len(e.chips) == 0 {
		return Draft{text: e.text}
	}
	return Draft{text: e.text, chips: append([]Chip(nil), e.chips...)}
}

// DraftOf makes a draft from plain text, for a history loaded from disk.
func DraftOf(s string) Draft { return Draft{text: dropChipRunes(s)} }

// SetDraft puts d in place of the whole text as one undo step, with the
// caret at its end.
func (e *TextEdit) SetDraft(d Draft) {
	text := d.text
	if len(d.chips) > 0 {
		var b strings.Builder
		for i := 0; i < len(text); {
			r, size := utf8.DecodeRuneInString(text[i:])
			if isChip(r) {
				b.WriteRune(e.addChip(d.chips[r-chipBase]))
			} else {
				b.WriteString(text[i : i+size])
			}
			i += size
		}
		text = b.String()
	}
	e.replace(0, len(e.text), text, len(text), false)
	e.sel = false
	e.goalOK = false
}

// SelectAll selects the whole text, with the caret at its end.
func (e *TextEdit) SelectAll() {
	e.anchor, e.caret, e.sel = 0, len(e.text), e.text != ""
	e.joinTyping = false
	e.ver++
}

// Select selects from byte offset anchor to caret, each snapped to a
// cluster boundary, with the caret at caret.
func (e *TextEdit) Select(anchor, caret int) {
	e.anchor, e.caret = e.snap(anchor), e.snap(caret)
	e.sel = e.anchor != e.caret
	e.goalOK, e.joinTyping = false, false
	e.ver++
}

// SetCaret moves the caret to byte offset i, snapped to a cluster boundary,
// and drops the selection.
func (e *TextEdit) SetCaret(i int) {
	e.moveTo(e.snap(i))
}

// Insert types s at the caret as one undo step, as keys would, in place of
// the selection when there is one. It reports whether the text changed.
func (e *TextEdit) Insert(s string) bool {
	if e.ReadOnly {
		return false
	}
	s = e.clean(s)
	if s == "" {
		return false
	}
	return e.put(s, false)
}

// Paste puts pasted text at the caret: as text when it is short, and as one
// chip when it has more lines or characters than ChipLines or ChipChars.
// It reports whether the text changed.
func (e *TextEdit) Paste(s string) bool {
	if e.ReadOnly {
		return false
	}
	s = e.clean(s)
	if s == "" {
		return false
	}
	if e.SingleLine || (e.ChipLines <= 0 && e.ChipChars <= 0) {
		return e.put(s, false)
	}
	lines, chars := measure(s)
	if (e.ChipLines <= 0 || lines <= e.ChipLines) && (e.ChipChars <= 0 || chars <= e.ChipChars) {
		return e.put(s, false)
	}
	if e.size()-e.selectedBytes()+len(s) > e.maxBytes() {
		e.notice = "The paste is too large. Save it to a file and type the path."
		return false
	}
	n := e.nextChipNumber()
	label := "Pasted text #" + strconv.Itoa(n) + " · "
	if lines > 1 {
		label += thousands(lines) + " lines"
	} else {
		label += thousands(chars) + " chars"
	}
	r := e.addChip(Chip{Label: label, Text: s})
	var buf [4]byte
	return e.put(string(buf[:utf8.EncodeRune(buf[:], r)]), true)
}

// AddChip puts a chip with label and text at the caret as one undo step, for
// a host that makes its own chips (an image, a file).
func (e *TextEdit) AddChip(label, text string) bool {
	if e.ReadOnly {
		return false
	}
	if e.size()-e.selectedBytes()+len(text) > e.maxBytes() {
		e.notice = "The text is too long to add more."
		return false
	}
	r := e.addChip(Chip{Label: label, Text: text})
	var buf [4]byte
	return e.put(string(buf[:utf8.EncodeRune(buf[:], r)]), true)
}

// ExpandChip turns the chip before the caret back into text it holds, as one
// undo step. It reports whether there was a chip to expand.
func (e *TextEdit) ExpandChip() bool {
	if e.caret == 0 || e.ReadOnly {
		return false
	}
	r, size := utf8.DecodeLastRuneInString(e.text[:e.caret])
	if !isChip(r) {
		return false
	}
	t := e.clean(e.chips[r-chipBase].Text)
	pos := e.caret - size
	e.replace(pos, size, t, pos+len(t), false)
	return true
}

// Undo takes back the last edit. It reports whether there was one.
func (e *TextEdit) Undo() bool {
	n := len(e.undo)
	if n == 0 {
		return false
	}
	ed := e.undo[n-1]
	e.undo = e.undo[:n-1]
	e.undoSize -= ed.size()
	e.text = e.text[:ed.pos] + ed.del + e.text[ed.pos+len(ed.ins):]
	e.tver++
	e.caret, e.sel, e.goalOK = e.snap(ed.before), false, false
	if ed.selected && ed.del != "" {
		e.anchor, e.sel = ed.pos, true
		if e.caret == ed.pos {
			e.anchor = ed.pos + len(ed.del)
		}
	}
	ed.typing = false
	e.redo = append(e.redo, ed)
	e.joinTyping = false
	e.notice = ""
	e.ver++
	return true
}

// Redo does again the last edit Undo took back. It reports whether there
// was one.
func (e *TextEdit) Redo() bool {
	n := len(e.redo)
	if n == 0 {
		return false
	}
	ed := e.redo[n-1]
	e.redo = e.redo[:n-1]
	e.text = e.text[:ed.pos] + ed.ins + e.text[ed.pos+len(ed.del):]
	e.tver++
	e.caret, e.sel, e.goalOK = e.snap(ed.after), false, false
	e.undo = append(e.undo, ed)
	e.undoSize += ed.size()
	e.trimUndo()
	e.joinTyping = false
	e.notice = ""
	e.ver++
	return true
}

// CanUndo and CanRedo report whether Undo and Redo have work.
func (e *TextEdit) CanUndo() bool { return len(e.undo) > 0 }
func (e *TextEdit) CanRedo() bool { return len(e.redo) > 0 }

// Key applies one key press, by name as Bubble Tea spells it
// ("ctrl+shift+left"), with the text the key types. The keys:
//
//   - left, right a cluster; alt or ctrl with them, and alt+b, alt+f, a word.
//   - home and super+left to the start of the row; end, ctrl+e and
//     super+right to its end. ctrl+e on a chip expands it instead. With
//     Readline, ctrl+a also goes to the start of the row.
//   - ctrl+home, ctrl+end, super+up and super+down to the ends of the text.
//   - up and down a row, keeping the column. On the first or the last row
//     they return IntentEdgeUp or IntentEdgeDown.
//   - shift with any move selects. ctrl+a (unless Readline), super+a and
//     ctrl+shift+a select all.
//   - backspace and ctrl+h, delete and ctrl+d a cluster. ctrl+w,
//     alt+backspace and ctrl+backspace the word before; alt+d, alt+delete
//     and ctrl+delete the word after. ctrl+u to the start of the line, ctrl+k
//     to its end.
//   - ctrl+z, ctrl+_ and super+z undo; ctrl+shift+z, ctrl+y, alt+z and
//     super+shift+z redo.
//   - ctrl+c, ctrl+shift+c, super+c and ctrl+insert copy the selection;
//     ctrl+x, super+x and shift+delete cut it. With nothing selected ctrl+c
//     is not handled, so the host can use it.
//   - ctrl+v, ctrl+shift+v, super+v and shift+insert return IntentPaste.
//   - ctrl+j, shift+enter, alt+enter and ctrl+enter type a line break,
//     unless SingleLine.
//   - space and any key with text and no ctrl, alt or super type.
//
// enter, esc and tab are never handled: they belong to the component.
func (e *TextEdit) Key(key, text string) Result {
	mods, base := splitKey(key)
	e.vert = false
	shift := mods&modShift != 0
	plain := mods &^ modShift
	if to, edge, ok := e.motion(key, base, plain, shift); ok {
		if edge != IntentNone {
			return Result{Handled: true, Intent: edge}
		}
		if shift {
			e.extendTo(to)
		} else {
			if lo, hi, sel := e.Selection(); sel && plain == 0 && (base == "left" || base == "right") {
				to = lo
				if base == "right" {
					to = hi
				}
			}
			e.moveTo(to)
		}
		return Result{Handled: true}
	}
	_, _, hasSel := e.Selection()
	if e.ReadOnly {
		return e.readOnlyKey(key, hasSel)
	}
	switch key {
	case "ctrl+a", "super+a", "ctrl+shift+a":
		e.SelectAll()
		return Result{Handled: true}
	case "ctrl+c", "ctrl+shift+c", "super+c", "ctrl+insert":
		if !hasSel {
			return Result{Handled: key != "ctrl+c"}
		}
		if e.Secret {
			return Result{Handled: true}
		}
		e.clip = e.SelectedText()
		return Result{Handled: true, Intent: IntentCopy}
	case "ctrl+x", "super+x", "shift+delete":
		if !hasSel || e.Secret {
			return Result{Handled: true}
		}
		e.clip = e.SelectedText()
		e.deleteSelection()
		return Result{Handled: true, Changed: true, Intent: IntentCut}
	case "ctrl+z", "ctrl+_", "super+z":
		return Result{Handled: true, Changed: e.Undo()}
	case "ctrl+shift+z", "ctrl+y", "alt+z", "super+shift+z":
		return Result{Handled: true, Changed: e.Redo()}
	case "ctrl+v", "ctrl+shift+v", "super+v", "shift+insert":
		return Result{Handled: true, Intent: IntentPaste}
	case "backspace", "ctrl+h", "shift+backspace":
		if hasSel {
			return e.changed(e.deleteSelection())
		}
		return e.changed(e.deleteTo(e.prev(e.caret)))
	case "delete", "ctrl+d":
		if hasSel {
			return e.changed(e.deleteSelection())
		}
		return e.changed(e.deleteTo(e.next(e.caret)))
	case "ctrl+w", "alt+backspace", "ctrl+backspace":
		if hasSel {
			return e.changed(e.deleteSelection())
		}
		return e.changed(e.deleteTo(e.wordLeft(e.caret)))
	case "alt+d", "alt+delete", "ctrl+delete":
		if hasSel {
			return e.changed(e.deleteSelection())
		}
		return e.changed(e.deleteTo(e.wordRight(e.caret)))
	case "ctrl+u":
		to := e.logicalStart(e.caret)
		if to == e.caret {
			to = e.prev(e.caret)
		}
		e.sel = false
		return e.changed(e.deleteTo(to))
	case "ctrl+k":
		to := e.logicalEnd(e.caret)
		if to == e.caret {
			to = e.next(e.caret)
		}
		e.sel = false
		return e.changed(e.deleteTo(to))
	case "ctrl+j", "shift+enter", "alt+enter", "ctrl+enter", "ctrl+alt+j":
		if e.SingleLine {
			return Result{}
		}
		return e.changed(e.put("\n", true))
	case "space", "shift+space":
		return e.changed(e.put(" ", true))
	case "enter", "esc", "escape", "tab", "shift+tab":
		return Result{}
	}
	if plain&^modShift == 0 && text != "" {
		t := e.clean(text)
		if t == "" {
			return Result{Handled: true}
		}
		return e.changed(e.put(t, true))
	}
	if plain == 0 && len(base) == 1 && base[0] > ' ' && base[0] < 0x7f {
		b := base
		if shift {
			b = strings.ToUpper(b)
		}
		return e.changed(e.put(b, true))
	}
	return Result{}
}

func (e *TextEdit) changed(ok bool) Result { return Result{Handled: true, Changed: ok} }

func (e *TextEdit) readOnlyKey(key string, hasSel bool) Result {
	switch key {
	case "ctrl+a", "super+a", "ctrl+shift+a":
		e.SelectAll()
		return Result{Handled: true}
	case "ctrl+c", "ctrl+shift+c", "super+c", "ctrl+insert":
		if !hasSel {
			return Result{Handled: key != "ctrl+c"}
		}
		if e.Secret {
			return Result{Handled: true}
		}
		e.clip = e.SelectedText()
		return Result{Handled: true, Intent: IntentCopy}
	}
	return Result{}
}

func (e *TextEdit) motion(key, base string, mods keyMods, shift bool) (to int, edge Intent, ok bool) {
	word := mods != 0 && mods&^(modAlt|modCtrl|modMeta) == 0
	c := e.caret
	switch {
	case base == "left" && mods == 0:
		return e.prev(c), 0, true
	case base == "right" && mods == 0:
		return e.next(c), 0, true
	case base == "left" && word:
		return e.wordLeft(c), 0, true
	case base == "right" && word:
		return e.wordRight(c), 0, true
	case !shift && key == "alt+b":
		return e.wordLeft(c), 0, true
	case !shift && key == "alt+f":
		return e.wordRight(c), 0, true
	case base == "home" && mods == 0, base == "left" && mods == modSuper, e.Readline && key == "ctrl+a":
		return e.rowStart(c), 0, true
	case !shift && key == "ctrl+e":
		if e.ExpandChip() {
			return e.caret, 0, true
		}
		return e.rowEnd(c), 0, true
	case base == "end" && mods == 0, base == "right" && mods == modSuper:
		return e.rowEnd(c), 0, true
	case base == "home" && mods == modCtrl, base == "up" && mods == modSuper:
		return 0, 0, true
	case base == "end" && mods == modCtrl, base == "down" && mods == modSuper:
		return len(e.text), 0, true
	case (base == "up" || base == "down") && mods == 0:
		d := -1
		if base == "down" {
			d = 1
		}
		to, at := e.vertical(d)
		if !at {
			if shift {
				if d < 0 {
					return 0, 0, true
				}
				return len(e.text), 0, true
			}
			if d < 0 {
				return c, IntentEdgeUp, true
			}
			return c, IntentEdgeDown, true
		}
		return to, 0, true
	}
	return 0, 0, false
}

// PointAt is the byte offset nearest to row and column of the laid out text
// (Rows at the width given to SetWidth). A row past the ends clamps.
func (e *TextEdit) PointAt(row, col int) int {
	rows := e.Rows()
	row = min(max(row, 0), len(rows)-1)
	return e.indexAt(rows[row], max(col, 0))
}

// Click places the caret at row and column, as a mouse press there does.
// count is the press count: 2 selects the word under it and 3 its line (in
// a SingleLine editor, the whole text). With shift the selection runs from
// where it was to there. A Drag after the press grows the selection by the
// same unit: a character, a word or a line.
func (e *TextEdit) Click(row, col, count int, shift bool) {
	i := e.PointAt(row, col)
	e.goalOK = false
	e.joinTyping = false
	e.unit = uint8(min(max(count, 1), 3))
	switch {
	case count >= 3:
		e.anchor, e.caret = e.logicalStart(i), e.logicalEnd(i)
		e.sel = true
	case count == 2:
		e.anchor, e.caret = e.wordAround(i)
		e.sel = true
	case shift:
		if !e.sel {
			e.anchor, e.sel = e.caret, true
		}
		e.caret = i
	default:
		e.caret, e.sel = i, false
	}
	e.drag = e.caret
	if e.sel {
		e.drag = e.anchor
	}
	e.span = [2]int{min(e.anchor, e.caret), max(e.anchor, e.caret)}
	if !e.sel {
		e.span = [2]int{e.caret, e.caret}
	}
	e.ver++
}

// Drag moves the caret to row and column while the button is held, selecting
// from where the press landed. After a double click it selects whole words,
// and after a triple click whole lines, keeping the first word or line.
func (e *TextEdit) Drag(row, col int) {
	i := e.PointAt(row, col)
	var lo, hi int
	switch e.unit {
	case 2:
		lo, hi = e.wordAround(i)
	case 3:
		lo, hi = e.logicalStart(i), e.logicalEnd(i)
	default:
		e.anchor, e.caret, e.sel = e.drag, i, e.drag != i
		e.goalOK = false
		e.joinTyping = false
		e.ver++
		return
	}
	if lo < e.span[0] {
		e.anchor, e.caret = e.span[1], lo
	} else {
		e.anchor, e.caret = e.span[0], max(hi, e.span[1])
	}
	e.sel = e.anchor != e.caret
	e.goalOK = false
	e.joinTyping = false
	e.ver++
}

// SetWidth sets the width the text wraps at, for Rows, up and down, and home
// and end. Zero or less, or a SingleLine editor, never wraps.
func (e *TextEdit) SetWidth(w int) {
	if w != e.width {
		e.width = w
		e.rowsAt = 0
	}
}

// Glyphs is the text as grapheme clusters. The slice is reused: it is valid
// until the next edit.
func (e *TextEdit) Glyphs() []Glyph {
	if e.glyphAt == e.tver+1 {
		return e.glyphs
	}
	gs := e.glyphs[:0]
	s := e.text
	for i := 0; i < len(s); {
		c := s[i]
		g := Glyph{Off: uint32(i)}
		size := 1
		switch {
		case c == '\n':
			g.Kind = GlyphNewline
		case c == '\t':
			g.Kind, g.W = GlyphTab, TabWidth
		case c == ' ':
			g.Kind, g.W = GlyphSpace, 1
		case c < 0x80 && (i+1 == len(s) || s[i+1] < 0x80):
			g.W = 1
			if !isWordByte(c) {
				g.Kind = GlyphPunct
			}
		default:
			r, rs := utf8.DecodeRuneInString(s[i:])
			if isChip(r) {
				size = rs
				g.Kind, g.W = GlyphChip, uint16(e.chips[r-chipBase].W)
				break
			}
			n, w, _ := cellstr.Next(s[i:])
			size = max(n, 1)
			g.W = uint16(w)
			switch {
			case unicode.IsSpace(r):
				g.Kind, g.W = GlyphSpace, max(g.W, 1)
			case !isWordRune(r):
				g.Kind = GlyphPunct
			}
		}
		gs = append(gs, g)
		i += size
	}
	e.glyphs, e.glyphAt = gs, e.tver+1
	return gs
}

// Rows lays the text out at the width given to SetWidth, wrapping at a blank
// where it can. The slice is reused: it is valid until the next edit.
func (e *TextEdit) Rows() []Row {
	width := e.width
	if e.SingleLine || width <= 0 {
		width = 1 << 30
	}
	if e.rowsAt == e.tver+1 && e.rowsW == width {
		return e.rows
	}
	gs := e.Glyphs()
	rows := e.rows[:0]
	start, w, brk := 0, 0, -1
	for i := 0; i < len(gs); {
		g := gs[i]
		if g.Kind == GlyphNewline {
			rows = append(rows, Row{Start: start, End: i})
			start, w, brk = i+1, 0, -1
			i++
			continue
		}
		cw := min(int(g.W), width)
		if w+cw > width && i > start {
			if brk > start {
				rows = append(rows, Row{Start: start, End: brk, Soft: true})
				w = 0
				for _, k := range gs[brk:i] {
					w += min(int(k.W), width)
				}
				start = brk
			} else {
				rows = append(rows, Row{Start: start, End: i, Soft: true})
				start, w = i, 0
			}
			brk = -1
			continue
		}
		w += cw
		if g.Kind.blank() {
			brk = i + 1
		}
		i++
	}
	rows = append(rows, Row{Start: start, End: len(gs)})
	e.rows, e.rowsAt, e.rowsW = rows, e.tver+1, width
	return rows
}

// CaretRow is the row and column of the caret in Rows.
func (e *TextEdit) CaretRow() (row, col int) {
	rows := e.Rows()
	gi := e.glyphIndex(e.caret)
	row = rowOf(rows, gi)
	return row, e.colOf(rows[row], gi)
}

// RowOf is the row holding byte offset i.
func (e *TextEdit) RowOf(i int) int { return rowOf(e.Rows(), e.glyphIndex(i)) }

// Offset is the byte offset of glyph gi; the length of the text past the
// last glyph.
func (e *TextEdit) Offset(gi int) int {
	gs := e.Glyphs()
	if gi >= len(gs) {
		return len(e.text)
	}
	return int(gs[gi].Off)
}

func rowOf(rows []Row, gi int) int {
	return max(sort.Search(len(rows), func(r int) bool { return rows[r].Start > gi })-1, 0)
}

func (e *TextEdit) colOf(r Row, gi int) int {
	gs := e.Glyphs()
	col := 0
	for _, g := range gs[r.Start:min(gi, r.End)] {
		col += int(g.W)
	}
	return col
}

func (e *TextEdit) indexAt(r Row, col int) int {
	gs := e.Glyphs()
	last := r.End
	if r.Soft && last > r.Start {
		last--
	}
	w := 0
	for i := r.Start; i < last; i++ {
		cw := int(gs[i].W)
		if w+cw > col {
			if col-w > w+cw-col {
				return e.Offset(i + 1)
			}
			return e.Offset(i)
		}
		w += cw
	}
	return e.Offset(last)
}

func (e *TextEdit) glyphIndex(off int) int {
	gs := e.Glyphs()
	return sort.Search(len(gs), func(i int) bool { return int(gs[i].Off) >= off })
}

func (e *TextEdit) vertical(d int) (int, bool) {
	rows := e.Rows()
	gi := e.glyphIndex(e.caret)
	r := rowOf(rows, gi)
	if !e.goalOK {
		e.goal, e.goalOK = e.colOf(rows[r], gi), true
	}
	t := r + d
	if t < 0 || t >= len(rows) {
		return e.caret, false
	}
	e.vert = true
	return e.indexAt(rows[t], e.goal), true
}

func (e *TextEdit) rowStart(i int) int {
	rows := e.Rows()
	return e.Offset(rows[rowOf(rows, e.glyphIndex(i))].Start)
}

func (e *TextEdit) rowEnd(i int) int {
	rows := e.Rows()
	r := rows[rowOf(rows, e.glyphIndex(i))]
	if r.Soft && r.End > r.Start {
		return e.Offset(r.End - 1)
	}
	return e.Offset(r.End)
}

func (e *TextEdit) logicalStart(i int) int {
	if j := strings.LastIndexByte(e.text[:i], '\n'); j >= 0 {
		return j + 1
	}
	return 0
}

func (e *TextEdit) logicalEnd(i int) int {
	if j := strings.IndexByte(e.text[i:], '\n'); j >= 0 {
		return i + j
	}
	return len(e.text)
}

func (e *TextEdit) prev(i int) int {
	if i <= 0 {
		return 0
	}
	gi := e.glyphIndex(i)
	return e.Offset(max(gi-1, 0))
}

func (e *TextEdit) next(i int) int {
	if i >= len(e.text) {
		return len(e.text)
	}
	gi := e.glyphIndex(i)
	return e.Offset(gi + 1)
}

func (e *TextEdit) snap(i int) int {
	i = min(max(i, 0), len(e.text))
	return e.Offset(e.glyphIndex(i))
}

func (e *TextEdit) isWord(k GlyphKind) bool {
	if e.Words == WordSpace {
		return k == GlyphWord || k == GlyphPunct
	}
	return k == GlyphWord
}

func (e *TextEdit) wordLeft(i int) int {
	if e.Secret {
		return 0
	}
	gs := e.Glyphs()
	g := e.glyphIndex(i)
	for g > 0 && !e.isWord(gs[g-1].Kind) && gs[g-1].Kind != GlyphChip {
		g--
	}
	if g > 0 && gs[g-1].Kind == GlyphChip {
		return e.Offset(g - 1)
	}
	for g > 0 && e.isWord(gs[g-1].Kind) {
		g--
	}
	return e.Offset(g)
}

func (e *TextEdit) wordRight(i int) int {
	if e.Secret {
		return len(e.text)
	}
	gs := e.Glyphs()
	g := e.glyphIndex(i)
	n := len(gs)
	for g < n && !e.isWord(gs[g].Kind) && gs[g].Kind != GlyphChip {
		g++
	}
	if g < n && gs[g].Kind == GlyphChip {
		return e.Offset(g + 1)
	}
	for g < n && e.isWord(gs[g].Kind) {
		g++
	}
	return e.Offset(g)
}

func (e *TextEdit) wordAround(i int) (lo, hi int) {
	gs := e.Glyphs()
	n := len(gs)
	if n == 0 {
		return 0, 0
	}
	g := min(e.glyphIndex(i), n-1)
	k := gs[g].Kind
	if k == GlyphChip || k == GlyphNewline {
		return e.Offset(g), e.Offset(g + 1)
	}
	same := func(o GlyphKind) bool {
		if o == GlyphChip || o == GlyphNewline {
			return false
		}
		if e.isWord(k) {
			return e.isWord(o)
		}
		return o == k
	}
	a, b := g, g+1
	for a > 0 && same(gs[a-1].Kind) {
		a--
	}
	for b < n && same(gs[b].Kind) {
		b++
	}
	return e.Offset(a), e.Offset(b)
}

func (e *TextEdit) moveTo(i int) {
	e.caret, e.sel = i, false
	e.joinTyping = false
	if !e.keepGoal() {
		e.goalOK = false
	}
	e.ver++
}

func (e *TextEdit) extendTo(i int) {
	if !e.sel {
		e.anchor, e.sel = e.caret, true
	}
	e.caret = i
	e.joinTyping = false
	if !e.keepGoal() {
		e.goalOK = false
	}
	e.ver++
}

func (e *TextEdit) keepGoal() bool {
	v := e.vert
	e.vert = false
	return v
}

func (e *TextEdit) deleteTo(i int) bool {
	i = min(max(i, 0), len(e.text))
	if i == e.caret {
		return false
	}
	lo, hi := min(i, e.caret), max(i, e.caret)
	e.replace(lo, hi-lo, "", lo, false)
	return true
}

func (e *TextEdit) deleteSelection() bool {
	lo, hi, ok := e.Selection()
	e.sel = false
	if !ok {
		return false
	}
	e.tookSel = true
	e.replace(lo, hi-lo, "", lo, false)
	return true
}

func (e *TextEdit) selectedBytes() int {
	lo, hi, ok := e.Selection()
	if !ok {
		return 0
	}
	return len(expand(e.text[lo:hi], e.chips))
}

func (e *TextEdit) size() int {
	n := len(e.text)
	if len(e.chips) == 0 {
		return n
	}
	for i := 0; i < len(e.text); {
		r, s := utf8.DecodeRuneInString(e.text[i:])
		if isChip(r) {
			n += len(e.chips[r-chipBase].Text) - s
		}
		i += s
	}
	return n
}

func (e *TextEdit) put(s string, typing bool) bool {
	add := len(s)
	if r, _ := utf8.DecodeRuneInString(s); isChip(r) {
		add = len(e.chips[r-chipBase].Text)
	}
	if e.size()-e.selectedBytes()+add > e.maxBytes() {
		e.notice = "The text is too long to add more."
		return false
	}
	lo, hi, ok := e.Selection()
	if !ok {
		lo, hi = e.caret, e.caret
	}
	e.sel = false
	e.tookSel = ok
	e.replace(lo, hi-lo, s, lo+len(s), typing && !ok && !isChipString(s))
	return true
}

func (e *TextEdit) replace(pos, n int, ins string, after int, typing bool) {
	del := e.text[pos : pos+n]
	before := e.caret
	selected := e.tookSel
	e.tookSel = false
	e.text = e.text[:pos] + ins + e.text[pos+n:]
	e.tver++
	after = e.snap(after)
	e.caret = after
	e.sel = false
	e.goalOK = false
	e.notice = ""
	e.ver++
	if nu := len(e.undo); typing && e.joinTyping && nu > 0 && n == 0 {
		last := &e.undo[nu-1]
		space := ins == " " || ins == "\n"
		lastSpace := strings.HasSuffix(last.ins, " ") || strings.HasSuffix(last.ins, "\n")
		if last.typing && last.pos+len(last.ins) == pos && !(space && !lastSpace) {
			last.ins += ins
			last.after = after
			e.undoSize += len(ins)
			e.redo = e.redo[:0]
			e.trimUndo()
			return
		}
	}
	e.undo = append(e.undo, edit{pos: pos, del: del, ins: ins, before: before, after: after, typing: typing, selected: selected})
	e.undoSize += len(del) + len(ins)
	e.redo = e.redo[:0]
	e.joinTyping = typing
	e.trimUndo()
}

func (e *TextEdit) trimUndo() {
	drop := 0
	for len(e.undo)-drop > undoSteps || (e.undoSize > undoBytes && len(e.undo)-drop > 1) {
		e.undoSize -= e.undo[drop].size()
		drop++
	}
	if drop > 0 {
		e.undo = append(e.undo[:0], e.undo[drop:]...)
	}
}

func (e *TextEdit) dropHistory() {
	e.undo, e.redo, e.undoSize, e.joinTyping = e.undo[:0], e.redo[:0], 0, false
}

func (e *TextEdit) maxBytes() int {
	if e.MaxBytes > 0 {
		return e.MaxBytes
	}
	return DefaultMaxBytes
}

func (e *TextEdit) addChip(c Chip) rune {
	c.W = cellstr.Width(c.Label) + 2
	if len(e.chips) >= chipMax {
		e.chips = e.chips[:0]
	}
	e.chips = append(e.chips, c)
	return rune(chipBase + len(e.chips) - 1)
}

func (e *TextEdit) nextChipNumber() int {
	n := 0
	for i := 0; i < len(e.text); {
		r, s := utf8.DecodeRuneInString(e.text[i:])
		if isChip(r) {
			n++
		}
		i += s
	}
	return n + 1
}

func (e *TextEdit) clean(s string) string { return Clean(s, e.SingleLine) }

// Clean is the cleaning a TextEdit does to typed and pasted text: CR and CRLF
// become LF, escape sequences and control characters other than tab and LF
// are dropped, and in a one-line field tabs and line breaks become spaces.
func Clean(s string, oneLine bool) string {
	if !utf8.ValidString(s) {
		s = strings.ToValidUTF8(s, "")
	}
	ok := true
	for i := 0; i < len(s); i++ {
		c := s[i]
		if c < 0x20 && c != '\t' && c != '\n' || c == 0x7f || c >= 0x80 {
			ok = false
			break
		}
		if oneLine && (c == '\n' || c == '\t') {
			ok = false
			break
		}
	}
	if ok {
		return s
	}
	var b strings.Builder
	b.Grow(len(s))
	for i := 0; i < len(s); {
		c := s[i]
		switch {
		case c == '\r':
			b.WriteByte(nl(oneLine))
			if i+1 < len(s) && s[i+1] == '\n' {
				i++
			}
			i++
			continue
		case c == '\n' || c == '\t':
			if oneLine {
				b.WriteByte(' ')
			} else {
				b.WriteByte(c)
			}
			i++
			continue
		}
		size, _, kind := cellstr.Next(s[i:])
		size = max(size, 1)
		if kind == cellstr.Text {
			r, rs := utf8.DecodeRuneInString(s[i:])
			if !isChip(r) && !(r == utf8.RuneError && rs == 1) && !(r >= 0x80 && r < 0xa0) {
				b.WriteString(dropChipRunes(s[i : i+size]))
			}
		}
		i += size
	}
	return b.String()
}

func nl(oneLine bool) byte {
	if oneLine {
		return ' '
	}
	return '\n'
}

func dropChipRunes(s string) string {
	return strings.Map(func(r rune) rune {
		if isChip(r) {
			return -1
		}
		return r
	}, s)
}

func isChip(r rune) bool { return r >= chipBase && r < chipBase+chipMax }

func isChipString(s string) bool {
	r, n := utf8.DecodeRuneInString(s)
	return n == len(s) && isChip(r)
}

func expand(s string, chips []Chip) string {
	if len(chips) == 0 {
		return s
	}
	var b strings.Builder
	for i := 0; i < len(s); {
		r, size := utf8.DecodeRuneInString(s[i:])
		if isChip(r) && int(r-chipBase) < len(chips) {
			b.WriteString(chips[r-chipBase].Text)
		} else {
			b.WriteString(s[i : i+size])
		}
		i += size
	}
	return b.String()
}

func snapBack(s string, n int) int {
	for n > 0 && n < len(s) && !utf8.RuneStart(s[n]) {
		n--
	}
	return n
}

func measure(text string) (lines, chars int) {
	body := strings.TrimRight(text, "\n")
	return strings.Count(body, "\n") + 1, utf8.RuneCountInString(text)
}

func thousands(n int) string {
	s := strconv.Itoa(n)
	if len(s) <= 3 {
		return s
	}
	var b strings.Builder
	lead := len(s) % 3
	if lead > 0 {
		b.WriteString(s[:lead])
	}
	for i := lead; i < len(s); i += 3 {
		if b.Len() > 0 {
			b.WriteByte(',')
		}
		b.WriteString(s[i : i+3])
	}
	return b.String()
}

func isWordByte(c byte) bool {
	return c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c == '_'
}

func isWordRune(r rune) bool {
	return unicode.IsLetter(r) || unicode.IsDigit(r) || unicode.IsMark(r) || r == '_'
}

type keyMods uint8

const (
	modShift keyMods = 1 << iota
	modCtrl
	modAlt
	modSuper
	modMeta
	modHyper
)

func splitKey(key string) (keyMods, string) {
	var m keyMods
	for {
		i := strings.IndexByte(key, '+')
		if i <= 0 || i == len(key)-1 {
			return m, key
		}
		switch key[:i] {
		case "shift":
			m |= modShift
		case "ctrl":
			m |= modCtrl
		case "alt":
			m |= modAlt
		case "super":
			m |= modSuper
		case "meta":
			m |= modMeta
		case "hyper":
			m |= modHyper
		default:
			return m, key
		}
		key = key[i+1:]
	}
}
