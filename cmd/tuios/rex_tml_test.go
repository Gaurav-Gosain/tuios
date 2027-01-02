package main

import (
	"path/filepath"
	"strings"
	"testing"
)

const rexTestApp = `<tml version="1" title="Pier" state='{"note":"","saved":[]}'><col><form on-submit="add('state.saved', 'text', form.entry); set('state.note','')"><input name="entry" bind="state.note"/><button submit="true">Save</button></form><list items="state.saved"><text>Log {item.text}</text></list></col></tml>`

func testRexApp(t testing.TB) *rexBlockView {
	t.Helper()
	v := testInbox(80, 24)
	a := &rexTML{wake: make(chan struct{}, 1)}
	v.doc = &rexDocument{rexFileOptions: rexFileOptions{File: filepath.Join(t.TempDir(), "pier.tml")}, source: []byte(rexTestApp), tml: a}
	t.Cleanup(a.reset)
	v.draw()
	if a.app == nil {
		t.Fatal(v.frame.Buf.String())
	}
	return v
}

func TestRexTML(t *testing.T) {
	v := testRexApp(t)
	from := rexCaller{Client: "app"}
	v.input(1, []byte("\x1b[<0;3;2M"), from)
	v.input(1, []byte("\x1b[<0;3;2m"), from)
	v.input(1, []byte("j"), rexCaller{})
	v.input(1, []byte("r"), from)
	v.input(1, []byte("\x1b[200~out"), from)
	v.input(1, []byte("es\x1b[201~"), from)
	if !strings.Contains(v.frame.Buf.String(), "routes") {
		t.Fatal("Input did not reach the form", v.frame.Buf.String())
	}
	v.input(1, []byte("\r"), from)
	if !strings.Contains(v.frame.Buf.String(), "Log routes") {
		t.Fatal(v.frame.Buf.String())
	}
	v.resize(40, 20)
	if !strings.Contains(v.frame.Buf.String(), "Log routes") {
		t.Fatal("Resize lost the submitted note")
	}
	v.input(1, []byte("\x03"), from)
	if v.doc.tml.app != nil {
		t.Fatal("App did not close")
	}
	v.input(1, []byte("\r"), from)
	if v.doc.tml.app == nil {
		t.Fatal("App did not open again")
	}
}

func BenchmarkRexTML(b *testing.B) {
	v := testRexApp(b)
	for b.Loop() {
		v.draw()
	}
}
