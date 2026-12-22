//go:build linux

package atspi

import (
	"errors"
	"testing"

	"github.com/godbus/dbus/v5"
)

// TestACallWithBadArgumentsIsRefused: a program on the accessibility bus can
// call a method with too few arguments or with arguments of another type. The
// caller gets an error, and tuios goes on. A handler that panics gives an
// error too.
func TestACallWithBadArgumentsIsRefused(t *testing.T) {
	o := object{b: &Bridge{}, path: rootPath}
	for name, c := range map[string]struct {
		table table
		good  []any
	}{
		"GetChildAtIndex":      {o.accessible(), []any{int32(0)}},
		"GetText":              {o.text(), []any{int32(0), int32(1)}},
		"GetCharacterAtOffset": {o.text(), []any{int32(0)}},
		"GetStringAtOffset":    {o.text(), []any{int32(0), uint32(0)}},
		"GetTextAtOffset":      {o.text(), []any{int32(0), uint32(0)}},
		"Get":                  {o.properties(), []any{ifAcc, "Name"}},
		"GetAll":               {o.properties(), []any{ifAcc}},
		"Set":                  {o.properties(), []any{ifApp, "Id", dbus.MakeVariant(int32(1))}},
	} {
		m, _ := c.table.LookupMethod(name)
		for n := range c.good {
			bad := append([]any(nil), c.good...)
			bad[n] = 1.5
			for _, args := range [][]any{c.good[:n], bad} {
				if _, err := m.Call(args...); !isInvalidArg(err) {
					t.Errorf("%s(%v) gave %v, want InvalidArgs", name, args, err)
				}
			}
		}
	}
	m, _ := o.properties().LookupMethod("Set")
	if _, err := m.Call(ifApp, "Id", dbus.MakeVariant(int32(7))); err != nil || o.b.appID != 7 {
		t.Errorf("a good Set gave %v and set the id to %d, want 7", err, o.b.appID)
	}
	broken := ret(func([]any) any { panic("no such part") })
	if _, err := broken.Call(); err == nil {
		t.Error("a handler that panics gave no error")
	}
}

func isInvalidArg(err error) bool {
	e, ok := errors.AsType[dbus.Error](err)
	return ok && e.Name == dbus.ErrMsgInvalidArg.Name
}
