// Package keyenc encodes a key press as the bytes a terminal pane reads in
// the legacy encoding. The TUI, guios and tuios-mobile send keys through it,
// so one key reaches a pane as the same bytes from every client.
package keyenc

import uv "github.com/charmbracelet/ultraviolet"

var ctrlKeyMap = map[rune]byte{
	'@':  0x00,
	'[':  0x1B,
	'\\': 0x1C,
	']':  0x1D,
	'^':  0x1E,
	'_':  0x1F,
	'/':  0x1F,
	'?':  0x7F,
}

var specialKeyMap = map[rune][]byte{
	uv.KeyEnter:     {'\r'},
	uv.KeyTab:       {'\t'},
	uv.KeyBackspace: {0x7f},
	uv.KeyEscape:    {0x1b},
	uv.KeySpace:     {' '},
	uv.KeyDelete:    {0x1b, '[', '3', '~'},
	uv.KeyInsert:    {0x1b, '[', '2', '~'},
	uv.KeyPgUp:      {0x1b, '[', '5', '~'},
	uv.KeyPgDown:    {0x1b, '[', '6', '~'},
}

var functionKeyMap = map[rune][]byte{
	uv.KeyF1:  {0x1b, 'O', 'P'},
	uv.KeyF2:  {0x1b, 'O', 'Q'},
	uv.KeyF3:  {0x1b, 'O', 'R'},
	uv.KeyF4:  {0x1b, 'O', 'S'},
	uv.KeyF5:  {0x1b, '[', '1', '5', '~'},
	uv.KeyF6:  {0x1b, '[', '1', '7', '~'},
	uv.KeyF7:  {0x1b, '[', '1', '8', '~'},
	uv.KeyF8:  {0x1b, '[', '1', '9', '~'},
	uv.KeyF9:  {0x1b, '[', '2', '0', '~'},
	uv.KeyF10: {0x1b, '[', '2', '1', '~'},
	uv.KeyF11: {0x1b, '[', '2', '3', '~'},
	uv.KeyF12: {0x1b, '[', '2', '4', '~'},
}

// Legacy is the bytes key sends to a pane in the legacy encoding, the one a
// pane gets when it asked for no keyboard protocol. applicationCursorKeys is
// the pane's DECCKM: arrows, Home and End then send SS3 sequences. A key
// with no legacy bytes gives an empty slice.
func Legacy(key uv.Key, applicationCursorKeys bool) []byte {
	key = legacyKey(key)

	modMask := uv.ModShift | uv.ModAlt | uv.ModCtrl
	actualMod := key.Mod & modMask

	if actualMod != 0 {
		if actualMod&uv.ModShift != 0 && key.Code == uv.KeyTab {
			return []byte{0x1b, '[', 'Z'}
		}

		if actualMod&uv.ModCtrl != 0 && key.Code >= 0x80 && key.BaseCode > 0x20 && key.BaseCode < 0x7f {
			key.Code = key.BaseCode
		}

		if actualMod&uv.ModCtrl != 0 {
			if b, ok := ctrlCode(key.Code); ok {
				if actualMod&uv.ModAlt != 0 {
					return []byte{0x1b, b}
				}
				return []byte{b}
			}
		}

		if actualMod&uv.ModAlt != 0 {
			switch key.Code {
			case uv.KeyBackspace:
				return []byte{0x1b, 0x7f}
			default:
				if key.Text != "" && len(key.Text) == 1 {
					return []byte{0x1b, key.Text[0]}
				}
				if key.Code >= 32 && key.Code <= 126 {
					return []byte{0x1b, byte(key.Code)}
				}
			}
		}

		if modSeq := handleModifierKeysWithMod(key, actualMod); len(modSeq) > 0 {
			return modSeq
		}
	}

	switch key.Code {
	case uv.KeyUp:
		if applicationCursorKeys {
			return []byte{0x1b, 'O', 'A'}
		}
		return []byte{0x1b, '[', 'A'}
	case uv.KeyDown:
		if applicationCursorKeys {
			return []byte{0x1b, 'O', 'B'}
		}
		return []byte{0x1b, '[', 'B'}
	case uv.KeyRight:
		if applicationCursorKeys {
			return []byte{0x1b, 'O', 'C'}
		}
		return []byte{0x1b, '[', 'C'}
	case uv.KeyLeft:
		if applicationCursorKeys {
			return []byte{0x1b, 'O', 'D'}
		}
		return []byte{0x1b, '[', 'D'}
	case uv.KeyHome:
		if applicationCursorKeys {
			return []byte{0x1b, 'O', 'H'}
		}
		return []byte{0x1b, '[', 'H'}
	case uv.KeyEnd:
		if applicationCursorKeys {
			return []byte{0x1b, 'O', 'F'}
		}
		return []byte{0x1b, '[', 'F'}
	case uv.KeyBegin:
		if applicationCursorKeys {
			return []byte{0x1b, 'O', 'E'}
		}
		return []byte{0x1b, '[', 'E'}
	}

	if seq, ok := specialKeyMap[key.Code]; ok {
		return seq
	}

	if seq, ok := functionKeyMap[key.Code]; ok {
		return seq
	}

	if key.Text != "" {
		return []byte(key.Text)
	}

	if key.Code >= 32 && key.Code <= 126 {
		return []byte{byte(key.Code)}
	}

	return []byte{}
}

func handleModifierKeysWithMod(key uv.Key, mod uv.KeyMod) []byte {
	if fnSeq := getFunctionKeySequence(key.Code, getModParam(mod)); fnSeq != nil {
		return fnSeq
	}

	if cursorSeq := getCursorSequence(key.Code); cursorSeq != nil {
		modParam := getModParam(mod)
		if modParam > 1 {
			result := make([]byte, 0, 8)
			result = append(result, 0x1b, '[', '1', ';', byte('0'+modParam))
			result = append(result, cursorSeq[len(cursorSeq)-1])
			return result
		}
	}

	if num, ok := tildeKeyNumbers[key.Code]; ok {
		if modParam := getModParam(mod); modParam > 1 {
			return buildCSISequence(num, modParam)
		}
	}

	return []byte{}
}

var tildeKeyNumbers = map[rune]int{
	uv.KeyInsert: 2,
	uv.KeyDelete: 3,
	uv.KeyPgUp:   5,
	uv.KeyPgDown: 6,
}

func legacyKey(key uv.Key) uv.Key {
	if code, ok := keypadLegacyCodes[key.Code]; ok {
		key.Code = code
		return key
	}
	if key.Code >= uv.KeyF13 && key.Code <= uv.KeyF63 {
		n := key.Code - uv.KeyF1
		key.Code = uv.KeyF1 + n%12
		key.Mod |= [...]uv.KeyMod{
			0,
			uv.ModShift,
			uv.ModCtrl,
			uv.ModCtrl | uv.ModShift,
			uv.ModAlt,
			uv.ModAlt | uv.ModShift,
		}[n/12]
	}
	return key
}

var keypadLegacyCodes = map[rune]rune{
	uv.KeyKp0: '0', uv.KeyKp1: '1', uv.KeyKp2: '2', uv.KeyKp3: '3', uv.KeyKp4: '4',
	uv.KeyKp5: '5', uv.KeyKp6: '6', uv.KeyKp7: '7', uv.KeyKp8: '8', uv.KeyKp9: '9',
	uv.KeyKpEqual: '=', uv.KeyKpMultiply: '*', uv.KeyKpPlus: '+', uv.KeyKpComma: ',',
	uv.KeyKpMinus: '-', uv.KeyKpDecimal: '.', uv.KeyKpDivide: '/', uv.KeyKpSep: ',',
	uv.KeyKpEnter:  uv.KeyEnter,
	uv.KeyKpUp:     uv.KeyUp,
	uv.KeyKpDown:   uv.KeyDown,
	uv.KeyKpLeft:   uv.KeyLeft,
	uv.KeyKpRight:  uv.KeyRight,
	uv.KeyKpHome:   uv.KeyHome,
	uv.KeyKpEnd:    uv.KeyEnd,
	uv.KeyKpPgUp:   uv.KeyPgUp,
	uv.KeyKpPgDown: uv.KeyPgDown,
	uv.KeyKpInsert: uv.KeyInsert,
	uv.KeyKpDelete: uv.KeyDelete,
	uv.KeyKpBegin:  uv.KeyBegin,
}

func getModParam(mod uv.KeyMod) int {
	modMask := uv.ModShift | uv.ModAlt | uv.ModCtrl
	mod &= modMask

	modParam := 1
	if mod&uv.ModShift != 0 {
		modParam++
	}
	if mod&uv.ModAlt != 0 {
		modParam += 2
	}
	if mod&uv.ModCtrl != 0 {
		modParam += 4
	}
	return modParam
}

func getCursorSequence(code rune) []byte {
	switch code {
	case uv.KeyUp:
		return []byte{0x1b, '[', 'A'}
	case uv.KeyDown:
		return []byte{0x1b, '[', 'B'}
	case uv.KeyRight:
		return []byte{0x1b, '[', 'C'}
	case uv.KeyLeft:
		return []byte{0x1b, '[', 'D'}
	case uv.KeyHome:
		return []byte{0x1b, '[', 'H'}
	case uv.KeyEnd:
		return []byte{0x1b, '[', 'F'}
	case uv.KeyBegin:
		return []byte{0x1b, '[', 'E'}
	}
	return nil
}

func getFunctionKeySequence(code rune, modParam int) []byte {
	var baseSeq []byte

	switch code {
	case uv.KeyF1:
		baseSeq = []byte{0x1b, 'O', 'P'}
	case uv.KeyF2:
		baseSeq = []byte{0x1b, 'O', 'Q'}
	case uv.KeyF3:
		baseSeq = []byte{0x1b, 'O', 'R'}
	case uv.KeyF4:
		baseSeq = []byte{0x1b, 'O', 'S'}
	case uv.KeyF5:
		return buildCSISequence(15, modParam)
	case uv.KeyF6:
		return buildCSISequence(17, modParam)
	case uv.KeyF7:
		return buildCSISequence(18, modParam)
	case uv.KeyF8:
		return buildCSISequence(19, modParam)
	case uv.KeyF9:
		return buildCSISequence(20, modParam)
	case uv.KeyF10:
		return buildCSISequence(21, modParam)
	case uv.KeyF11:
		return buildCSISequence(23, modParam)
	case uv.KeyF12:
		return buildCSISequence(24, modParam)
	default:
		return nil
	}

	if modParam > 1 && baseSeq != nil {
		result := []byte{0x1b, '[', '1', ';', byte('0' + modParam)}
		result = append(result, baseSeq[len(baseSeq)-1])
		return result
	}

	return baseSeq
}

func ctrlCode(code rune) (byte, bool) {
	switch code {
	case uv.KeySpace:
		return 0x00, true
	case uv.KeyBackspace:
		return 0x08, true
	case uv.KeyTab:
		return 0x09, true
	case uv.KeyEnter:
		return 0x0A, true
	case uv.KeyEscape:
		return 0x1B, true
	}
	if code >= 'a' && code <= 'z' {
		return byte(code - 'a' + 1), true
	}
	if code >= 'A' && code <= 'Z' {
		return byte(code - 'A' + 1), true
	}
	if b, ok := ctrlKeyMap[code]; ok {
		return b, true
	}
	return 0, false
}

func buildCSISequence(num, modParam int) []byte {
	seq := []byte{0x1b, '['}

	if num >= 10 {
		seq = append(seq, byte('0'+num/10), byte('0'+num%10))
	} else {
		seq = append(seq, byte('0'+num))
	}

	if modParam > 1 {
		seq = append(seq, ';', byte('0'+modParam))
	}

	seq = append(seq, '~')
	return seq
}
