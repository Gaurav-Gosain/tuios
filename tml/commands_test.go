package tml

import "testing"

func TestHasCommandsFindsDataAndRun(t *testing.T) {
	for src, want := range map[string]bool{
		`<tml version="1"><text>hi</text></tml>`:                                                false,
		`<tml version="1"><data bind="state.x" cmd="date"/></tml>`:                              true,
		`<tml version="1"><button on-press="run('state.x', ['date'])">Go</button></tml>`:        true,
		`<tml version="1"><button on-press="set('x', 1); refresh('state.x')">Go</button></tml>`: true,
		`<tml version="1"><button on-press="emit('run')">Go</button></tml>`:                     false,
	} {
		doc, _, err := Check([]byte(src), nil)
		if err != nil {
			t.Fatalf("%s: %v", src, err)
		}
		if got := HasCommands(doc); got != want {
			t.Errorf("HasCommands(%s) = %v, want %v", src, got, want)
		}
	}
}
