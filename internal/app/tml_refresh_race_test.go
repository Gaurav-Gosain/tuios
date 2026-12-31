package app

import (
	"encoding/json"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/Gaurav-Gosain/tuios/internal/config"
)

func TestPaneViewCatchesPushDuringFirstRead(t *testing.T) {
	f := &tmlPaneCalls{version: 1, state: `{"n":1}`}
	v := NewTMLPaneView(NewOS(OSOptions{UserConfig: config.DefaultConfig()}), TMLPaneOptions{Surface: "s1", Call: f.call(t)})
	v.Update(tea.WindowSizeMsg{Width: 60, Height: 14})
	first := v.Init()()
	for n := uint64(2); n <= 3; n++ {
		f.version, f.state = n, `{"n":`+jsonNum(n)+`}`
		_, cmd := v.Update(TMLPanePush{Version: n, DocVersion: 1, Ops: json.RawMessage(`[{"op":"replace","path":"/n","value":` + jsonNum(n) + `}]`)})
		f.run(t, v, cmd)
	}
	_, cmd := v.Update(first)
	f.run(t, v, cmd)
	if text := tmlPaneText(v); !strings.Contains(text, "N-IS-3") || len(f.of("tml-get")) != 2 {
		t.Fatalf("The view did not catch up in one extra read. Got %q.", text)
	}
}

func TestPaneViewRecoversAfterDeferredRead(t *testing.T) {
	v, f := newTMLPaneTest(t, TMLPaneOptions{})
	ack := v.input(tmlInputReq{events: []tmlEmit{{Name: "hello"}}})()
	f.version, f.state = 3, `{"n":3}`
	_, read := v.Update(TMLPaneReread{})
	f.run(t, v, read)
	f.version, f.state = 4, `{"n":4}`
	_, push := v.Update(TMLPanePush{Version: 4, DocVersion: 1})
	f.run(t, v, push)
	_, next := v.Update(ack)
	f.run(t, v, next)
	if text := tmlPaneText(v); v.v.refreshing || !strings.Contains(text, "N-IS-4") {
		t.Fatalf("The view stopped reading after input. Got %q.", text)
	}
}
