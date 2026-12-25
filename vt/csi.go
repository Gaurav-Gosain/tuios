package vt

import (
	"fmt"
	"io"
	"strings"

	uv "github.com/charmbracelet/ultraviolet"
	"github.com/charmbracelet/x/ansi"
	"github.com/charmbracelet/x/ansi/parser"
)

func (e *Emulator) fastCSI(p []byte) int {
	if len(p) >= 4 && p[2] == '?' && e.csiCustom&(1<<63) == 0 {
		val := 0
		j := 3
		for j < len(p) && p[j] >= '0' && p[j] <= '9' {
			val = val*10 + int(p[j]-'0')
			if val > 1<<20 {
				return 0
			}
			j++
		}
		if j > 3 && j < len(p) && (p[j] == 'h' || p[j] == 'l') {
			var mode ansi.Mode
			switch val {
			case 25:
				mode = modeBoxTextCursorEnable
			case 2026:
				mode = modeBoxSynchronizedOutput
			}
			if mode != nil {
				e.flushGrapheme()
				setting := ansi.ModeReset
				if p[j] == 'h' {
					setting = ansi.ModeSet
				}
				e.setMode(mode, setting)
				return j + 1
			}
		}
		return 0
	}
	if len(p) >= 3 && p[2] == 'm' && e.csiCustom&(1<<('m'-0x40)) == 0 {
		s := e.scr
		s.cur.Pen = uv.Style{}
		s.cur.fgIndex, s.cur.ulIndex = 0, 0
		s.setResetPen()
		return 3
	}
	if len(p) >= 4 && p[2] == '0' && p[3] == 'm' && e.csiCustom&(1<<('m'-0x40)) == 0 {
		s := e.scr
		s.cur.Pen = uv.Style{}
		s.cur.fgIndex, s.cur.ulIndex = 0, 0
		s.setResetPen()
		return 4
	}
	if len(p) >= 3 && p[2] == 'H' && e.csiCustom&(1<<('H'-0x40)) == 0 {
		e.flushGrapheme()
		e.setCursorPosition(0, 0)
		return 3
	}
	if len(p) >= 3 && p[2] == 'K' && e.csiCustom&(1<<('K'-0x40)) == 0 {
		e.flushGrapheme()
		e.eraseCharacter(e.scr.Width() - e.scr.cur.X)
		return 3
	}
	var p0, p1, p2, p3, p4 int
	var raw [16]ansi.Param
	n := 0
	val := parser.MissingParam
	has := false
	j := 2
	for j < len(p) {
		b := p[j]
		if b >= '0' && b <= '9' {
			if val == parser.MissingParam {
				val = 0
			}
			val = val*10 + int(b-'0')
			if val > 1<<20 {
				return 0
			}
			has = true
			j++
			continue
		}
		if b == ';' {
			switch n {
			case 0:
				p0 = val
			case 1:
				p1 = val
			case 2:
				p2 = val
			case 3:
				p3 = val
			case 4:
				p4 = val
			default:
				if n == 5 {
					raw[0], raw[1], raw[2], raw[3], raw[4] = ansi.Param(p0), ansi.Param(p1), ansi.Param(p2), ansi.Param(p3), ansi.Param(p4)
				}
				if n >= len(raw) {
					return 0
				}
				raw[n] = ansi.Param(val)
			}
			n++
			val = parser.MissingParam
			has = true
			j++
			continue
		}
		if b < 0x40 || b > 0x7e {
			return 0
		}
		if e.csiCustom&(1<<(b-0x40)) != 0 {
			return 0
		}
		if has {
			switch n {
			case 0:
				p0 = val
			case 1:
				p1 = val
			case 2:
				p2 = val
			case 3:
				p3 = val
			case 4:
				p4 = val
			default:
				if n == 5 {
					raw[0], raw[1], raw[2], raw[3], raw[4] = ansi.Param(p0), ansi.Param(p1), ansi.Param(p2), ansi.Param(p3), ansi.Param(p4)
				}
				if n >= len(raw) {
					return 0
				}
				raw[n] = ansi.Param(val)
			}
			n++
		}
		if b == 'm' && n <= 5 {
			if e.fastSGRSmall(n, p0, p1, p2, p3, p4) {
				return j + 1
			}
		}
		if b == 'H' || b == 'f' {
			e.flushGrapheme()
			row, col := 1, 1
			if n >= 1 && p0 != parser.MissingParam && p0 > 0 {
				row = p0
			}
			if n >= 2 && p1 != parser.MissingParam && p1 > 0 {
				col = p1
			}
			e.setCursorPosition(min(e.Width()-1, col-1), min(e.Height()-1, row-1))
			return j + 1
		}
		if n <= 5 {
			raw[0], raw[1], raw[2], raw[3], raw[4] = ansi.Param(p0), ansi.Param(p1), ansi.Param(p2), ansi.Param(p3), ansi.Param(p4)
		}
		params := ansi.Params(raw[:n])
		switch b {
		case 'm':
			e.fastSGR(params)
			return j + 1
		case 'K':
			v, _, _ := params.Param(0, 0)
			if v < 0 || v > 2 {
				return 0
			}
			e.flushGrapheme()
			e.eraseLine(params, false, nil)
			return j + 1
		case 'J':
			v, _, _ := params.Param(0, 0)
			if v < 0 || v > 3 {
				return 0
			}
			e.flushGrapheme()
			e.eraseDisplay(params, false, nil)
			return j + 1
		case 'A':
			e.flushGrapheme()
			e.moveCursor(0, -csiCount(params, 0))
			return j + 1
		case 'B':
			e.flushGrapheme()
			e.moveCursor(0, csiCount(params, 0))
			return j + 1
		case 'C':
			e.flushGrapheme()
			e.moveCursor(csiCount(params, 0), 0)
			return j + 1
		case 'D':
			e.flushGrapheme()
			e.moveCursor(-csiCount(params, 0), 0)
			return j + 1
		case 'G', '`':
			e.flushGrapheme()
			e.setCursorColumn(csiCount(params, 0) - 1)
			return j + 1
		case 'd':
			e.flushGrapheme()
			e.setCursorRow(csiCount(params, 0) - 1)
			return j + 1
		default:
			return 0
		}
	}
	return 0
}

func paramOrZero(v int) int {
	if v == parser.MissingParam {
		return 0
	}
	return v
}

func (e *Emulator) fastSGRSmall(n, p0, p1, p2, p3, p4 int) bool {
	s := e.scr
	cur := &s.cur
	switch n {
	case 0:
		cur.Pen = uv.Style{}
		cur.fgIndex, cur.ulIndex = 0, 0
		s.setResetPen()
		return true
	case 1:
		p := paramOrZero(p0)
		switch {
		case p == 0:
			cur.Pen = uv.Style{}
			cur.fgIndex, cur.ulIndex = 0, 0
			s.setResetPen()
			return true
		case p >= 30 && p <= 37:
			cur.fgIndex = basicPenFlag | uint8(p-30)
			cur.Pen.Fg = e.PaletteColor(p - 30)
			s.invalidatePen()
			return true
		case p == 39:
			cur.fgIndex = 0
			cur.Pen.Fg = nil
			s.invalidatePen()
			return true
		case p == 49:
			cur.Pen.Bg = nil
			s.invalidatePen()
			return true
		case p >= 40 && p <= 47:
			cur.Pen.Bg = e.PaletteColor(p - 40)
			s.invalidatePen()
			return true
		case p >= 90 && p <= 97:
			cur.fgIndex = basicPenFlag | uint8(p-90+8)
			cur.Pen.Fg = e.PaletteColor(p - 90 + 8)
			s.invalidatePen()
			return true
		case p >= 100 && p <= 107:
			cur.Pen.Bg = e.PaletteColor(p - 100 + 8)
			s.invalidatePen()
			return true
		case p == 1:
			cur.Pen.Attrs |= uv.AttrBold
			s.invalidatePen()
			return true
		case p == 3:
			cur.Pen.Attrs |= uv.AttrItalic
			s.invalidatePen()
			return true
		case p == 4:
			cur.Pen.Underline = ansi.UnderlineSingle
			s.invalidatePen()
			return true
		case p == 7:
			cur.Pen.Attrs |= uv.AttrReverse
			s.invalidatePen()
			return true
		case p == 22:
			cur.Pen.Attrs &^= uv.AttrBold | uv.AttrFaint
			s.invalidatePen()
			return true
		case p == 23:
			cur.Pen.Attrs &^= uv.AttrItalic
			s.invalidatePen()
			return true
		case p == 24:
			cur.Pen.Underline = ansi.UnderlineNone
			s.invalidatePen()
			return true
		case p == 27:
			cur.Pen.Attrs &^= uv.AttrReverse
			s.invalidatePen()
			return true
		}
	case 3:
		if paramOrZero(p1) == 5 && p2 != parser.MissingParam && p2 >= 0 && p2 <= 255 {
			c := e.IndexedColor(p2)
			var slotIdx uint8
			if p2 <= 15 {
				slotIdx = uint8(p2 + 1)
			}
			switch paramOrZero(p0) {
			case 38:
				cur.Pen.Fg, cur.fgIndex = c, slotIdx
				s.invalidatePen()
				return true
			case 48:
				cur.Pen.Bg = c
				s.invalidatePen()
				return true
			case 58:
				cur.Pen.UnderlineColor, cur.ulIndex = c, slotIdx
				s.invalidatePen()
				return true
			}
		}
	case 5:
		if paramOrZero(p1) == 2 {
			r, g, b := uint8(paramOrZero(p2)), uint8(paramOrZero(p3)), uint8(paramOrZero(p4))
			switch paramOrZero(p0) {
			case 38:
				cur.fgIndex = 0
				cur.Pen.Fg = e.rgbColor(r, g, b)
				s.invalidatePen()
				return true
			case 48:
				cur.Pen.Bg = e.rgbColor(r, g, b)
				s.invalidatePen()
				return true
			case 58:
				cur.ulIndex = 0
				cur.Pen.UnderlineColor = e.rgbColor(r, g, b)
				s.invalidatePen()
				return true
			}
		}
	}
	return false
}

func (e *Emulator) fastSGR(params ansi.Params) {
	s := e.scr
	cur := &s.cur
	switch len(params) {
	case 0:
		cur.Pen = uv.Style{}
		cur.fgIndex, cur.ulIndex = 0, 0
		s.setResetPen()
		return
	case 1:
		p := params[0].Param(0)
		switch {
		case p == 0:
			cur.Pen = uv.Style{}
			cur.fgIndex, cur.ulIndex = 0, 0
			s.setResetPen()
			return
		case p >= 30 && p <= 37:
			cur.fgIndex = basicPenFlag | uint8(p-30)
			cur.Pen.Fg = e.PaletteColor(p - 30)
			s.invalidatePen()
			return
		case p == 39:
			cur.fgIndex = 0
			cur.Pen.Fg = nil
			s.invalidatePen()
			return
		case p == 49:
			cur.Pen.Bg = nil
			s.invalidatePen()
			return
		case p >= 40 && p <= 47:
			cur.Pen.Bg = e.PaletteColor(p - 40)
			s.invalidatePen()
			return
		case p >= 90 && p <= 97:
			cur.fgIndex = basicPenFlag | uint8(p-90+8)
			cur.Pen.Fg = e.PaletteColor(p - 90 + 8)
			s.invalidatePen()
			return
		case p >= 100 && p <= 107:
			cur.Pen.Bg = e.PaletteColor(p - 100 + 8)
			s.invalidatePen()
			return
		case p == 1:
			cur.Pen.Attrs |= uv.AttrBold
			s.invalidatePen()
			return
		case p == 3:
			cur.Pen.Attrs |= uv.AttrItalic
			s.invalidatePen()
			return
		case p == 4:
			cur.Pen.Underline = ansi.UnderlineSingle
			s.invalidatePen()
			return
		case p == 7:
			cur.Pen.Attrs |= uv.AttrReverse
			s.invalidatePen()
			return
		case p == 22:
			cur.Pen.Attrs &^= uv.AttrBold | uv.AttrFaint
			s.invalidatePen()
			return
		case p == 23:
			cur.Pen.Attrs &^= uv.AttrItalic
			s.invalidatePen()
			return
		case p == 24:
			cur.Pen.Underline = ansi.UnderlineNone
			s.invalidatePen()
			return
		case p == 27:
			cur.Pen.Attrs &^= uv.AttrReverse
			s.invalidatePen()
			return
		}
	case 3:
		if params[1].Param(0) == 5 {
			idx := params[2].Param(-1)
			if idx >= 0 && idx <= 255 {
				c := e.IndexedColor(idx)
				var slotIdx uint8
				if idx <= 15 {
					slotIdx = uint8(idx + 1)
				}
				switch params[0].Param(0) {
				case 38:
					cur.Pen.Fg, cur.fgIndex = c, slotIdx
					s.invalidatePen()
					return
				case 48:
					cur.Pen.Bg = c
					s.invalidatePen()
					return
				case 58:
					cur.Pen.UnderlineColor, cur.ulIndex = c, slotIdx
					s.invalidatePen()
					return
				}
			}
		}
	case 5:
		if params[1].Param(0) == 2 {
			r, g, b := uint8(params[2].Param(0)), uint8(params[3].Param(0)), uint8(params[4].Param(0))
			switch params[0].Param(0) {
			case 38:
				cur.fgIndex = 0
				cur.Pen.Fg = e.rgbColor(r, g, b)
				s.invalidatePen()
				return
			case 48:
				cur.Pen.Bg = e.rgbColor(r, g, b)
				s.invalidatePen()
				return
			case 58:
				cur.ulIndex = 0
				cur.Pen.UnderlineColor = e.rgbColor(r, g, b)
				s.invalidatePen()
				return
			}
		}
	}
	e.handleSgr(params)
}

func (e *Emulator) handleCsi(cmd ansi.Cmd, params ansi.Params) {
	switch cmd.Final() {
	case 'm', 'b':
	default:
		e.flushGrapheme()
	}

	if cmd.Final() == 't' {
		if l := debugLogger(); l != nil {
			l.Printf("VT-CSI: received CSI %q (cmd=%d, final=%c)", paramsString(cmd, params), int(cmd), cmd.Final())
		}
	}

	if !e.handlers.handleCsi(cmd, params) && !e.handleDefaultCsi(cmd, params) {
		e.logf("unhandled sequence: CSI %q", paramsString(cmd, params))
	}
}

func (e *Emulator) handleRequestMode(params ansi.Params, isAnsi bool) {
	n, _, ok := params.Param(0, 0)
	if !ok || n == 0 {
		return
	}

	var mode ansi.Mode = ansi.DECMode(n)
	if isAnsi {
		mode = ansi.ANSIMode(n)
	}

	_, _ = io.WriteString(e.pipe, ansi.ReportMode(mode, e.modeSetting(mode)))
}

func (e *Emulator) reportSetting(req string) {
	r := e.scr.ScrollRegion()
	var value string
	switch req {
	case "r":
		value = fmt.Sprintf("%d;%dr", r.Min.Y+1, r.Max.Y)
	case "s":
		value = fmt.Sprintf("%d;%ds", r.Min.X+1, r.Max.X)
	case "m":
		value = sgrReport(e.scr.cur.Pen) + "m"
	case " q":
		value = fmt.Sprintf("%d q", cursorStyleReport(e.cursorStyle, e.cursorSteady))
	default:
		_, _ = io.WriteString(e.pipe, "\x1bP0$r\x1b\\")
		return
	}
	_, _ = io.WriteString(e.pipe, "\x1bP1$r"+value+"\x1b\\")
}

func paramsString(cmd ansi.Cmd, params ansi.Params) string {
	var s strings.Builder
	if mark := cmd.Prefix(); mark != 0 {
		s.WriteByte(mark)
	}
	params.ForEach(-1, func(i, p int, more bool) {
		fmt.Fprintf(&s, "%d", p)
		if i < len(params)-1 {
			if more {
				s.WriteByte(':')
			} else {
				s.WriteByte(';')
			}
		}
	})
	if inter := cmd.Intermediate(); inter != 0 {
		s.WriteByte(inter)
	}
	if final := cmd.Final(); final != 0 {
		s.WriteByte(final)
	}
	return s.String()
}
