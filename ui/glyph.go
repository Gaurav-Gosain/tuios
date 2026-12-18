package ui

// Glyphs are the characters parts draw with. NerdGlyphs needs a Nerd Font;
// ASCIIGlyphs draws with plain characters and the block elements most fonts
// have.
type Glyphs struct {
	// LipTop and LipBottom are the half blocks above and below a surface.
	LipTop, LipBottom rune
	// CapL and CapR are the round ends of a pill.
	CapL, CapR rune
	// Bar is the focus bar at the left edge of a selected row.
	Bar rune
	// Dot is a status mark.
	Dot rune
	// Rule is a hairline separator.
	Rule rune
	// Thin and Half are a progress bar and its half end.
	Thin, Half rune
	// Caret is a text caret drawn as a glyph.
	Caret    rune
	Ellipsis rune
	// Check and Box are a checked and an empty checkbox.
	Check, Box rune
	// On and Off are a switch.
	On, Off rune
	// Open and Closed are tree chevrons. Expand is the chevron of a select.
	Open, Closed, Expand rune
	// Guide is a tree indent guide.
	Guide rune
	// Spark is a sparkline in eighths, lowest first.
	Spark [8]rune
	// Spinner is the frames of a spinner.
	Spinner []rune
	// Corners and sides of a frame, for the 16-colour look: top left, top
	// right, bottom left, bottom right, horizontal, vertical.
	Frame [6]rune
	// Dismiss is the close mark of a toast or a chip.
	Dismiss rune
	// Folder and File are tree icons.
	Folder, File rune
	// SortUp and SortDown mark the sorted column of a table.
	SortUp, SortDown rune
	// Left and Right are overflow arrows, such as on a tab strip.
	Left, Right rune
	// Thumb is a scrollbar thumb. Grip is a split handle.
	Thumb, Grip rune
	// Search marks a search field.
	Search rune
}

// NerdGlyphs is the glyph set for a Nerd Font.
var NerdGlyphs = Glyphs{
	LipTop: '▄', LipBottom: '▀',
	CapL: '\ue0b6', CapR: '\ue0b4',
	Bar: '▎', Dot: '●', Rule: '─',
	Thin: '━', Half: '╸',
	Caret: '▏', Ellipsis: '…',
	Check: '\U000f0132', Box: '\U000f0131',
	On: '\uf205', Off: '\uf204',
	Open: '\uf078', Closed: '\uf054', Expand: '\uf078',
	Guide:   '│',
	Spark:   [8]rune{'▁', '▂', '▃', '▄', '▅', '▆', '▇', '█'},
	Spinner: []rune{'⠋', '⠙', '⠹', '⠸', '⠼', '⠴', '⠦', '⠧', '⠇', '⠏'},
	Frame:   [6]rune{'╭', '╮', '╰', '╯', '─', '│'},
	Dismiss: '\uf00d',
	Folder:  '\uf07b', File: '\uf15b',
	SortUp: '↑', SortDown: '↓',
	Left: '‹', Right: '›',
	Thumb: '┃', Grip: '┃',
	Search: '\uf002',
}

// ASCIIGlyphs is the glyph set for a font with no Nerd Font icons.
var ASCIIGlyphs = Glyphs{
	LipTop: '▄', LipBottom: '▀',
	CapL: ' ', CapR: ' ',
	Bar: '▌', Dot: '*', Rule: '-',
	Thin: '-', Half: '-',
	Caret: '|', Ellipsis: '~',
	Check: 'x', Box: ' ',
	On: '1', Off: '0',
	Open: 'v', Closed: '>', Expand: 'v',
	Guide:   '|',
	Spark:   [8]rune{'_', '_', '.', '.', '-', '-', '=', '#'},
	Spinner: []rune{'|', '/', '-', '\\'},
	Frame:   [6]rune{'+', '+', '+', '+', '-', '|'},
	Dismiss: 'x',
	Folder:  '+', File: '-',
	SortUp: '^', SortDown: 'v',
	Left: '<', Right: '>',
	Thumb: '#', Grip: '|',
	Search: '/',
}
