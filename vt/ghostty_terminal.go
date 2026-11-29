//go:build ghostty

package vt

import (
	"image/color"
	"io"
	"sync"
	"sync/atomic"
	"time"

	uv "github.com/charmbracelet/ultraviolet"
	gh "go.mitchellh.com/libghostty"
)

// GhosttyTerminal implements Terminal on top of libghostty-vt. libghostty
// owns parsing and grid state; this type owns what tuios needs beyond that:
// a uv-typed shadow of the viewport kept fresh from the render state's dirty
// rows, the graphics passthrough pipeline (kitty, sixel), and the handful of
// states the library keeps but does not expose (charsets, scroll region,
// kitty keyboard stack).
//
// Locking: mu serializes every libghostty call and all shadow state. Getters
// that callers use without external serialization read atomic caches, the
// same contract the pure emulator offers. vt.Callbacks are invoked after mu
// is released, so a handler may call back into the terminal.
type GhosttyTerminal struct {
	mu   sync.Mutex
	term *gh.Terminal
	rs   *gh.RenderState
	ri   *gh.RenderStateRowIterator
	rc   *gh.RenderStateRowCells

	scanner *ghosttyScanner
	dec     ghosttyCellDecoder

	// Cursor cache, refreshed by syncLocked.
	curX, curY int
	curHidden  bool

	// The shape DECSCUSR asked for, observed by the scanner. libghostty's own
	// CursorStyle() is the SGR pen, not this.
	cursorStyle  CursorStyle
	cursorSteady bool
	cursorStyled bool // see Emulator.CursorStyleSet

	// bufs shadow the two screens in uv cells; bufs[0] is main. active
	// mirrors which one libghostty is drawing to. bufs[1] is nil until the
	// guest first enters the alternate screen (see bufAt), so a pane that
	// never runs a full-screen program does not carry a second grid of
	// 112-byte cells.
	bufs   [2]*grid
	active int
	// gridStale is set by Write and cleared by syncLocked.
	gridStale bool

	width, height    int
	cellW, cellH     int
	scrollbackMax    int
	scrollGeneration uint64 // bumped per write; invalidates scrollback cache
	scrollCache      map[int]uv.Line
	scrollCacheGen   uint64
	// mainSbLen shadows the MAIN screen's history length; the library only
	// reports the active screen's, and the alternate screen has none.
	mainSbLen int
	// modesDirty is set when the scanner sees a sequence that can change a
	// mode refreshCachesLocked caches (SM/RM, DECSET/DECRST, DECSTR, RIS,
	// XTRESTORE) or a restore runs; the caches are re-read only then. The
	// scanner sees every CSI and ESC the library is given, so no other
	// sequence reaches those modes.
	modesDirty bool
	// altHistory is a decoded snapshot switched to the main screen, for
	// history line reads while the alternate screen is active.
	altHistory    *gh.Terminal
	altHistoryGen uint64
	// pendingMainSbClear defers a ClearScrollback issued during the
	// alternate screen until the main screen is next active, where ED 3
	// can reach the primary history.
	pendingMainSbClear bool

	// styleCache maps a libghostty style ID to its uv conversion. Reset
	// when the theme changes, since conversion depends on the theme.
	styleCache map[uint16]uv.Style

	// Theme state, mirroring the pure emulator's resolution rules.
	defaultFg, defaultBg, defaultCur color.Color
	guestFg, guestBg, guestCur       color.Color
	// reportFg and reportBg answer an OSC 10 or 11 query while the guest has
	// not set its own colour. See SetReportColors.
	reportFg, reportBg color.Color
	// reportPal answers an OSC 4 query for a slot nothing else has set. See
	// SetReportColors.
	reportPal      [16]color.Color
	themePal       [16]color.Color
	paletteClaimed bool
	// colors holds guest OSC 4 palette overrides, exactly as the pure
	// emulator keeps them.
	colors [256]color.Color

	pipe *bufPipe

	cb Callbacks
	// cbq holds callback invocations queued while mu was held.
	cbq []func()

	// Shadow state libghostty does not expose.
	charsetIDs   [4]byte
	gl, gr       int
	scrollRegion uv.Rectangle
	// savedCur is what DECSC saved on each screen, main first. The library
	// keeps it where no query reaches, so the scanner reads the cursor as
	// each save goes past (saveCursorShadowLocked).
	savedCur [2]SavedCursor
	// penProtected follows DECSCA on the pen, for savedCur. CursorProtected
	// asks the library instead.
	penProtected bool
	// savedLRMM is the value XTSAVE (CSI ? 69 s) last saved for DECLRMM,
	// which XTRESTORE (CSI ? 69 r) puts back. The library keeps its own
	// copy. This one lets the margin copy follow a restore that turns the
	// mode off, because the hook runs before the library has read the
	// restore and cannot ask it for the result.
	savedLRMM bool
	kittyKbd  *kittyKeyboardState
	// kkpUnavailable is set by DisableKittyKeyboardProtocol. See
	// Emulator.DisableKittyKeyboardProtocol for why.
	kkpUnavailable atomic.Bool
	// tabstops follows the library's tab stops, which it keeps where no
	// query reaches (observeTabControl).
	tabstops *uv.TabStops
	// iconName and titleStack are what OSC 0, OSC 1 and XTWINOPS 22 set. The
	// library keeps neither (observeTitleStack). explicitIcon is the icon
	// name as OSC 1 last set it (Callbacks.ExplicitIconName).
	iconName     string
	explicitIcon string
	titleStack   []savedTitle
	// modifyOtherKeys mirrors the XTMODKEYS level the guest set, for the
	// input path. libghostty keeps its own copy for its key encoder, which
	// tuios does not use.
	modifyOtherKeys atomic.Int32

	// Lock-free getter caches, refreshed after every write.
	cachedHasMouse   atomic.Bool
	cachedAllMotion  atomic.Bool
	cachedCellMotion atomic.Bool
	cachedMouseSGR   atomic.Bool
	cachedMousePx    atomic.Bool
	cachedMouseUTF8  atomic.Bool
	cachedMouseURXVT atomic.Bool
	cachedMouseX10   atomic.Bool // mode 9 alone: presses only
	cachedAltScreen  atomic.Bool
	cachedSyncOutput atomic.Bool
	syncSetAtNanos   atomic.Int64
	syncOpens        atomic.Uint64
	cachedKittyFlags atomic.Int32
	closed           atomic.Bool
	// restorePending makes the lock-free getters flush a buffered restore
	// before answering, so state queried right after ApplyTerminalState is
	// the restored state.
	restorePending atomic.Bool

	// tuios graphics state, owned here exactly as the pure emulator owns it.
	kittyMain, kittyAlt  *KittyState
	semanticMarkers      *SemanticMarkerList
	kittyPassthroughFunc func(cmd *KittyCommand, rawData []byte)
	// kittyHeaderOnly: see Emulator.SetKittyHeaderOnly.
	kittyHeaderOnly bool
	// kittyImages: see Emulator.kittyImages.
	kittyImages KittyGuestImages
	// kittyImageIDTranslator rewrites the image id a placeholder cell names.
	// See kitty_placeholder.go.
	kittyImageIDTranslator KittyImageIDTranslator
	// kittyPlaceholderMode decides whether placeholder cells survive the read.
	kittyPlaceholderMode KittyPlaceholderMode
	sixelPassthroughFunc SixelPassthroughFunc
	sixelAdvertised      func() bool
	textSizingFunc       func(rawOSC []byte, cursorX, cursorY, scale, textLen int)

	restore *ghosttyRestore
}

// bufAt returns the shadow buffer for screen idx, making the alternate one on
// first use. Callers hold mu.
func (t *GhosttyTerminal) bufAt(idx int) *grid {
	if t.bufs[idx] == nil {
		t.bufs[idx] = newGrid(t.width, t.height)
	}
	return t.bufs[idx]
}

var _ Terminal = (*GhosttyTerminal)(nil)

// ghosttyScrollbackRowBudget is the byte allowance per requested scrollback
// line. libghostty keeps two limits and prunes at whichever is reached first.
// Its default byte limit is 10 000 bytes, which is below one page, so with
// only the line limit set a 207-column pane kept about 400 lines of the
// 10 000 asked for and an 80-column one about 870. A row measures about 8
// bytes a cell plus page overhead, so 4 KiB a line leaves the line limit as
// the one that binds up to a few hundred columns.
const ghosttyScrollbackRowBudget = 4096

// NewGhosttyTerminal creates a libghostty-backed terminal with the default
// scrollback depth.
func NewGhosttyTerminal(w, h int) *GhosttyTerminal {
	return newGhosttyTerminal(w, h, DefaultScrollbackSize)
}

func newGhosttyTerminal(w, h, maxLines int) *GhosttyTerminal {
	if w <= 0 {
		w = 1
	}
	if h <= 0 {
		h = 1
	}
	if maxLines <= 0 {
		maxLines = DefaultScrollbackSize
	}
	t := &GhosttyTerminal{
		modesDirty:      true,
		width:           w,
		height:          h,
		cellW:           defaultCellWidth,
		cellH:           defaultCellHeight,
		scrollbackMax:   maxLines,
		styleCache:      make(map[uint16]uv.Style),
		scrollCache:     make(map[int]uv.Line),
		charsetIDs:      defaultCharsetIDs,
		pipe:            newBufPipe(),
		kittyKbd:        newKittyKeyboardState(),
		kittyMain:       NewKittyState(),
		kittyAlt:        NewKittyState(),
		semanticMarkers: NewSemanticMarkerList(maxSemanticMarkers),
		cursorStyle:     defaultCursorStyle,
		cursorSteady:    defaultCursorSteady,
	}
	t.savedCur = [2]SavedCursor{{Charsets: defaultCharsetIDs}, {Charsets: defaultCharsetIDs}}
	t.bufs[0] = newGrid(w, h)
	// bufs[1] is made by bufAt on the first switch to the alternate screen.
	t.scrollRegion = uv.Rect(0, 0, w, h)
	t.tabstops = uv.DefaultTabStops(w)
	t.dec = newGhosttyCellDecoder()

	term, err := gh.NewTerminal(
		gh.WithSize(clampU16(w), clampU16(h)),
		gh.WithMaxScrollbackLines(uint(t.scrollbackMax)),
		gh.WithMaxScrollbackBytes(uint(t.scrollbackMax)*ghosttyScrollbackRowBudget),
		// Grapheme clustering (DEC mode 2027) is on by default, and RIS
		// restores it. The library's own default is off, which measures a
		// ZWJ sequence, a flag or a base with VS16 one codepoint at a time:
		// the family emoji takes eight columns in the grid. tuios re-emits
		// the row as text, the host terminal clusters it into two, and the
		// rest of the row and the pane border shift left. The pure emulator
		// always clusters, and so does Ghostty itself by default. An app
		// may still reset 2027 for itself.
		gh.WithModeDefault(gh.ModeGraphemeCluster, true),
		// The library keeps the start of a sequence or a character that
		// has not ended, for PendingInput. The scanner withholds the long
		// strings, so what the library keeps here is short.
		gh.WithContinuationMaxBytes(uint(MaxPendingInput)),
		gh.WithWritePty(func(_ *gh.Terminal, data []byte) {
			// Query responses; the pipe write never blocks. libghostty
			// answers CSI ? u itself, so the reply is dropped here when the
			// protocol is off (see Emulator.DisableKittyKeyboardProtocol).
			if t.kkpUnavailable.Load() {
				data = dropKittyKeyboardReplies(data)
				if len(data) == 0 {
					return
				}
			}
			_, _ = t.pipe.Write(data)
		}),
		gh.WithBell(func(_ *gh.Terminal) {
			t.queue(func(cb Callbacks) {
				if cb.Bell != nil {
					cb.Bell()
				}
			})
		}),
		gh.WithTitleChanged(func(term *gh.Terminal) {
			title, err := term.Title()
			if err != nil {
				return
			}
			t.queue(func(cb Callbacks) {
				if cb.Title != nil {
					cb.Title(title)
				}
			})
		}),
		gh.WithPwdChanged(func(term *gh.Terminal) {
			pwd, err := term.Pwd()
			if err != nil {
				return
			}
			t.queue(func(cb Callbacks) {
				if cb.WorkingDirectory != nil {
					cb.WorkingDirectory(pwd)
				}
			})
		}),
		gh.WithClipboardWrite(func(_ *gh.Terminal, w gh.ClipboardWrite) gh.ClipboardWriteReply {
			selection := "c"
			if w.Location == gh.ClipboardLocationPrimary {
				selection = "p"
			}
			for _, c := range w.Contents {
				data := string(c.Data)
				t.queue(func(cb Callbacks) {
					if cb.ClipboardSet != nil {
						cb.ClipboardSet(selection, data)
					}
				})
				break // tuios's callback carries one payload per selection
			}
			// The reply is mandatory. libghostty denies a write that returns
			// without one, so this must stay a success even when the host has
			// no ClipboardSet callback: the guest already handed the payload
			// over and a denial would report a failure that did not happen.
			return gh.ClipboardWriteReply{Result: gh.ClipboardWriteSuccess}
		}),
		gh.WithDesktopNotification(func(_ *gh.Terminal, n gh.TerminalDesktopNotification) {
			t.queue(func(cb Callbacks) {
				if cb.Notify != nil {
					cb.Notify(n.Title, n.Body)
				}
			})
		}),
		gh.WithProgressReport(func(_ *gh.Terminal, r gh.TerminalProgressReport) {
			state, ok := ghosttyProgressState(r.State)
			if !ok {
				return
			}
			progress := int(r.Progress)
			if progress < 0 {
				progress = 0
			}
			t.queue(func(cb Callbacks) {
				if cb.Progress != nil {
					cb.Progress(state, progress)
				}
			})
		}),
		// XTVERSION names tuios. The library's default, "libghostty", is the
		// name of a terminal the pane is not in: yazi reads it as Ghostty and
		// draws kitty graphics on a host that may only draw sixel. The text
		// is the one the pure emulator sends, version included.
		gh.WithXtversion(func(_ *gh.Terminal) string { return XTVersionName() }),
		// XTWINOPS 14, 16 and 18 and the mode 2048 report are answered only
		// when this is set: without it the library sends nothing, and a guest
		// that waits for its pixel size waits for good. The size is the one
		// the pure emulator answers with, from the host cell or the fallback
		// cell (issue #506). The library calls this from inside a write or a
		// resize, which hold t.mu, so the fields are read without it.
		gh.WithSizeReport(func(_ *gh.Terminal) (gh.SizeReportSize, bool) {
			cw, ch := cellSizeOr(t.cellW, t.cellH)
			return gh.SizeReportSize{
				Rows:       clampU16(t.height),
				Columns:    clampU16(t.width),
				CellWidth:  uint32(cw),
				CellHeight: uint32(ch),
			}, true
		}),
		gh.WithDeviceAttributes(func(_ *gh.Terminal) (gh.DeviceAttributes, bool) {
			return ghosttyDeviceAttributes(t.sixelOn()), true
		}),
	)
	if err != nil {
		// Construction fails only on allocation failure inside the C
		// library; there is no meaningful degraded mode for the build that
		// chose this backend.
		panic("vt: libghostty terminal construction failed: " + err.Error())
	}
	t.term = term

	// tuios owns kitty graphics end to end; storing decoded images in the C
	// library would only duplicate memory.
	var zero uint64
	_ = t.term.SetKittyImageStorageLimit(&zero)

	rs, err := gh.NewRenderState()
	if err != nil {
		term.Close()
		panic("vt: libghostty render state construction failed: " + err.Error())
	}
	ri, err := gh.NewRenderStateRowIterator()
	if err != nil {
		rs.Close()
		term.Close()
		panic("vt: libghostty row iterator construction failed: " + err.Error())
	}
	rc, err := gh.NewRenderStateRowCells()
	if err != nil {
		ri.Close()
		rs.Close()
		term.Close()
		panic("vt: libghostty cells iterator construction failed: " + err.Error())
	}
	t.rs, t.ri, t.rc = rs, ri, rc

	t.scanner = newGhosttyScanner(ghosttyScanHooks{
		Forward:  t.forward,
		KittyAPC: t.handleKittyAPC,
		SixelDCS: t.handleSixelDCS,
		OSC:      t.handleOSC,
		CSI:      t.observeCSI,
		ESC:      t.observeESC,
		Ctrl:     t.observeCtrl,
	})
	return t
}

const (
	// defaultCellWidth/Height match the pure emulator's assumptions until
	// the host reports real pixel metrics via SetCellSize.
	defaultCellWidth  = FallbackCellWidth
	defaultCellHeight = FallbackCellHeight
	// maxSemanticMarkers matches the pure emulator's marker list bound.
	maxSemanticMarkers = 1000
)

func clampU16(v int) uint16 {
	if v < 0 {
		return 0
	}
	if v > 0xffff {
		return 0xffff
	}
	return uint16(v)
}

// queue schedules a vt callback to run once mu is released.
func (t *GhosttyTerminal) queue(f func(cb Callbacks)) {
	cb := t.cb
	t.cbq = append(t.cbq, func() { f(cb) })
}

// drain runs queued callbacks. Call with mu released.
func (t *GhosttyTerminal) drain(q []func()) {
	for _, f := range q {
		f()
	}
}

// takeQueue detaches the queued callbacks; call with mu held.
func (t *GhosttyTerminal) takeQueue() []func() {
	q := t.cbq
	t.cbq = nil
	return q
}

// forward hands scanner output to libghostty. The closed check covers a
// Close that slipped in while a passthrough callback held the lock open.
// Staleness is marked here rather than at the end of Write: scanner hooks
// read cursor and grid state mid-chunk, right after the bytes preceding
// their sequence were forwarded, and a kitty placement computed against the
// previous sync's cursor lands wherever the last frame finished drawing.
func (t *GhosttyTerminal) forward(p []byte) {
	if t.closed.Load() {
		return
	}
	t.term.VTWrite(p)
	t.gridStale = true
	t.scrollGeneration++
}

// Write feeds raw PTY bytes. The scanner forwards them to libghostty and
// surfaces the sequences tuios handles itself.
func (t *GhosttyTerminal) Write(p []byte) (int, error) {
	t.mu.Lock()
	if t.closed.Load() {
		t.mu.Unlock()
		return 0, io.ErrClosedPipe
	}
	t.flushRestoreLocked()
	t.scanner.Scan(p)
	t.gridStale = true
	t.scrollGeneration++
	t.refreshCachesLocked()
	q := t.takeQueue()
	t.mu.Unlock()
	t.drain(q)
	return len(p), nil
}

// Read drains query responses destined for the guest.
func (t *GhosttyTerminal) Read(p []byte) (int, error) {
	if t.closed.Load() {
		return 0, io.EOF
	}
	return t.pipe.Read(p) //nolint:wrapcheck
}

// TakeResponses removes and returns the queued query responses without
// blocking, or nil when there are none or the terminal is closed.
func (t *GhosttyTerminal) TakeResponses() []byte {
	if t.closed.Load() {
		return nil
	}
	return t.pipe.take()
}

// OnResponse sets a function called each time a response is queued, on the
// goroutine that queued it. It must not block. nil clears it.
func (t *GhosttyTerminal) OnResponse(fn func()) { t.pipe.setNotify(fn) }

// WriteResponse injects a response produced outside the emulator.
func (t *GhosttyTerminal) WriteResponse(data []byte) {
	_, _ = t.pipe.Write(data)
}

// Close releases the C resources. The pipe closes first so a blocked reader
// unblocks with EOF.
func (t *GhosttyTerminal) Close() error {
	if t.closed.Swap(true) {
		return nil
	}
	if t.pipe != nil {
		_ = t.pipe.Close()
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	t.dropAltHistoryLocked()
	t.rc.Close()
	t.ri.Close()
	t.rs.Close()
	t.term.Close()
	return nil
}

// Resize changes the terminal dimensions.
func (t *GhosttyTerminal) Resize(width, height int) {
	if width <= 0 {
		width = 1
	}
	if height <= 0 {
		height = 1
	}
	t.mu.Lock()
	if t.closed.Load() {
		t.mu.Unlock()
		return
	}
	// A resize to the size the terminal already is, is not a resize. Saying so
	// here rather than at each caller is what makes it true everywhere: a
	// resize resets the scroll region, so a caller that re-announces a size
	// nothing changed drops the margins a full-screen program set, and every
	// client of a session announces every pane's size for itself.
	//
	// A restore left pending is left pending: every other way into this
	// terminal flushes it first, and the size it would be replayed at has not
	// moved.
	if width == t.width && height == t.height {
		t.mu.Unlock()
		return
	}
	t.flushRestoreLocked()
	if width != t.width {
		// The library puts the default tab stops back when the width
		// changes, and only then.
		t.tabstops = uv.DefaultTabStops(width)
	}
	t.width, t.height = width, height
	_ = t.term.Resize(clampU16(width), clampU16(height), uint32(t.cellW), uint32(t.cellH))
	t.bufs[0].Resize(width, height)
	if t.bufs[1] != nil {
		t.bufs[1].Resize(width, height)
	}
	// DECSTBM margins reset on resize, as on the pure emulator's screens.
	t.scrollRegion = uv.Rect(0, 0, width, height)
	t.gridStale = true
	t.scrollGeneration++
	// No cache refresh: a resize cannot flip a mode, and shared-border
	// drags resize every crossing pane per motion event, so this path must
	// not pay the query round-trips.
	q := t.takeQueue()
	t.mu.Unlock()
	t.drain(q)
}

// SetCellSize records the host cell size in pixels and forwards it so
// XTWINOPS pixel reports are right.
func (t *GhosttyTerminal) SetCellSize(width, height int) {
	if width <= 0 || height <= 0 {
		return
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	// The same cell again is nothing. The library sends a 2048 report on
	// every resize, and the daemon sets the cell on every pane resize and
	// every attach, so passing it through sent a guest a report for a size
	// it already had.
	if t.closed.Load() || (width == t.cellW && height == t.cellH) {
		return
	}
	t.cellW, t.cellH = width, height
	_ = t.term.Resize(clampU16(t.width), clampU16(t.height), uint32(width), uint32(height))
}

// Width implements [Terminal.Width].
func (t *GhosttyTerminal) Width() int {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.width
}

// Height implements [Terminal.Height].
func (t *GhosttyTerminal) Height() int {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.height
}

// SetCallbacks implements [Terminal.SetCallbacks].
func (t *GhosttyTerminal) SetCallbacks(cb Callbacks) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.cb = cb
}

// GetCallbacks implements [Terminal.GetCallbacks].
func (t *GhosttyTerminal) GetCallbacks() Callbacks {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.cb
}

// SetScreenClearFunc implements [Terminal.SetScreenClearFunc].
func (t *GhosttyTerminal) SetScreenClearFunc(f func()) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.cb.ScreenClear = f
}

// refreshCachesLocked refreshes the atomic caches lock-free getters read.
// Runs after every write. The 12 mode queries run only when modesDirty says a
// sequence that can change a mode went by: each is a cgo call, and asking all
// of them after every write was most of the cost of a small write (14 calls a
// write, against 2 now). The history length is still read every time.
func (t *GhosttyTerminal) refreshCachesLocked() {
	if t.closed.Load() {
		return
	}
	isAlt := t.cachedAltScreen.Load()
	if t.modesDirty {
		t.modesDirty = false
		x10, _ := t.term.Mode(gh.ModeMouseEventX10)
		normal, _ := t.term.Mode(gh.ModeMouseEventNormal)
		button, _ := t.term.Mode(gh.ModeMouseEventButton)
		any, _ := t.term.Mode(gh.ModeMouseEventAny)
		t.cachedHasMouse.Store(x10 || normal || button || any)
		t.cachedAllMotion.Store(any)
		t.cachedCellMotion.Store(button)
		sgr, _ := t.term.Mode(gh.ModeMouseFormatSGR)
		px, _ := t.term.Mode(gh.ModeMouseFormatSGRPixels)
		t.cachedMouseSGR.Store(sgr)
		t.cachedMousePx.Store(px)
		utf8Mouse, _ := t.term.Mode(gh.ModeMouseFormatUTF8)
		urxvt, _ := t.term.Mode(gh.ModeMouseFormatURxvt)
		t.cachedMouseUTF8.Store(utf8Mouse)
		t.cachedMouseURXVT.Store(urxvt)
		t.cachedMouseX10.Store(x10 && !normal && !button && !any)

		alt47, _ := t.term.Mode(gh.ModeAltScreenLegacy)
		alt1047, _ := t.term.Mode(gh.ModeAltScreen)
		alt1049, _ := t.term.Mode(gh.ModeAltScreenSaveCursorClearEnter)
		isAlt = alt47 || alt1047 || alt1049
		t.cachedAltScreen.Store(isAlt)
		sync, _ := t.term.Mode(gh.ModeSynchronizedOutput)
		t.noteSyncOutput(sync)
	}
	if !isAlt {
		if t.pendingMainSbClear {
			t.pendingMainSbClear = false
			t.term.VTWrite([]byte("\x1b[3J"))
			t.scrollGeneration++
			t.dropAltHistoryLocked()
		}
		if n, err := t.term.ScrollbackRows(); err == nil {
			t.mainSbLen = int(n)
		}
	}

	t.cachedKittyFlags.Store(int32(t.kittyKbd.CurrentFlags()))
}

// ensureRestored flushes a buffered restore so an atomic cache answers with
// the restored state. The check is one atomic load on the common path.
func (t *GhosttyTerminal) ensureRestored() {
	if !t.restorePending.Load() {
		return
	}
	t.mu.Lock()
	t.flushRestoreLocked()
	t.mu.Unlock()
}

// HasMouseMode reports whether any mouse tracking mode is enabled.
// Thread-safe via an atomic cache, like the pure emulator.
func (t *GhosttyTerminal) HasMouseMode() bool {
	t.ensureRestored()
	return t.cachedHasMouse.Load()
}

// HasPixelMouseMode reports whether the guest tracks the mouse in SGR-pixel
// mode (1016).
func (t *GhosttyTerminal) HasPixelMouseMode() bool {
	t.ensureRestored()
	return t.cachedHasMouse.Load() && t.cachedMousePx.Load()
}

// HasAllMotionMode reports whether mode 1003 is enabled.
func (t *GhosttyTerminal) HasAllMotionMode() bool {
	t.ensureRestored()
	return t.cachedAllMotion.Load()
}

// HasCellMotionMode reports whether mode 1002 is enabled.
func (t *GhosttyTerminal) HasCellMotionMode() bool {
	t.ensureRestored()
	return t.cachedCellMotion.Load()
}

// IsAltScreen reports the alt-screen mode bits, like the pure emulator's
// reading of modes 1047/1049.
func (t *GhosttyTerminal) IsAltScreen() bool {
	t.ensureRestored()
	return t.cachedAltScreen.Load()
}

// IsSyncActive reports an open synchronized update, bounded by the same
// syncMaxHold the pure emulator applies.
func (t *GhosttyTerminal) IsSyncActive() bool {
	if !t.cachedSyncOutput.Load() {
		return false
	}
	return time.Now().UnixNano()-t.syncSetAtNanos.Load() < int64(syncMaxHold)
}

// SyncUpdate reports an open synchronized update and the serial naming it,
// with the pure emulator's meaning.
func (t *GhosttyTerminal) SyncUpdate() (open bool, serial uint64) {
	return t.IsSyncActive(), t.syncOpens.Load()
}

// noteSyncOutput records the guest's synchronized-output mode. An update
// opened from reset takes a new serial and a new hold deadline.
func (t *GhosttyTerminal) noteSyncOutput(sync bool) {
	if sync && !t.cachedSyncOutput.Load() {
		t.syncSetAtNanos.Store(time.Now().UnixNano())
		t.syncOpens.Add(1)
	}
	t.cachedSyncOutput.Store(sync)
}

// KittyKeyboardFlags returns the current kitty keyboard flags.
func (t *GhosttyTerminal) KittyKeyboardFlags() int {
	t.ensureRestored()
	return int(t.cachedKittyFlags.Load())
}

// ModifyOtherKeys returns the modifyOtherKeys level the guest set.
func (t *GhosttyTerminal) ModifyOtherKeys() int {
	t.ensureRestored()
	return int(t.modifyOtherKeys.Load())
}

// RestoreModifyOtherKeys puts back a level saved from another emulator. The
// library is told too, so it answers a query with the same level.
func (t *GhosttyTerminal) RestoreModifyOtherKeys(level int) {
	if level < 0 || level > 2 {
		return
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	r := t.pendingRestore()
	r.modifyOtherKeys = level
	r.hasModifyOtherKeys = true
}

// DisableKittyKeyboardProtocol implements
// [Terminal.DisableKittyKeyboardProtocol].
func (t *GhosttyTerminal) DisableKittyKeyboardProtocol() {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.kkpUnavailable.Store(true)
	t.kittyKbd.Reset()
	t.cachedKittyFlags.Store(0)
}

// KittyKeyboardUnavailable implements [Terminal.KittyKeyboardUnavailable].
func (t *GhosttyTerminal) KittyKeyboardUnavailable() bool { return t.kkpUnavailable.Load() }

// dropKittyKeyboardReplies removes every CSI ? <digits> u, the reply to a
// kitty keyboard query, from a run of query responses.
func dropKittyKeyboardReplies(data []byte) []byte {
	out := data[:0:0]
	for i := 0; i < len(data); {
		if j := kittyKeyboardReplyEnd(data, i); j > 0 {
			i = j
			continue
		}
		out = append(out, data[i])
		i++
	}
	return out
}

// kittyKeyboardReplyEnd returns the end of a CSI ? <digits> u that starts
// at i, or 0 if none does.
func kittyKeyboardReplyEnd(data []byte, i int) int {
	if i+3 >= len(data) || data[i] != 0x1b || data[i+1] != '[' || data[i+2] != '?' {
		return 0
	}
	j := i + 3
	for j < len(data) && data[j] >= '0' && data[j] <= '9' {
		j++
	}
	if j == i+3 || j >= len(data) || data[j] != 'u' {
		return 0
	}
	return j + 1
}

// KittyKeyboardStack implements [Terminal.KittyKeyboardStack].
func (t *GhosttyTerminal) KittyKeyboardStack() []int {
	t.mu.Lock()
	defer t.mu.Unlock()
	return append([]int(nil), t.kittyKbd.Stack()...)
}

// KittyKeyboardMainStack implements [Terminal.KittyKeyboardMainStack].
func (t *GhosttyTerminal) KittyKeyboardMainStack() []int {
	t.mu.Lock()
	defer t.mu.Unlock()
	return append([]int(nil), t.kittyKbd.MainStack()...)
}

// ApplicationCursorKeys implements [Terminal.ApplicationCursorKeys].
func (t *GhosttyTerminal) ApplicationCursorKeys() bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.closed.Load() {
		return false
	}
	v, _ := t.term.Mode(gh.ModeCursorKeys)
	return v
}

// BracketedPasteEnabled implements [Terminal.BracketedPasteEnabled].
func (t *GhosttyTerminal) BracketedPasteEnabled() bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.closed.Load() {
		return false
	}
	v, _ := t.term.Mode(gh.ModeBracketedPaste)
	return v
}

// FocusReportingEnabled reports whether the guest has focus event reporting
// (DECSET 1004) on.
func (t *GhosttyTerminal) FocusReportingEnabled() bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.closed.Load() {
		return false
	}
	v, _ := t.term.Mode(gh.ModeFocusEvent)
	return v
}

// ghosttyProgressState maps libghostty progress states onto the pure
// emulator's OSC 9;4 states.
func ghosttyProgressState(s gh.TerminalProgressState) (ProgressState, bool) {
	switch s {
	case gh.TerminalProgressStateRemove:
		return ProgressClear, true
	case gh.TerminalProgressStateSet:
		return ProgressNormal, true
	case gh.TerminalProgressStateError:
		return ProgressError, true
	case gh.TerminalProgressStateIndeterminate:
		return ProgressIndeterminate, true
	case gh.TerminalProgressStatePause:
		return ProgressWarning, true
	default:
		return ProgressClear, false
	}
}

// ghosttyDeviceAttributes answers DA1 exactly as the pure emulator does. See
// DeviceAttributes.
func ghosttyDeviceAttributes(sixel bool) gh.DeviceAttributes {
	var da gh.DeviceAttributes
	features := DeviceAttributes(sixel)
	da.Primary.ConformanceLevel = uint16(features[0])
	for i, f := range features[1:] {
		da.Primary.Features[i] = uint16(f)
	}
	da.Primary.NumFeatures = len(features) - 1
	return da
}
