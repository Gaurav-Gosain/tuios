package input

import (
	"runtime"
	"unicode"

	tea "charm.land/bubbletea/v2"
	"github.com/Gaurav-Gosain/tuios/internal/app"
	"github.com/Gaurav-Gosain/tuios/internal/config"
	"github.com/Gaurav-Gosain/tuios/internal/keyenc"
	uv "github.com/charmbracelet/ultraviolet"
	"tuios.dev/vt"
)

func runtimeIsDarwin() bool {
	return darwinHost
}

var darwinHost = runtime.GOOS == "darwin" || config.E2EPlatformDarwin()

func getRawKeyBytesWithMode(msg tea.KeyPressMsg, applicationCursorKeys bool) []byte {
	return keyenc.Legacy(uv.Key(msg.Key()), applicationCursorKeys)
}

func vtKeyFromBubbletea(msg tea.KeyPressMsg) vt.KeyPressEvent {
	key := msg.Key()
	return vt.KeyPressEvent{
		Code:        key.Code,
		Text:        key.Text,
		Mod:         vt.KeyMod(key.Mod),
		ShiftedCode: shiftedCode(key),
		BaseCode:    key.BaseCode,
		IsRepeat:    key.IsRepeat,
	}
}

func paneMsg(msg tea.KeyPressMsg, o *app.OS) tea.KeyPressMsg {
	switch msg.Code {
	case tea.KeyEnter, tea.KeyTab, tea.KeyBackspace, tea.KeyEscape:
		msg.Text = o.HostKeyText(msg)
	}
	if msg.BaseCode == 0 {
		msg.BaseCode = o.HostBaseCode(msg)
	}
	return msg
}

func shiftedCode(key tea.Key) rune {
	if key.BaseCode == 0 || key.ShiftedCode != key.BaseCode {
		return key.ShiftedCode
	}
	if key.Mod&tea.ModShift == 0 {
		return 0
	}
	if up := unicode.ToUpper(key.Code); up != key.Code {
		return up
	}
	if r := []rune(key.Text); len(r) == 1 && r[0] != key.Code {
		return r[0]
	}
	return 0
}
