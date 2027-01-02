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
		if b == 'm' {
			if n == 5 && raw[1] == 2 {
				s := e.scr
				c := e.rgbColor(uint8(raw[2].Param(0)), uint8(raw[3].Param(0)), uint8(raw[4].Param(0)))
				switch raw[0] {
				case 38:
					s.cur.fgIndex = 0
					s.cur.Pen.Fg = c
					s.invalidatePen()
					return j + 1
				case 48:
					s.cur.Pen.Bg = c
					s.invalidatePen()
					return j + 1
				case 58:
					s.cur.ulIndex = 0
					s.cur.Pen.UnderlineColor = c
					s.invalidatePen()
					return j + 1
				}
			}
			e.handleSgr(raw[:n])
			return j + 1
		}
		if b == 'H' || b == 'f' {
			e.flushGrapheme()
			row, col := 1, 1
			if n >= 1 && int(raw[0]) != parser.MissingParam && int(raw[0]) > 0 {
				row = int(raw[0])
			}
			if n >= 2 && int(raw[1]) != parser.MissingParam && int(raw[1]) > 0 {
				col = int(raw[1])
			}
			e.setCursorPosition(min(e.Width()-1, col-1), min(e.Height()-1, row-1))
			return j + 1
		}
		params := ansi.Params(raw[:n])
		switch b {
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
