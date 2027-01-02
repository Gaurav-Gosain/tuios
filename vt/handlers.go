package vt

import (
	"fmt"
	"io"
	"slices"

	"github.com/charmbracelet/x/ansi"
	"tuios.dev/progstatus"
)

// DcsHandler is a function that handles a DCS escape sequence.
type DcsHandler func(params ansi.Params, data []byte) bool

// CsiHandler is a function that handles a CSI escape sequence.
type CsiHandler func(params ansi.Params) bool

// OscHandler is a function that handles an OSC escape sequence.
type OscHandler func(data []byte) bool

// ApcHandler is a function that handles an APC escape sequence.
type ApcHandler func(data []byte) bool

// SosHandler is a function that handles an SOS escape sequence.
type SosHandler func(data []byte) bool

// PmHandler is a function that handles a PM escape sequence.
type PmHandler func(data []byte) bool

// EscHandler is a function that handles an ESC escape sequence.
type EscHandler func() bool

// CcHandler is a function that handles a control character.
type CcHandler func() bool

type handlers struct {
	dcsHandlers map[int][]DcsHandler
	csiHandlers map[int][]CsiHandler
	oscHandlers map[int][]OscHandler
	escHandler  map[int][]EscHandler
	apcHandlers []ApcHandler
	sosHandlers []SosHandler
	pmHandlers  []PmHandler
	csiCustom   uint64
}

//go:noinline
func (h *handlers) RegisterDcsHandler(cmd int, handler DcsHandler) {
	if h.dcsHandlers == nil {
		h.dcsHandlers = make(map[int][]DcsHandler)
	}
	h.dcsHandlers[cmd] = append(h.dcsHandlers[cmd], handler)
}

//go:noinline
func (h *handlers) RegisterCsiHandler(cmd int, handler CsiHandler) {
	if cmd >= 0x40 && cmd <= 0x7e {
		h.csiCustom |= 1 << (cmd - 0x40)
	} else {
		h.csiCustom |= 1 << 63
	}
	if h.csiHandlers == nil {
		h.csiHandlers = make(map[int][]CsiHandler)
	}
	h.csiHandlers[cmd] = append(h.csiHandlers[cmd], handler)
}

//go:noinline
func (h *handlers) RegisterOscHandler(cmd int, handler OscHandler) {
	if h.oscHandlers == nil {
		h.oscHandlers = make(map[int][]OscHandler)
	}
	h.oscHandlers[cmd] = append(h.oscHandlers[cmd], handler)
}

func (h *handlers) RegisterApcHandler(handler ApcHandler) {
	h.apcHandlers = append(h.apcHandlers, handler)
}

func (h *handlers) RegisterSosHandler(handler SosHandler) {
	h.sosHandlers = append(h.sosHandlers, handler)
}

func (h *handlers) RegisterPmHandler(handler PmHandler) {
	h.pmHandlers = append(h.pmHandlers, handler)
}

//go:noinline
func (h *handlers) RegisterEscHandler(cmd int, handler EscHandler) {
	if h.escHandler == nil {
		h.escHandler = make(map[int][]EscHandler)
	}
	h.escHandler[cmd] = append(h.escHandler[cmd], handler)
}

func (e *Emulator) handleCc(r byte) bool {
	switch r {
	case ansi.NUL:
		return true
	case ansi.BEL:
		if e.cb.Bell != nil {
			e.cb.Bell()
		}
		return true
	case ansi.BS:
		e.backspace()
		return true
	case ansi.HT:
		e.nextTab(1)
		return true
	case ansi.LF, ansi.VT, ansi.FF:
		e.linefeed()
		return true
	case ansi.CR:
		e.carriageReturn()
		return true
	case ansi.SO:
		e.gl = 1
		return true
	case ansi.SI:
		e.gl = 0
		return true
	case ansi.HTS:
		e.horizontalTabSet()
		return true
	case ansi.RI:
		e.reverseIndex()
		return true
	case ansi.IND:
		e.index()
		return true
	case ansi.SS2:
		e.gsingle = 2
		return true
	case ansi.SS3:
		e.gsingle = 3
		return true
	}
	return false
}

func (h *handlers) handleDcs(cmd ansi.Cmd, params ansi.Params, data []byte) bool {
	if h.dcsHandlers == nil {
		return false
	}
	if handlers, ok := h.dcsHandlers[int(cmd)]; ok {
		for _, handler := range slices.Backward(handlers) {
			if handler(params, data) {
				return true
			}
		}
	}
	return false
}

func (h *handlers) handleCsi(cmd ansi.Cmd, params ansi.Params) bool {
	if h.csiHandlers == nil {
		return false
	}
	if handlers, ok := h.csiHandlers[int(cmd)]; ok {
		for _, handler := range slices.Backward(handlers) {
			if handler(params) {
				return true
			}
		}
	}
	return false
}

func (h *handlers) handleOsc(cmd int, data []byte) bool {
	if h.oscHandlers == nil {
		return false
	}
	if handlers, ok := h.oscHandlers[cmd]; ok {
		for _, handler := range slices.Backward(handlers) {
			if handler(data) {
				return true
			}
		}
	}
	return false
}

func (h *handlers) handleApc(data []byte) bool {
	for _, v := range slices.Backward(h.apcHandlers) {
		if v(data) {
			return true
		}
	}
	return false
}

func (h *handlers) handleSos(data []byte) bool {
	for _, v := range slices.Backward(h.sosHandlers) {
		if v(data) {
			return true
		}
	}
	return false
}

func (h *handlers) handlePm(data []byte) bool {
	for _, v := range slices.Backward(h.pmHandlers) {
		if v(data) {
			return true
		}
	}
	return false
}

func (h *handlers) handleEsc(cmd int) bool {
	if h.escHandler == nil {
		return false
	}
	if handlers, ok := h.escHandler[cmd]; ok {
		for _, handler := range slices.Backward(handlers) {
			if handler() {
				return true
			}
		}
	}
	return false
}

var defaultOSCCmds = [...]int{
	0, 1, 2, 4, 7, 8, 9, 10, 11, 12,
	52, 66, 99, 104, 110, 111, 112, 133, 777, progstatus.Command,
}

func (e *Emulator) handleDefaultOsc(cmd int, data []byte) bool {
	switch cmd {
	case 0, 1, 2:
		e.handleTitle(cmd, data)
		return true
	case 7:
		e.handleWorkingDirectory(7, data)
		return true
	case 8:
		e.handleHyperlink(8, data)
		return true
	case 10, 11, 12, 110, 111, 112:
		e.handleDefaultColor(cmd, data)
		return true
	case 4:
		e.handlePaletteColor(data)
		return true
	case 104:
		e.handleResetPaletteColor(data)
		return true
	case 52:
		e.handleClipboard(data)
		return true
	case 66:
		e.handleTextSizing(data)
		return true
	case 133:
		e.handleSemanticZone(data)
		return true
	case 9:
		return e.handleNotify9(data)
	case 777:
		return e.handleNotify777(data)
	case progstatus.Command:
		e.handleProgramStatus(data)
		return true
	case 99:
		return e.handleNotify99(data)
	}
	return false
}

func (e *Emulator) handleDefaultEsc(cmd int) bool {
	switch cmd {
	case '=':
		e.setMode(ansi.ModeNumericKeypad, ansi.ModeSet)
		return true
	case '>':
		e.setMode(ansi.ModeNumericKeypad, ansi.ModeReset)
		return true
	case '7':
		e.saveCursor()
		return true
	case '8':
		e.restoreCursor()
		return true
	case ansi.Command(0, '(', 'A'), ansi.Command(0, ')', 'A'), ansi.Command(0, '*', 'A'), ansi.Command(0, '+', 'A'),
		ansi.Command(0, '(', 'B'), ansi.Command(0, ')', 'B'), ansi.Command(0, '*', 'B'), ansi.Command(0, '+', 'B'),
		ansi.Command(0, '(', '0'), ansi.Command(0, ')', '0'), ansi.Command(0, '*', '0'), ansi.Command(0, '+', '0'):
		c := ansi.Cmd(cmd)
		set := c.Intermediate() - '('
		switch c.Final() {
		case 'A':
			e.charsets[set] = charsetUK
		case 'B':
			e.charsets[set] = nil
		case '0':
			e.charsets[set] = charsetSpecialDrawing
		default:
			return false
		}
		e.charsetIDs[set] = byte(c.Final())
		return true
	case 'D':
		e.index()
		return true
	case 'E':
		e.index()
		e.carriageReturn()
		return true
	case 'H':
		e.horizontalTabSet()
		return true
	case 'M':
		e.reverseIndex()
		return true
	case ansi.Command(0, '#', '8'):
		e.screenAlignmentPattern()
		return true
	case '\\':
		return true
	case 'c':
		e.fullReset()
		if e.cb.ProgramStatus != nil {
			e.cb.ProgramStatus(progstatus.Event{Reset: true})
		}
		return true
	case 'N':
		e.gsingle = 2
		return true
	case 'O':
		e.gsingle = 3
		return true
	case 'n':
		e.gl = 2
		return true
	case 'o':
		e.gl = 3
		return true
	case '|':
		e.gr = 3
		return true
	case '}':
		e.gr = 2
		return true
	case '~':
		e.gr = 1
		return true
	}
	return false
}

func (e *Emulator) handleDefaultDcs(cmd ansi.Cmd, params ansi.Params, data []byte) bool {
	switch int(cmd) {
	case int('q'):
		return e.handleSixelDcs(params, data)
	case ansi.Command(0, '$', 'q'):
		e.reportSetting(string(data))
		return true
	case ansi.Command(0, '+', 'q'):
		_, _ = io.WriteString(e.pipe, termcapReply(string(data)))
		return true
	}
	return false
}

func (e *Emulator) handleDefaultApc(data []byte) bool {
	return e.handleKittyApc(data)
}

//go:noinline
func csiCount(params ansi.Params, i int) int {
	n, _, _ := params.Param(i, 1)
	if n < 1 {
		return 1
	}
	return n
}

func (e *Emulator) handleDefaultCsi(cmd ansi.Cmd, params ansi.Params) bool {
	switch int(cmd) {
	case '@':
		n := csiCount(params, 0)
		e.atPhantom = false
		e.scr.InsertCell(n)
		return true
	case 'A':
		e.moveCursor(0, -csiCount(params, 0))
		return true
	case 'B':
		e.moveCursor(0, csiCount(params, 0))
		return true
	case 'C':
		e.moveCursor(csiCount(params, 0), 0)
		return true
	case 'D':
		e.moveCursor(-csiCount(params, 0), 0)
		return true
	case 'E':
		e.moveCursor(0, csiCount(params, 0))
		e.carriageReturn()
		return true
	case 'F':
		e.moveCursor(0, -csiCount(params, 0))
		e.carriageReturn()
		return true
	case 'G':
		e.setCursorColumn(csiCount(params, 0) - 1)
		return true
	case 'H', 'f':
		return e.cursorAddress(params)
	case 'I':
		e.nextTab(csiCount(params, 0))
		return true
	case 'J':
		return e.eraseDisplay(params, false, e.eraseFill(false))
	case ansi.Command('?', 0, 'J'):
		return e.eraseDisplay(params, true, e.eraseFill(true))
	case 'K':
		return e.eraseLine(params, false, e.eraseFill(false))
	case ansi.Command('?', 0, 'K'):
		return e.eraseLine(params, true, e.eraseFill(true))
	case ansi.Command(0, '"', 'q'):
		n, _, _ := params.Param(0, 0)
		switch n {
		case 1:
			e.scr.cur.Protected = true
		case 0, 2:
			e.scr.cur.Protected = false
		}
		return true
	case 'L':
		if e.scr.InsertLine(csiCount(params, 0)) {
			scroll := e.scr.ScrollRegion()
			_, y := e.scr.CursorPosition()
			e.scr.setCursor(scroll.Min.X, y, false)
			e.atPhantom = false
		}
		return true
	case 'M':
		if e.scr.DeleteLine(csiCount(params, 0)) {
			scroll := e.scr.ScrollRegion()
			_, y := e.scr.CursorPosition()
			e.scr.setCursor(scroll.Min.X, y, false)
			e.atPhantom = false
		}
		return true
	case 'P':
		e.atPhantom = false
		e.scr.DeleteCell(csiCount(params, 0))
		return true
	case 'S':
		e.scr.ScrollUp(csiCount(params, 0))
		return true
	case 'T':
		e.scr.ScrollDown(csiCount(params, 0))
		return true
	case ansi.Command('?', 0, 'W'):
		if len(params) == 1 && params[0] == 5 {
			e.resetTabStops()
			return true
		}
		return false
	case 'X':
		e.eraseCharacter(csiCount(params, 0))
		return true
	case 'Z':
		e.prevTab(csiCount(params, 0))
		return true
	case '`':
		e.setCursorColumn(csiCount(params, 0) - 1)
		return true
	case 'a':
		_, col := e.reportedCursorPosition()
		e.setCursorColumn(col - 1 + min(csiCount(params, 0), e.Width()))
		return true
	case 'j':
		e.moveCursor(-csiCount(params, 0), 0)
		return true
	case 'k':
		e.moveCursor(0, -csiCount(params, 0))
		return true
	case 'b':
		e.repeatPreviousCharacter(csiCount(params, 0))
		return true
	case 'c':
		n, _, _ := params.Param(0, 0)
		if n != 0 {
			return false
		}
		_, _ = io.WriteString(e.pipe, ansi.PrimaryDeviceAttributes(DeviceAttributes(e.sixelOn())...))
		return true
	case ansi.Command('?', 0, 'S'):
		item, _, _ := params.Param(0, 0)
		action, _, _ := params.Param(1, 0)
		cw, ch := e.CellSize()
		_, _ = io.WriteString(e.pipe, sixelGraphicsReply(item, action, e.sixelOn(), e.Width()*cw, e.Height()*ch))
		return true
	case ansi.Command('>', 0, 'c'):
		n, _, _ := params.Param(0, 0)
		if n != 0 {
			return false
		}
		_, _ = io.WriteString(e.pipe, ansi.SecondaryDeviceAttributes(1, 10, 0))
		return true
	case ansi.Command('>', 0, 'q'):
		if n, _, _ := params.Param(0, 0); n != 0 {
			return false
		}
		_, _ = io.WriteString(e.pipe, "\x1bP>|"+XTVersionName()+"\x1b\\")
		return true
	case ansi.Command('=', 0, 'c'):
		if n, _, _ := params.Param(0, 0); n != 0 {
			return false
		}
		_, _ = io.WriteString(e.pipe, "\x1bP!|"+unitID+"\x1b\\")
		return true
	case 'd':
		e.setCursorRow(csiCount(params, 0) - 1)
		return true
	case 'e':
		line, _ := e.reportedCursorPosition()
		e.setCursorRow(line - 1 + min(csiCount(params, 0), e.Height()))
		return true
	case 'g':
		value, _, _ := params.Param(0, 0)
		switch value {
		case 0:
			x, _ := e.scr.CursorPosition()
			e.tabstops.Reset(x)
			e.defaultTabs = false
		case 3:
			e.tabstops.Clear()
			e.defaultTabs = false
		default:
			return false
		}
		return true
	case 'h':
		e.handleMode(params, true, true)
		return true
	case ansi.Command('?', 0, 'h'):
		e.handleMode(params, true, false)
		return true
	case 'l':
		e.handleMode(params, false, true)
		return true
	case ansi.Command('?', 0, 'l'):
		e.handleMode(params, false, false)
		return true
	case 'm':
		e.handleSgr(params)
		return true
	case 'n':
		n, _, ok := params.Param(0, 1)
		if !ok || n == 0 {
			return false
		}
		switch n {
		case 5:
			_, _ = io.WriteString(e.pipe, ansi.DeviceStatusReport(ansi.ANSIStatusReport(0)))
		case 6:
			line, col := e.reportedCursorPosition()
			_, _ = io.WriteString(e.pipe, ansi.CursorPositionReport(line, col))
		default:
			return false
		}
		return true
	case ansi.Command('?', 0, 'n'):
		n, _, ok := params.Param(0, 1)
		if !ok || n == 0 {
			return false
		}
		switch n {
		case 5:
			_, _ = io.WriteString(e.pipe, ansi.DeviceStatusReport(ansi.DECStatusReport(0)))
		case 6:
			line, col := e.reportedCursorPosition()
			_, _ = io.WriteString(e.pipe, ansi.ExtendedCursorPositionReport(line, col, 1))
		case 996:
			_, _ = io.WriteString(e.pipe, colorSchemeNotice(e.reportedBackground()))
		default:
			return false
		}
		return true
	case 'u':
		e.restoreCursor()
		return true
	case ansi.Command('>', 0, 'u'), ansi.Command('<', 0, 'u'), ansi.Command('?', 0, 'u'), ansi.Command('=', 0, 'u'):
		return e.handleKittyKeyboardCsi(cmd, params)
	case ansi.Command('>', 0, 'm'), ansi.Command('>', 0, 'n'), ansi.Command('?', 0, 'm'):
		return e.handleModifyOtherKeysCsi(cmd, params)
	case ansi.Command(0, '!', 'p'):
		e.softReset()
		return true
	case 't':
		n, _, ok := params.Param(0, 0)
		debugLog := func(msg string) {
			if l := debugLogger(); l != nil {
				l.Printf("VT-XTWINOPS: %s", msg)
			}
			if e.logger != nil {
				e.logger.Printf("XTWINOPS: %s", msg)
			}
		}
		if !ok || n == 0 {
			debugLog(fmt.Sprintf("invalid params ok=%v n=%d", ok, n))
			return false
		}
		cellWidth, cellHeight := e.CellSize()
		debugLog(fmt.Sprintf("handling CSI %d t (cellSize=%dx%d, termSize=%dx%d)",
			n, cellWidth, cellHeight, e.Width(), e.Height()))
		switch n {
		case 14:
			pixelHeight := e.Height() * cellHeight
			pixelWidth := e.Width() * cellWidth
			response := ansi.WindowOp(4, pixelHeight, pixelWidth)
			debugLog(fmt.Sprintf("responding to CSI 14 t with: %q (pixels: %dx%d)", response, pixelWidth, pixelHeight))
			_, _ = io.WriteString(e.pipe, response)
		case 16:
			response := ansi.WindowOp(6, cellHeight, cellWidth)
			debugLog(fmt.Sprintf("responding to CSI 16 t with: %q", response))
			_, _ = io.WriteString(e.pipe, response)
		case 18:
			response := ansi.WindowOp(8, e.Height(), e.Width())
			debugLog(fmt.Sprintf("responding to CSI 18 t with: %q", response))
			_, _ = io.WriteString(e.pipe, response)
		case 22:
			which, _, _ := params.Param(1, 0)
			return e.pushTitle(which)
		case 23:
			which, _, _ := params.Param(1, 0)
			return e.popTitle(which)
		default:
			debugLog(fmt.Sprintf("unsupported command CSI %d t", n))
			return false
		}
		return true
	case ansi.Command(0, '$', 'p'):
		e.handleRequestMode(params, true)
		return true
	case ansi.Command('?', '$', 'p'):
		e.handleRequestMode(params, false)
		return true
	case ansi.Command(0, ' ', 'q'):
		n := 1
		if param, _, ok := params.Param(0, 0); ok && param > n {
			n = param
		}
		blink := n == 0 || n%2 == 1
		style := n / 2
		if !blink {
			style--
		}
		e.cursorStyle, e.cursorSteady = CursorStyle(style), !blink
		e.cursorStyled = true
		return true
	case 'r':
		height := e.Height()
		top, _, _ := params.Param(0, 1)
		if top < 1 {
			top = 1
		}
		bottom, _, _ := params.Param(1, height)
		if bottom < 1 {
			bottom = height
		}
		if bottom > height {
			bottom = height
		}
		if top > height {
			top = height
		}
		if top >= bottom {
			return false
		}
		e.scr.setVerticalMargins(top-1, bottom)
		e.setCursorPosition(0, 0)
		return true
	case 's':
		if e.isModeSet(ansi.ModeLeftRightMargin) {
			left, _, _ := params.Param(0, 1)
			if left < 1 {
				left = 1
			}
			width := e.Width()
			right, _, _ := params.Param(1, width)
			if right < 1 {
				right = width
			}
			if right > width {
				right = width
			}
			if left > width {
				left = width
			}
			if left >= right {
				return false
			}
			e.scr.setHorizontalMargins(left-1, right)
			e.setCursorPosition(0, 0)
		} else {
			e.saveCursor()
		}
		return true
	}
	return false
}
