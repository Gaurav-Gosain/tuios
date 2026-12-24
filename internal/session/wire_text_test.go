package session

import (
	"go/ast"
	"go/parser"
	"go/token"
	"net"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/Gaurav-Gosain/tuios/internal/invisible"
)

const evilText = "EVIL\x1b]0;title\x07\x1b[2J\r\n\u009b\u202e\u2028"

// TestTheVersionOfADaemonIsClean: a daemon that answers with another protocol
// number puts control characters in its version. The error the person reads has
// none, from an attach and from a command.
func TestTheVersionOfADaemonIsClean(t *testing.T) {
	daemon := func() (net.Conn, error) {
		local, remote := net.Pipe()
		go func() {
			if _, err := ReadMessage(remote); err != nil {
				return
			}
			m, _ := NewMessage(MsgWelcome, &WelcomePayload{Version: evilText, Protocol: 9999})
			_ = WriteMessage(remote, m)
		}()
		return local, nil
	}
	SetRemoteDaemon(&RemoteDaemon{Name: "tuios://box:1", Attach: daemon})
	t.Cleanup(func() { SetRemoteDaemon(nil) })
	for what, connect := range map[string]func() error{
		"an attach": func() error { return NewTUIClient().Connect("v1", 80, 24) },
		"a command": func() error {
			c := NewClient(&ClientConfig{Version: "v1"})
			c.conn, _ = daemon()
			return c.sendHello()
		},
	} {
		err := connect()
		if err == nil || !strings.Contains(err.Error(), "EVIL") {
			t.Errorf("%s does not name the version of the daemon: %v", what, err)
			continue
		}
		if strings.ContainsAny(err.Error(), "\x1b\x07\u009b") {
			t.Errorf("%s gives raw text: %q", what, err)
		}
	}
}

func fillText(v reflect.Value, depth int) {
	switch v.Kind() {
	case reflect.String:
		v.SetString(evilText)
	case reflect.Interface:
		v.Set(reflect.ValueOf([]string{evilText}))
	case reflect.Pointer:
		if depth > 0 {
			v.Set(reflect.New(v.Type().Elem()))
			fillText(v.Elem(), depth-1)
		}
	case reflect.Slice:
		if v.Type().Elem().Kind() != reflect.Uint8 && depth > 0 {
			v.Set(reflect.MakeSlice(v.Type(), 1, 1))
			fillText(v.Index(0), depth-1)
		}
	case reflect.Map:
		k, e := reflect.New(v.Type().Key()).Elem(), reflect.New(v.Type().Elem()).Elem()
		fillText(k, depth-1)
		fillText(e, depth-1)
		v.Set(reflect.MakeMap(v.Type()))
		v.SetMapIndex(k, e)
	case reflect.Struct:
		for i := range v.NumField() {
			if v.Type().Field(i).IsExported() && !wireRawTypes[v.Type().Field(i).Type] && (v.Type().Field(i).Type.Kind() != reflect.Pointer || !wireRawTypes[v.Type().Field(i).Type.Elem()]) {
				fillText(v.Field(i), depth-1)
			}
		}
	}
}

func eachText(v reflect.Value, path string, fn func(path, s string)) {
	switch v.Kind() {
	case reflect.String:
		fn(path, v.String())
	case reflect.Pointer, reflect.Interface:
		if !v.IsNil() {
			eachText(v.Elem(), path, fn)
		}
	case reflect.Slice:
		for i := range v.Len() {
			eachText(v.Index(i), path, fn)
		}
	case reflect.Map:
		for k, e := range v.Seq2() {
			eachText(k, path, fn)
			eachText(e, path, fn)
		}
	case reflect.Struct:
		for i := range v.NumField() {
			if f := v.Type().Field(i); f.IsExported() {
				eachText(v.Field(i), v.Type().Name()+"."+f.Name, fn)
			}
		}
	}
}

// TestEveryPayloadHasCleanText fills each text field of each payload with
// control characters. What a daemon sends has none once parsed. The fields and
// types that stay raw are listed here, so a new one needs a reason.
func TestEveryPayloadHasCleanText(t *testing.T) {
	rawFields := []string{"DirEntry.Name", "DirListingPayload.Dir", "DirChangedPayload.Dir", "DirEnvAsk.Content"}
	rawTypes := []string{
		"HelloPayload", "AttachPayload", "NewPayload", "KillPayload", "ResurrectPayload", "CreatePTYPayload",
		"ReadDirPayload", "WatchDirPayload", "TypeAtPromptPayload", "ExecuteCommandPayload", "RemoteCommandPayload",
		"SessionState", "State", "KittyReplay", "SixelReplay", "HistoryPage",
	}
	for typ := range wireRawTypes {
		if !slices.Contains(rawTypes, typ.Name()) {
			t.Errorf("%s stays raw and is not in this test", typ.Name())
		}
	}
	known := map[string]bool{}
	for _, mk := range wirePayloads {
		in, out := mk(), mk()
		typ := reflect.TypeOf(in).Elem()
		known[typ.Name()] = true
		if wireRawTypes[typ] {
			continue
		}
		fillText(reflect.ValueOf(in).Elem(), 12)
		m, err := NewMessage(MsgWelcome, in)
		if err != nil {
			t.Fatalf("%s: %v", typ.Name(), err)
		}
		if err := m.ParsePayload(out); err != nil {
			t.Fatalf("%s: %v", typ.Name(), err)
		}
		eachText(reflect.ValueOf(out).Elem(), typ.Name(), func(path, s string) {
			switch {
			case s == "":
			case slices.Contains(rawFields, path):
				if s != evilText {
					t.Errorf("%s changed: %q", path, s)
				}
			case !strings.Contains(s, "EVIL"):
				t.Errorf("%s lost its text: %q", path, s)
			case invisible.NoControl(s, true) != s:
				t.Errorf("%s is raw: %q", path, s)
			}
		})
	}
	files, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range files {
		if strings.HasSuffix(name, "_test.go") {
			continue
		}
		f, err := parser.ParseFile(token.NewFileSet(), name, nil, parser.SkipObjectResolution)
		if err != nil {
			t.Fatal(err)
		}
		ast.Inspect(f, func(n ast.Node) bool {
			if s, ok := n.(*ast.TypeSpec); ok && s.Name.IsExported() && strings.HasSuffix(s.Name.Name, "Payload") && !known[s.Name.Name] {
				t.Errorf("%s in %s is not in wirePayloads", s.Name.Name, name)
			}
			return true
		})
	}
}

// TestTheNameOfASessionInAStateIsClean: the state stays as it came, because
// the client sends it back, and only its name is printed.
func TestTheNameOfASessionInAStateIsClean(t *testing.T) {
	raw := &SessionState{Name: evilText, Accent: evilText}
	var a AttachedPayload
	var s StateSyncPayload
	for _, p := range [][2]any{{&AttachedPayload{State: raw}, &a}, {&StateSyncPayload{State: raw}, &s}} {
		m, err := NewMessage(MsgStateSync, p[0])
		if err != nil {
			t.Fatal(err)
		}
		if err := m.ParsePayload(p[1]); err != nil {
			t.Fatal(err)
		}
	}
	for _, st := range []*SessionState{a.State, s.State} {
		if !strings.Contains(st.Name, "EVIL") || invisible.NoControl(st.Name, false) != st.Name {
			t.Errorf("the name is raw: %q", st.Name)
		}
		if st.Accent != evilText {
			t.Errorf("the state changed: %q", st.Accent)
		}
	}
}

// TestANameWithAnEmojiStays: a session is found by its name, so the joiners
// and variation selectors of an emoji and the lines of a note stay.
func TestANameWithAnEmojiStays(t *testing.T) {
	name, note := "\u2764\ufe0f \U0001f469\u200d\U0001f467", "one\n\ttwo"
	m, err := NewMessage(MsgSessionList, &SessionListPayload{Sessions: []SessionInfo{{Name: name, Note: note}}})
	if err != nil {
		t.Fatal(err)
	}
	var out SessionListPayload
	if err := m.ParsePayload(&out); err != nil {
		t.Fatal(err)
	}
	if got := out.Sessions[0]; got.Name != name || got.Note != note {
		t.Errorf("the text changed: %q %q", got.Name, got.Note)
	}
}
