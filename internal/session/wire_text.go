package session

import (
	"reflect"
	"sync"

	"github.com/Gaurav-Gosain/tuios/internal/invisible"
	"tuios.dev/vt/snapshot"
)

var wireRawTypes = map[reflect.Type]bool{
	reflect.TypeFor[HelloPayload]():          true,
	reflect.TypeFor[AttachPayload]():         true,
	reflect.TypeFor[NewPayload]():            true,
	reflect.TypeFor[KillPayload]():           true,
	reflect.TypeFor[ResurrectPayload]():      true,
	reflect.TypeFor[CreatePTYPayload]():      true,
	reflect.TypeFor[ReadDirPayload]():        true,
	reflect.TypeFor[WatchDirPayload]():       true,
	reflect.TypeFor[TypeAtPromptPayload]():   true,
	reflect.TypeFor[ExecuteCommandPayload](): true,
	reflect.TypeFor[RemoteCommandPayload]():  true,
	reflect.TypeFor[SessionState]():          true,
	reflect.TypeFor[TerminalState]():         true,
	reflect.TypeFor[KittyReplay]():           true,
	reflect.TypeFor[SixelReplay]():           true,
	reflect.TypeFor[snapshot.HistoryPage]():  true,
}

var wireHoldsText sync.Map

func cleanWireText(v any) {
	p := reflect.ValueOf(v)
	if p.Kind() != reflect.Pointer || p.IsNil() {
		return
	}
	switch m := v.(type) {
	case *ErrorPayload:
		m.Message, m.Session = invisible.OneLine(m.Message), invisible.OneLine(m.Session)
	case *AttachedPayload:
		cleanStateName(m.State)
	case *StateSyncPayload:
		cleanStateName(m.State)
	}
	cleanWireValue(p.Elem(), false)
}

func cleanStateName(s *SessionState) {
	if s != nil {
		s.Name = invisible.NoControl(s.Name, false)
	}
}

func holdsWireText(t reflect.Type) bool {
	if known, ok := wireHoldsText.Load(t); ok {
		return known.(bool)
	}
	found := findWireText(t, map[reflect.Type]bool{})
	wireHoldsText.Store(t, found)
	return found
}

func findWireText(t reflect.Type, seen map[reflect.Type]bool) bool {
	if wireRawTypes[t] || seen[t] {
		return false
	}
	seen[t] = true
	switch t.Kind() {
	case reflect.String, reflect.Interface:
		return true
	case reflect.Pointer, reflect.Slice, reflect.Array:
		return findWireText(t.Elem(), seen)
	case reflect.Map:
		return findWireText(t.Key(), seen) || findWireText(t.Elem(), seen)
	case reflect.Struct:
		for f := range t.Fields() {
			if f.IsExported() && f.Tag.Get("wire") != "raw" && findWireText(f.Type, seen) {
				return true
			}
		}
	}
	return false
}

func cleanWireValue(v reflect.Value, lines bool) {
	t := v.Type()
	if !holdsWireText(t) {
		return
	}
	switch t.Kind() {
	case reflect.String:
		if s := v.String(); s != "" {
			if c := invisible.NoControl(s, lines); c != s {
				v.SetString(c)
			}
		}
	case reflect.Pointer:
		if !v.IsNil() {
			cleanWireValue(v.Elem(), lines)
		}
	case reflect.Interface:
		if !v.IsNil() {
			v.Set(cleanWireCopy(v.Elem(), lines))
		}
	case reflect.Slice, reflect.Array:
		for i := range v.Len() {
			cleanWireValue(v.Index(i), lines)
		}
	case reflect.Map:
		if v.Len() == 0 {
			return
		}
		out := reflect.MakeMapWithSize(t, v.Len())
		it := v.MapRange()
		for it.Next() {
			out.SetMapIndex(cleanWireCopy(it.Key(), lines), cleanWireCopy(it.Value(), lines))
		}
		v.Set(out)
	case reflect.Struct:
		for i := range t.NumField() {
			f := t.Field(i)
			tag := f.Tag.Get("wire")
			if f.IsExported() && tag != "raw" {
				cleanWireValue(v.Field(i), lines || tag == "lines")
			}
		}
	}
}

func cleanWireCopy(v reflect.Value, lines bool) reflect.Value {
	c := reflect.New(v.Type()).Elem()
	c.Set(v)
	cleanWireValue(c, lines)
	return c
}
