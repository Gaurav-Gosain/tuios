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
			if n >= len(raw) {
				return 0
			}
			raw[n] = ansi.Param(val)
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
			if n >= len(raw) {
				return 0
			}
			raw[n] = ansi.Param(val)
			n++
		}
		params := ansi.Params(raw[:n])
		switch b {
		case 'm':
			e.fastSGR(params)
			return j + 1
		case 'H', 'f':
			e.flushGrapheme()
			e.cursorAddress(params)
			return j + 1
		case 'K':
			v, _, _ := params.Param(0, 0)
			if v < 0 || v > 2 {
				return 0
			}
			e.flushGrapheme()
			e.eraseLine(params, false, e.scr.FillArea)
			return j + 1
		case 'J':
			v, _, _ := params.Param(0, 0)
			if v < 0 || v > 3 {
				return 0
			}
			e.flushGrapheme()
			e.eraseDisplay(params, false, e.scr.FillArea)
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
		case p == 1:
			cur.Pen.Attrs |= uv.AttrBold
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
		case p == 27:
			cur.Pen.Attrs &^= uv.AttrReverse
			s.invalidatePen()
			return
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
