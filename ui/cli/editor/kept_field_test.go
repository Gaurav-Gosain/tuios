package editor

import "testing"

func TestRemovingWordsKeepsBoundCheckbox(t *testing.T) {
	src := []byte(`<tml version="1" id="tuios-app" keep="paid" state='{"paid":false}'><col><checkbox name="paid" label="Paid" bind="state.paid"/><text>Old</text></col></tml>`)
	e, err := New(Options{Source: src})
	if err != nil {
		t.Fatal(err)
	}
	e.sel = "/children/0/children/1"
	e.remove()
	if e.doc.Root().AttrString("keep") != "paid" || len(e.doc.Root().At("/children/0").Children) != 1 {
		t.Fatalf("%s", e.Source())
	}
}
