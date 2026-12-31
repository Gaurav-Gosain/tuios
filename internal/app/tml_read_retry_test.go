package app

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/Gaurav-Gosain/tuios/internal/config"
)

func TestPaneViewCanRetryTheFirstRead(t *testing.T) {
	f := &tmlPaneCalls{version: 1, state: `{"n":1}`}
	good := f.call(t)
	attempts := 0
	call := func(verb string, params map[string]any, timeout time.Duration) (json.RawMessage, error) {
		attempts++
		if attempts == 1 {
			return nil, errors.New("timeout")
		}
		return good(verb, params, timeout)
	}
	v := NewTMLPaneView(NewOS(OSOptions{UserConfig: config.DefaultConfig()}), TMLPaneOptions{Surface: "s1", Call: call, NoInput: "Input is off."})
	v.Update(tea.WindowSizeMsg{Width: 60, Height: 14})
	f.run(t, v, v.Init())
	if text := tmlPaneText(v); !strings.Contains(text, "Press r to retry") || !strings.Contains(text, "timeout") {
		t.Fatal(text)
	}
	_, retry := v.Update(tea.KeyPressMsg{Code: 'r', Text: "r"})
	f.run(t, v, retry)
	if text := tmlPaneText(v); !strings.Contains(text, "N-IS-1") || strings.Contains(text, "timeout") || !strings.Contains(text, "Input is off.") {
		t.Fatal(text)
	}
	if attempts != 2 || len(f.of("tml-input")) != 0 {
		t.Fatal("The viewer sent an extra request.")
	}
}
