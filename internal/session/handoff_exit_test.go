package session

import (
	"bytes"
	"encoding/gob"
	"reflect"
	"testing"
)

func TestHandoffShellExitCodes(t *testing.T) {
	for _, tc := range []struct {
		name string
		code *int
	}{
		{"zero", new(0)}, {"unknown", nil}, {"failure", new(17)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			before := shellTrack{shellRecord: shellRecord{LastExit: tc.code, History: []shellCommandRecord{
				{Cmdline: "success", Exit: new(0)},
				{Cmdline: "unknown"},
				{Cmdline: "failure", Exit: new(17)},
				{Cmdline: "last", Exit: tc.code},
			}}}
			row := func(i int) int { return i }
			pane := handoffPane{Live: handoffLive{Shell: before.handoffState(row, row)}}
			var decoded handoffPane
			transferExitRecord(t, pane, &decoded)
			var after shellTrack
			after.restore(decoded.Live.Shell)
			checkExitCode(t, "last exit", after.facts().LastExit, tc.code)
			history := after.commandHistory()
			if len(history) != len(before.History) {
				t.Fatalf("got %d commands, want %d", len(history), len(before.History))
			}
			for i, c := range history {
				checkExitCode(t, c.Cmdline, c.Exit, before.History[i].Exit)
			}
		})
	}
}

func transferExitRecord(t *testing.T, src, dst any) {
	t.Helper()
	data, err := encodeGob(src)
	if err != nil {
		t.Fatal(err)
	}
	if err := gob.NewDecoder(bytes.NewReader(data)).Decode(dst); err != nil {
		t.Fatal(err)
	}
}

func checkExitCode(t *testing.T, field string, got, want *int) {
	t.Helper()
	if got == nil && want != nil {
		t.Errorf("%s is unknown, want %d", field, *want)
	}
	if got != nil && want == nil {
		t.Errorf("%s is %d, want unknown", field, *got)
	}
	if got != nil && want != nil && *got != *want {
		t.Errorf("%s is %d, want %d", field, *got, *want)
	}
}

func TestHandoffExitCodesAcrossVersions(t *testing.T) {
	type oldCommand struct {
		Cmdline string
		Exit    *int
	}
	type oldShell struct {
		LastExit *int
		History  []oldCommand
	}
	row := func(i int) int { return i }
	before := shellTrack{shellRecord: shellRecord{LastExit: new(0), History: []shellCommandRecord{
		{Cmdline: "failure", Exit: new(7)},
		{Cmdline: "success", Exit: new(0)},
	}}}
	var legacy oldShell
	transferExitRecord(t, before.handoffState(row, row), &legacy)
	if len(legacy.History) != 2 || legacy.History[1].Cmdline != "success" {
		t.Fatalf("old reader lost commands: %+v", legacy)
	}
	checkExitCode(t, "old reader failure", legacy.History[0].Exit, new(7))
	checkExitCode(t, "old reader success", legacy.History[1].Exit, nil)
	checkExitCode(t, "old reader last exit", legacy.LastExit, nil)
	var decoded shellRecord
	legacy.LastExit = new(7)
	transferExitRecord(t, legacy, &decoded)
	var after shellTrack
	after.restore(decoded)
	checkExitCode(t, "old writer last exit", after.facts().LastExit, new(7))
	history := after.commandHistory()
	if len(history) != 2 {
		t.Fatalf("new reader lost commands: %+v", history)
	}
	checkExitCode(t, "old writer failure", history[0].Exit, new(7))
	checkExitCode(t, "old writer omitted status", history[1].Exit, nil)
}

// TestHandoffPaneNumbersKeepZero: gob leaves out a pointer to zero, so it reads
// back as nil. Each optional number of a pane record needs a flag beside it.
func TestHandoffPaneNumbersKeepZero(t *testing.T) {
	seen := map[reflect.Type]bool{}
	var walk func(reflect.Type)
	walk = func(typ reflect.Type) {
		for typ.Kind() == reflect.Pointer || typ.Kind() == reflect.Slice || typ.Kind() == reflect.Array || typ.Kind() == reflect.Map {
			typ = typ.Elem()
		}
		if typ.Kind() != reflect.Struct || seen[typ] {
			return
		}
		seen[typ] = true
		for f := range typ.Fields() {
			if !f.IsExported() {
				continue
			}
			if f.Type.Kind() == reflect.Pointer && f.Type.Elem().Kind() != reflect.Struct {
				if flag, ok := typ.FieldByName(f.Name + "Zero"); !ok || flag.Type.Kind() != reflect.Bool {
					t.Errorf("%s.%s loses a zero in a live upgrade: add the flag %sZero", typ, f.Name, f.Name)
				}
			}
			walk(f.Type)
		}
	}
	walk(reflect.TypeFor[handoffPane]())
}
