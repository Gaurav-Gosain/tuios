package scrollback

import (
	"strings"

	"github.com/Gaurav-Gosain/tuios/internal/textedit"
)

// BrowserMode selects what the browser displays.
type BrowserMode int

const (
	// ModeCommands shows command/output blocks.
	ModeCommands BrowserMode = iota
	// ModeJSON shows extracted JSON fragments.
	ModeJSON
	// ModePaths shows extracted file paths and URLs.
	ModePaths
)

// Browser holds the state for the scrollback browser overlay.
type Browser struct {
	Blocks        []CommandBlock
	FilteredIdx   []int // indices into Blocks matching search
	SelectedIdx   int   // cursor in filtered list
	ScrollOffset  int   // left pane scroll
	PreviewScroll int   // right pane scroll

	Mode BrowserMode
	// Search is the list's search text, with its caret.
	Search       textedit.Line
	SearchActive bool
	MultiSelect  map[int]bool // selected block indices (for multi-yank)

	// Diagnostic info (displayed in header)
	ParseMethod string // "osc133" or "regex"
	MarkerCount int    // number of OSC 133 markers found

	// Extracted content for JSON/Paths modes
	JSONBlocks    []JSONBlock
	PathBlocks    []PathBlock
	FilteredJSON  []int
	FilteredPaths []int

	// OutputMode says the keyboard is in the output pane, where the client
	// runs copy mode over the output.
	OutputMode     bool
	LastPaneHeight int // set by renderer, used for page movement

	// Help overlay
	ShowHelp bool // show keybinding help modal

	// Layout geometry populated each render for mouse input mapping.
	LayoutLeftW  int // left pane width
	LayoutRightW int // right pane width
	LayoutPaneH  int // pane height (rows)

	list           []string
	listMode       BrowserMode
	listed         bool
	widest         int
	jsonExtracted  bool
	pathsExtracted bool
}

// NewBrowser creates a browser from parsed command blocks.
func NewBrowser(blocks []CommandBlock) *Browser {
	b := &Browser{
		Blocks:      blocks,
		MultiSelect: make(map[int]bool),
	}
	b.rebuildFiltered()
	return b
}

func (b *Browser) combinedOutput() string {
	var allOutput strings.Builder
	for _, block := range b.Blocks {
		if block.Output != "" {
			allOutput.WriteString(block.Output)
			allOutput.WriteByte('\n')
		}
	}
	return allOutput.String()
}

func (b *Browser) ensureJSON() {
	if b.jsonExtracted {
		return
	}
	b.jsonExtracted = true
	b.JSONBlocks = ExtractJSON(b.combinedOutput())
	b.rebuildFilteredJSON()
}

func (b *Browser) ensurePaths() {
	if b.pathsExtracted {
		return
	}
	b.pathsExtracted = true
	b.PathBlocks = ExtractPaths(b.combinedOutput())
	b.rebuildFilteredPaths()
}

func (b *Browser) ensureModeContent() {
	switch b.Mode {
	case ModeJSON:
		b.ensureJSON()
	case ModePaths:
		b.ensurePaths()
	}
}

func (b *Browser) rebuildFiltered() {
	b.FilteredIdx = b.FilteredIdx[:0]
	for i, block := range b.Blocks {
		if b.Search.String() == "" || containsFold(block.Command, b.Search.String()) || containsFold(block.Output, b.Search.String()) {
			b.FilteredIdx = append(b.FilteredIdx, i)
		}
	}
	b.clampSelection()
}

func (b *Browser) rebuildFilteredJSON() {
	b.FilteredJSON = b.FilteredJSON[:0]
	for i, jb := range b.JSONBlocks {
		if b.Search.String() == "" || containsFold(jb.Pretty, b.Search.String()) || containsFold(jb.Raw, b.Search.String()) {
			b.FilteredJSON = append(b.FilteredJSON, i)
		}
	}
}

func (b *Browser) rebuildFilteredPaths() {
	b.FilteredPaths = b.FilteredPaths[:0]
	for i, pb := range b.PathBlocks {
		if b.Search.String() == "" || containsFold(pb.Raw, b.Search.String()) || containsFold(pb.Path, b.Search.String()) {
			b.FilteredPaths = append(b.FilteredPaths, i)
		}
	}
}

// List returns the rows of the list in the current mode, and the columns of
// the widest one, as width counts them. Both are kept until the search or the
// mode changes. The caller must not change the rows.
func (b *Browser) List(width func(string) int) (rows []string, widest int) {
	b.ensureModeContent()
	if b.listed && b.listMode == b.Mode {
		return b.list, b.widest
	}
	b.list, b.listMode, b.listed, b.widest = make([]string, 0, b.filteredCount()), b.Mode, true, 0
	switch b.Mode {
	case ModeCommands:
		for _, idx := range b.FilteredIdx {
			b.list = append(b.list, b.Blocks[idx].Command)
		}
	case ModeJSON:
		for _, idx := range b.FilteredJSON {
			first, _, _ := strings.Cut(b.JSONBlocks[idx].Raw, "\n")
			b.list = append(b.list, b.JSONBlocks[idx].Name+": "+first)
		}
	case ModePaths:
		for _, idx := range b.FilteredPaths {
			b.list = append(b.list, b.PathBlocks[idx].Raw)
		}
	}
	for i, row := range b.list {
		b.list[i] = strings.ReplaceAll(row, "\n", " ")
		b.widest = max(b.widest, width(b.list[i]))
	}
	return b.list, b.widest
}

func (b *Browser) clampSelection() {
	count := b.filteredCount()
	if count == 0 {
		b.SelectedIdx = 0
		return
	}
	if b.SelectedIdx >= count {
		b.SelectedIdx = count - 1
	}
	if b.SelectedIdx < 0 {
		b.SelectedIdx = 0
	}
}

func (b *Browser) filteredCount() int {
	switch b.Mode {
	case ModeJSON:
		b.ensureJSON()
		return len(b.FilteredJSON)
	case ModePaths:
		b.ensurePaths()
		return len(b.FilteredPaths)
	default:
		return len(b.FilteredIdx)
	}
}

// Next moves the cursor down.
func (b *Browser) Next() {
	if b.SelectedIdx < b.filteredCount()-1 {
		b.SelectedIdx++
	}
	b.PreviewScroll = 0
}

// Prev moves the cursor up.
func (b *Browser) Prev() {
	if b.SelectedIdx > 0 {
		b.SelectedIdx--
	}
	b.PreviewScroll = 0
}

// PageDown moves the cursor down by a page.
func (b *Browser) PageDown(pageSize int) {
	b.SelectedIdx += pageSize
	b.clampSelection()
	b.PreviewScroll = 0
}

// PageUp moves the cursor up by a page.
func (b *Browser) PageUp(pageSize int) {
	b.SelectedIdx -= pageSize
	b.clampSelection()
	b.PreviewScroll = 0
}

// ScrollPreviewDown scrolls the preview pane down.
func (b *Browser) ScrollPreviewDown() {
	b.PreviewScroll++
}

// ScrollPreviewUp scrolls the preview pane up.
func (b *Browser) ScrollPreviewUp() {
	if b.PreviewScroll > 0 {
		b.PreviewScroll--
	}
}

// ToggleSelect toggles multi-selection on the current item.
func (b *Browser) ToggleSelect() {
	if b.filteredCount() == 0 {
		return
	}
	idx := b.selectedRealIdx()
	if idx < 0 {
		return
	}
	if b.MultiSelect[idx] {
		delete(b.MultiSelect, idx)
	} else {
		b.MultiSelect[idx] = true
	}
}

// SearchKey applies one key press to the search line (textedit.Line): the
// caret, the word keys, ctrl+u and the text the key types. It reports whether
// the key was the line's.
func (b *Browser) SearchKey(key, text string) bool {
	changed, consumed := b.Search.Edit(key, text, textedit.LineOpts{AllowClear: true})
	if changed {
		b.refilter()
	}
	return consumed
}

// SearchPaste types s at the search line's caret.
func (b *Browser) SearchPaste(s string) {
	if b.Search.Insert(s) {
		b.refilter()
	}
}

func (b *Browser) refilter() {
	b.listed = false
	b.rebuildFiltered()
	if b.jsonExtracted {
		b.rebuildFilteredJSON()
	}
	if b.pathsExtracted {
		b.rebuildFilteredPaths()
	}
}

// CycleMode cycles through browser modes.
func (b *Browser) CycleMode() {
	b.Mode = (b.Mode + 1) % 3
	b.ensureModeContent()
	b.SelectedIdx = 0
	b.PreviewScroll = 0
	b.ScrollOffset = 0
}

// SetMode switches to a specific mode.
func (b *Browser) SetMode(mode BrowserMode) {
	b.Mode = mode
	b.ensureModeContent()
	b.SelectedIdx = 0
	b.PreviewScroll = 0
	b.ScrollOffset = 0
}

// SelectedCommand returns the currently selected command block, or nil.
func (b *Browser) SelectedCommand() *CommandBlock {
	if b.Mode != ModeCommands || len(b.FilteredIdx) == 0 || b.SelectedIdx >= len(b.FilteredIdx) {
		return nil
	}
	return &b.Blocks[b.FilteredIdx[b.SelectedIdx]]
}

// SelectedJSON returns the currently selected JSON block, or nil.
func (b *Browser) SelectedJSON() *JSONBlock {
	if b.Mode != ModeJSON {
		return nil
	}
	b.ensureJSON()
	if len(b.FilteredJSON) == 0 || b.SelectedIdx >= len(b.FilteredJSON) {
		return nil
	}
	return &b.JSONBlocks[b.FilteredJSON[b.SelectedIdx]]
}

// SelectedPath returns the currently selected path block, or nil.
func (b *Browser) SelectedPath() *PathBlock {
	if b.Mode != ModePaths {
		return nil
	}
	b.ensurePaths()
	if len(b.FilteredPaths) == 0 || b.SelectedIdx >= len(b.FilteredPaths) {
		return nil
	}
	return &b.PathBlocks[b.FilteredPaths[b.SelectedIdx]]
}

// SelectedText returns the copyable text for the current selection.
func (b *Browser) SelectedText() string {
	switch b.Mode {
	case ModeCommands:
		if cmd := b.SelectedCommand(); cmd != nil {
			return cmd.Output
		}
	case ModeJSON:
		if jb := b.SelectedJSON(); jb != nil {
			return jb.Pretty
		}
	case ModePaths:
		if pb := b.SelectedPath(); pb != nil {
			return pb.Raw
		}
	}
	return ""
}

// SelectedStyledText returns the ANSI-styled output for the current selection.
func (b *Browser) SelectedStyledText() string {
	if b.Mode != ModeCommands {
		return b.SelectedText()
	}
	if cmd := b.SelectedCommand(); cmd != nil {
		if cmd.StyledOutput != "" {
			return cmd.StyledOutput
		}
		return cmd.Output
	}
	return ""
}

// SelectedCommandText returns the command string for paste-back.
func (b *Browser) SelectedCommandText() string {
	switch b.Mode {
	case ModeCommands:
		if cmd := b.SelectedCommand(); cmd != nil {
			return cmd.Command
		}
	case ModeJSON:
		if jb := b.SelectedJSON(); jb != nil {
			return jb.Raw
		}
	case ModePaths:
		if pb := b.SelectedPath(); pb != nil {
			return pb.Path
		}
	}
	return ""
}

func (b *Browser) selectedRealIdx() int {
	switch b.Mode {
	case ModeJSON:
		if b.SelectedIdx < len(b.FilteredJSON) {
			return b.FilteredJSON[b.SelectedIdx]
		}
	case ModePaths:
		if b.SelectedIdx < len(b.FilteredPaths) {
			return b.FilteredPaths[b.SelectedIdx]
		}
	default:
		if b.SelectedIdx < len(b.FilteredIdx) {
			return b.FilteredIdx[b.SelectedIdx]
		}
	}
	return -1
}

func containsFold(text, query string) bool {
	return strings.Contains(strings.ToLower(text), strings.ToLower(query))
}
