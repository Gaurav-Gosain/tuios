package vt

import (
	"time"

	"github.com/charmbracelet/x/ansi"
)

var (
	modeBoxCursorKeys         ansi.Mode = ansi.ModeCursorKeys
	modeBoxInsertReplace      ansi.Mode = ansi.ModeInsertReplace
	modeBoxAutoWrap           ansi.Mode = ansi.ModeAutoWrap
	modeBoxMouseX10           ansi.Mode = ansi.ModeMouseX10
	modeBoxLineFeedNewLine    ansi.Mode = ansi.ModeLineFeedNewLine
	modeBoxTextCursorEnable   ansi.Mode = ansi.ModeTextCursorEnable
	modeBoxNumericKeypad      ansi.Mode = ansi.ModeNumericKeypad
	modeBoxMouseNormal        ansi.Mode = ansi.ModeMouseNormal
	modeBoxMouseHighlight     ansi.Mode = ansi.ModeMouseHighlight
	modeBoxMouseButtonEvent   ansi.Mode = ansi.ModeMouseButtonEvent
	modeBoxMouseAnyEvent      ansi.Mode = ansi.ModeMouseAnyEvent
	modeBoxFocusEvent         ansi.Mode = ansi.ModeFocusEvent
	modeBoxMouseExtUtf8       ansi.Mode = ansi.ModeMouseExtUtf8
	modeBoxMouseExtSgr        ansi.Mode = ansi.ModeMouseExtSgr
	modeBoxMouseExtUrxvt      ansi.Mode = ansi.ModeMouseExtUrxvt
	modeBoxMouseExtSgrPixel   ansi.Mode = ansi.ModeMouseExtSgrPixel
	modeBoxAltScreenLegacy    ansi.Mode = modeAltScreenLegacy
	modeBoxAltScreen          ansi.Mode = ansi.ModeAltScreen
	modeBoxSaveCursor         ansi.Mode = ansi.ModeSaveCursor
	modeBoxAltScreenSave      ansi.Mode = ansi.ModeAltScreenSaveCursor
	modeBoxInBandResize       ansi.Mode = ansi.ModeInBandResize
	modeBoxBracketedPaste     ansi.Mode = ansi.ModeBracketedPaste
	modeBoxSynchronizedOutput ansi.Mode = ansi.ModeSynchronizedOutput
	modeBoxUnicodeCore        ansi.Mode = ansi.ModeUnicodeCore
	modeBoxLightDark          ansi.Mode = ansi.ModeLightDark
	modeBoxLeftRightMargin    ansi.Mode = ansi.ModeLeftRightMargin
	modeBoxOrigin             ansi.Mode = ansi.ModeOrigin
)

func knownMode(param int, isAnsi bool) (ansi.Mode, bool) {
	if isAnsi {
		switch ansi.ANSIMode(param) {
		case ansi.ModeInsertReplace:
			return modeBoxInsertReplace, true
		case ansi.ModeLineFeedNewLine:
			return modeBoxLineFeedNewLine, true
		}
		return nil, false
	}
	switch ansi.DECMode(param) {
	case ansi.ModeCursorKeys:
		return modeBoxCursorKeys, true
	case ansi.ModeOrigin:
		return modeBoxOrigin, true
	case ansi.ModeAutoWrap:
		return modeBoxAutoWrap, true
	case ansi.ModeMouseX10:
		return modeBoxMouseX10, true
	case ansi.ModeTextCursorEnable:
		return modeBoxTextCursorEnable, true
	case modeAltScreenLegacy:
		return modeBoxAltScreenLegacy, true
	case ansi.ModeNumericKeypad:
		return modeBoxNumericKeypad, true
	case ansi.ModeLeftRightMargin:
		return modeBoxLeftRightMargin, true
	case ansi.ModeMouseNormal:
		return modeBoxMouseNormal, true
	case ansi.ModeMouseHighlight:
		return modeBoxMouseHighlight, true
	case ansi.ModeMouseButtonEvent:
		return modeBoxMouseButtonEvent, true
	case ansi.ModeMouseAnyEvent:
		return modeBoxMouseAnyEvent, true
	case ansi.ModeFocusEvent:
		return modeBoxFocusEvent, true
	case ansi.ModeMouseExtUtf8:
		return modeBoxMouseExtUtf8, true
	case ansi.ModeMouseExtSgr:
		return modeBoxMouseExtSgr, true
	case ansi.ModeMouseExtUrxvt:
		return modeBoxMouseExtUrxvt, true
	case ansi.ModeMouseExtSgrPixel:
		return modeBoxMouseExtSgrPixel, true
	case ansi.ModeAltScreen:
		return modeBoxAltScreen, true
	case ansi.ModeSaveCursor:
		return modeBoxSaveCursor, true
	case ansi.ModeAltScreenSaveCursor:
		return modeBoxAltScreenSave, true
	case ansi.ModeBracketedPaste:
		return modeBoxBracketedPaste, true
	case ansi.ModeSynchronizedOutput:
		return modeBoxSynchronizedOutput, true
	case ansi.ModeUnicodeCore:
		return modeBoxUnicodeCore, true
	case ansi.ModeLightDark:
		return modeBoxLightDark, true
	case ansi.ModeInBandResize:
		return modeBoxInBandResize, true
	}
	return nil, false
}

func isMouseMode(mode ansi.Mode) bool {
	switch mode {
	case ansi.ModeMouseX10, ansi.ModeMouseNormal, ansi.ModeMouseHighlight,
		ansi.ModeMouseButtonEvent, ansi.ModeMouseAnyEvent, ansi.ModeMouseExtSgrPixel:
		return true
	}
	return false
}

func (e *Emulator) handleMode(params ansi.Params, set, isAnsi bool) {
	for _, p := range params {
		param := p.Param(-1)
		if param == -1 {
			continue
		}

		mode, ok := knownMode(param, isAnsi)
		if !ok {
			e.logf("unhandled sequence: mode %d (ansi=%v, set=%v)", param, isAnsi, set)
			continue
		}
		if mode == ansi.ModeUnicodeCore {
			continue
		}

		setting := ansi.ModeReset
		if set {
			setting = ansi.ModeSet
		}

		e.setMode(mode, setting)
	}
}

const modeAltScreenLegacy = ansi.DECMode(47)

func (e *Emulator) setAltScreenMode(on bool) {
	if !on {
		e.modesMu.Lock()
		for _, m := range []ansi.Mode{modeAltScreenLegacy, ansi.ModeAltScreen, ansi.ModeAltScreenSaveCursor} {
			e.modes[m] = ansi.ModeReset
		}
		e.modesMu.Unlock()
	}
	if (on && e.scr == &e.scrs[1]) || (!on && e.scr == &e.scrs[0]) {
		return
	}
	if on {
		e.scr = e.altScreen()
		e.scrs[1].setCursorState(e.scrs[0].cur)
		e.scrs[1].scroll = e.scrs[0].scroll
		e.scr.Clear()
	} else {
		pos := e.scrs[0].cur.Position
		c := e.scrs[1].cur
		c.Position = pos
		e.scrs[0].setCursorState(c)
		e.scrs[0].scroll = e.scrs[1].scroll
		e.scr = &e.scrs[0]
	}
	e.scrs[0].invalidatePen()
	e.scrs[1].invalidatePen()
	e.cachedSyncOutput.Store(false)
	if e.kittyKbd != nil {
		e.kittyKbd.SetAltScreen(on)
		e.updateKittyKeyboardCache()
	}
	if e.cb.AltScreen != nil {
		e.cb.AltScreen(on)
	}
	if e.cb.CursorVisibility != nil {
		e.cb.CursorVisibility(!e.scr.cur.Hidden)
	}
}

func (e *Emulator) saveCursor() {
	e.scr.SaveCursor()
	e.saveCharsets()
	e.scr.savedExtra.phantom = e.atPhantom
	e.scr.savedExtra.origin = e.isModeSet(ansi.ModeOrigin)
}

func (e *Emulator) restoreCursor() {
	setting := ansi.ModeReset
	if e.scr.savedExtra.origin {
		setting = ansi.ModeSet
	}
	e.modesMu.Lock()
	e.modes[ansi.ModeOrigin] = setting
	e.modesMu.Unlock()
	e.cachedOrigin.Store(e.scr.savedExtra.origin)

	e.scr.RestoreCursor()
	e.restoreCharsets()
	e.atPhantom = e.scr.savedExtra.phantom
}

func (e *Emulator) setMode(mode ansi.Mode, setting ansi.ModeSetting) {
	e.modesMu.Lock()
	e.modes[mode] = setting
	e.modesMu.Unlock()
	if mode == ansi.ModeOrigin {
		e.cachedOrigin.Store(setting.IsSet())
	}
	switch mode {
	case ansi.ModeTextCursorEnable:
		e.scr.setCursorHidden(!setting.IsSet())
	case modeAltScreenLegacy, ansi.ModeAltScreen:
		if setting.IsSet() {
			e.setAltScreenMode(true)
		} else if e.scr == &e.scrs[1] {
			pos := e.scrs[1].cur.Position
			e.setAltScreenMode(false)
			e.scr.setCursor(pos.X, pos.Y, false)
		}
	case ansi.ModeSaveCursor:
		if setting.IsSet() {
			e.saveCursor()
		} else {
			e.restoreCursor()
		}
	case ansi.ModeAltScreenSaveCursor:
		if setting.IsSet() {
			e.saveCursor()
			if e.scr == &e.scrs[1] {
				e.scr.Fill(e.scr.blankCell())
			}
		}
		e.setAltScreenMode(setting.IsSet())
		if setting.IsReset() {
			e.restoreCursor()
		}
	case ansi.ModeOrigin:
		e.atPhantom = false
		e.setCursorPosition(0, 0)
	case ansi.ModeLeftRightMargin:
		if !setting.IsSet() {
			e.scr.setHorizontalMargins(0, e.Width())
		}
	case ansi.ModeInBandResize:
		if setting.IsSet() {
			e.sendInBandResize()
		}
	}
	if setting.IsSet() {
		if e.cb.EnableMode != nil {
			e.cb.EnableMode(mode)
		}
	} else if setting.IsReset() {
		if e.cb.DisableMode != nil {
			e.cb.DisableMode(mode)
		}
	}

	if isMouseMode(mode) {
		e.updateMouseModeCache()
	}
	if mode == ansi.ModeSynchronizedOutput {
		if setting.IsSet() && !e.cachedSyncOutput.Load() {
			e.syncOpens.Add(1)
			e.syncSetAtNanos.Store(time.Now().UnixNano())
		}
		e.cachedSyncOutput.Store(setting.IsSet())
	}
	if mode == ansi.ModeAutoWrap {
		e.cachedAutoWrap.Store(setting.IsSet())
	}
	if mode == ansi.ModeInsertReplace {
		e.cachedInsertMode.Store(setting.IsSet())
	}
	if mode == ansi.ModeLineFeedNewLine {
		e.cachedLineFeedNewLine.Store(setting.IsSet())
	}
}

func (e *Emulator) autoWrapMode() bool {
	return e.cachedAutoWrap.Load()
}

func (e *Emulator) insertMode() bool {
	return e.cachedInsertMode.Load()
}

func (e *Emulator) originMode() bool {
	return e.cachedOrigin.Load()
}

func (e *Emulator) isModeSet(mode ansi.Mode) bool {
	return e.modeSetting(mode).IsSet()
}

func (e *Emulator) modeSetting(mode ansi.Mode) ansi.ModeSetting {
	e.modesMu.RLock()
	m := e.modes[mode]
	e.modesMu.RUnlock()
	return m
}

// ApplicationCursorKeys returns true if DECCKM (application cursor keys mode) is enabled.
// When this mode is set, cursor keys send SS3 sequences (ESC O A) instead of CSI sequences (ESC [ A).
func (e *Emulator) ApplicationCursorKeys() bool {
	return e.isModeSet(ansi.ModeCursorKeys)
}

// BracketedPasteEnabled returns true if bracketed paste mode (?2004) is enabled.
// When enabled, pasted text should be wrapped with escape sequences.
func (e *Emulator) BracketedPasteEnabled() bool {
	return e.isModeSet(ansi.ModeBracketedPaste)
}

// FocusReportingEnabled reports whether the guest has focus event reporting
// (DECSET 1004) on.
func (e *Emulator) FocusReportingEnabled() bool {
	return e.isModeSet(ansi.ModeFocusEvent)
}
