//go:build linux

package atspi

import (
	"reflect"
	"strings"

	"github.com/godbus/dbus/v5"

	"github.com/Gaurav-Gosain/tuios/internal/a11y"
	"github.com/Gaurav-Gosain/tuios/internal/errfmt"
)

type relation struct {
	Type    uint32
	Targets []ref
}

type cacheItem struct {
	Self, App, Parent ref
	Index, Count      int32
	Ifaces            []string
	Name              string
	Role              uint32
	Desc              string
	States            []uint32
}

type call struct {
	in  []any
	out []any
	fn  func(body []any) ([]any, error)
}

func (c call) Call(args ...any) (out []any, err error) {
	if len(args) < len(c.in) {
		return nil, dbus.ErrMsgInvalidArg
	}
	for i, want := range c.in {
		if reflect.TypeOf(args[i]) != reflect.TypeOf(want) {
			return nil, dbus.ErrMsgInvalidArg
		}
	}
	defer func() {
		if r := recover(); r != nil {
			out, err = nil, dbus.MakeFailedError(errfmt.Errorf("the call failed: %v", r))
		}
	}()
	return c.fn(args)
}

func (c call) takes(in ...any) call {
	c.in = in
	return c
}

func (c call) NumArguments() int     { return 0 }
func (c call) NumReturns() int       { return len(c.out) }
func (c call) ArgumentValue(int) any { return nil }
func (c call) ReturnValue(i int) any { return c.out[i] }

func (c call) DecodeArguments(_ *dbus.Conn, _ string, _ *dbus.Message, body []any) ([]any, error) {
	return body, nil
}

type table map[string]call

func (t table) LookupMethod(name string) (dbus.Method, bool) {
	c, ok := t[name]
	return c, ok
}

type object struct {
	b    *Bridge
	path dbus.ObjectPath
}

func (b *Bridge) LookupObject(path dbus.ObjectPath) (dbus.ServerObject, bool) {
	if path == cachePath {
		return object{b, path}, true
	}
	b.mu.Lock()
	_, ok := b.ids[path]
	b.mu.Unlock()
	return object{b, path}, ok
}

func (o object) LookupInterface(name string) (dbus.Interface, bool) {
	if o.path == cachePath {
		if name == "org.a11y.atspi.Cache" {
			return table{"GetItems": ret(func([]any) any { return []cacheItem{} })}, true
		}
		return nil, false
	}
	switch name {
	case ifAcc:
		return o.accessible(), true
	case ifApp:
		if o.path == rootPath {
			return table{"GetLocale": ret(func([]any) any { return "" })}, true
		}
	case ifText:
		if o.view().node.Role == a11y.RoleTerminal {
			return o.text(), true
		}
	case ifProps:
		return o.properties(), true
	case ifIntro:
		return table{"Introspect": ret(func([]any) any { return o.introspect() })}, true
	}
	return nil, false
}

func ret(f func(body []any) any) call {
	return call{out: []any{nil}, fn: func(body []any) ([]any, error) { return []any{f(body)}, nil }}
}

type view struct {
	node   a11y.Node
	parent ref
	kids   []ref
	index  int32
	ok     bool
}

func (o object) view() view {
	b := o.b
	b.mu.Lock()
	defer b.mu.Unlock()
	me := b.conn.Names()[0]
	id := b.ids[o.path]
	n, parent, ok := b.tree.Find(id)
	if !ok {
		return view{}
	}
	v := view{node: *n, ok: true, parent: b.parent}
	if parent != "" {
		v.parent = ref{me, b.paths[parent]}
		if p, _, ok := b.tree.Find(parent); ok {
			for i := range p.Kids {
				if p.Kids[i].ID == id {
					v.index = int32(i)
				}
			}
		}
	}
	for _, k := range n.Kids {
		v.kids = append(v.kids, ref{me, b.paths[k.ID]})
	}
	return v
}

func (o object) accessible() table {
	me := func() string { return o.b.conn.Names()[0] }
	return table{
		"GetChildAtIndex": ret(func(body []any) any {
			v := o.view()
			i, _ := body[0].(int32)
			if i < 0 || int(i) >= len(v.kids) {
				return ref{me(), "/org/a11y/atspi/null"}
			}
			return v.kids[i]
		}).takes(int32(0)),
		"GetChildren":          ret(func([]any) any { return append([]ref{}, o.view().kids...) }),
		"GetIndexInParent":     ret(func([]any) any { return o.view().index }),
		"GetRelationSet":       ret(func([]any) any { return []relation{} }),
		"GetRole":              ret(func([]any) any { return uint32(o.view().node.Role) }),
		"GetRoleName":          ret(func([]any) any { return roleName(o.view().node.Role) }),
		"GetLocalizedRoleName": ret(func([]any) any { return roleName(o.view().node.Role) }),
		"GetState":             ret(func([]any) any { s := uint64(o.view().node.States); return []uint32{uint32(s), uint32(s >> 32)} }),
		"GetAttributes":        ret(func([]any) any { return map[string]string{} }),
		"GetApplication":       ret(func([]any) any { return ref{me(), rootPath} }),
		"GetInterfaces":        ret(func([]any) any { return o.ifaces() }),
	}
}

func (o object) ifaces() []string {
	if o.path == rootPath {
		return []string{ifAcc, ifApp}
	}
	if o.view().node.Role == a11y.RoleTerminal {
		return []string{ifAcc, ifText}
	}
	return []string{ifAcc}
}

const (
	granChar = 0
	granLine = 3
)

func (o object) text() table {
	runes := func() []rune { return []rune(o.view().node.Text) }
	span := func(r []rune, from, to int32) string {
		if to < 0 || int(to) > len(r) {
			to = int32(len(r))
		}
		from = max(from, 0)
		if from >= to {
			return ""
		}
		return string(r[from:to])
	}
	at := func(body []any) ([]any, error) {
		r := runes()
		off, _ := body[0].(int32)
		kind, _ := body[1].(uint32)
		if off < 0 || int(off) > len(r) {
			return []any{"", int32(0), int32(0)}, nil
		}
		if kind == granChar {
			if int(off) == len(r) {
				return []any{"", off, off}, nil
			}
			return []any{string(r[off]), off, off + 1}, nil
		}
		s := string(r)
		lo := strings.LastIndexByte(s[:len(string(r[:off]))], '\n') + 1
		hi := len(s)
		if i := strings.IndexByte(s[lo:], '\n'); i >= 0 {
			hi = lo + i + 1
		}
		start := int32(len([]rune(s[:lo])))
		end := int32(len([]rune(s[:hi])))
		return []any{s[lo:hi], start, end}, nil
	}
	three := []any{"", int32(0), int32(0)}
	return table{
		"GetText": ret(func(body []any) any {
			from, _ := body[0].(int32)
			to, _ := body[1].(int32)
			return span(runes(), from, to)
		}).takes(int32(0), int32(0)),
		"GetCharacterAtOffset": ret(func(body []any) any {
			r := runes()
			off, _ := body[0].(int32)
			if off < 0 || int(off) >= len(r) {
				return int32(0)
			}
			return int32(r[off])
		}).takes(int32(0)),
		"GetStringAtOffset": {in: []any{int32(0), uint32(0)}, out: three, fn: at},
		"GetTextAtOffset":   {in: []any{int32(0), uint32(0)}, out: three, fn: at},
		"GetCaretOffset":    ret(func([]any) any { return int32(o.view().node.Caret) }),
		"SetCaretOffset":    ret(func([]any) any { return false }),
		"GetNSelections":    ret(func([]any) any { return int32(0) }),
	}
}

func (o object) prop(iface, name string) (any, bool) {
	v := o.view()
	switch iface + "." + name {
	case ifAcc + ".Name":
		return v.node.Name, true
	case ifAcc + ".Description":
		return v.node.Desc, true
	case ifAcc + ".Parent":
		return v.parent, true
	case ifAcc + ".ChildCount":
		return int32(len(v.kids)), true
	case ifAcc + ".Locale":
		return "", true
	case ifAcc + ".AccessibleId":
		return v.node.ID, true
	case ifAcc + ".HelpText":
		return "", true
	case ifText + ".CharacterCount":
		return int32(len([]rune(v.node.Text))), true
	case ifText + ".CaretOffset":
		return int32(v.node.Caret), true
	case ifApp + ".ToolkitName":
		return "tuios", true
	case ifApp + ".Version":
		return "1", true
	case ifApp + ".AtspiVersion":
		return "2.1", true
	case ifApp + ".Id":
		o.b.mu.Lock()
		defer o.b.mu.Unlock()
		return o.b.appID, true
	}
	return nil, false
}

var propNames = map[string][]string{
	ifAcc:  {"Name", "Description", "Parent", "ChildCount", "Locale", "AccessibleId", "HelpText"},
	ifApp:  {"ToolkitName", "Version", "AtspiVersion", "Id"},
	ifText: {"CharacterCount", "CaretOffset"},
}

func (o object) properties() table {
	return table{
		"Get": {in: []any{"", ""}, out: []any{dbus.Variant{}}, fn: func(body []any) ([]any, error) {
			iface, _ := body[0].(string)
			name, _ := body[1].(string)
			v, ok := o.prop(iface, name)
			if !ok {
				return nil, dbus.MakeFailedError(errUnknownProp)
			}
			return []any{dbus.MakeVariant(v)}, nil
		}},
		"GetAll": ret(func(body []any) any {
			iface, _ := body[0].(string)
			out := map[string]dbus.Variant{}
			for _, n := range propNames[iface] {
				if v, ok := o.prop(iface, n); ok {
					out[n] = dbus.MakeVariant(v)
				}
			}
			return out
		}).takes(""),
		"Set": {in: []any{"", "", dbus.Variant{}}, fn: func(body []any) ([]any, error) {
			iface, _ := body[0].(string)
			name, _ := body[1].(string)
			if v, ok := body[2].(dbus.Variant); ok && iface == ifApp && name == "Id" {
				if id, ok := v.Value().(int32); ok {
					o.b.mu.Lock()
					o.b.appID = id
					o.b.mu.Unlock()
				}
			}
			return nil, nil
		}},
	}
}

func (o object) introspect() string {
	s := "<node>"
	for _, i := range append(o.ifaces(), ifProps, ifIntro) {
		s += "<interface name=\"" + i + "\"/>"
	}
	return s + "</node>"
}

func roleName(r a11y.Role) string {
	switch r {
	case a11y.RoleApplication:
		return "application"
	case a11y.RoleFrame:
		return "frame"
	case a11y.RoleTerminal:
		return "terminal"
	case a11y.RoleDialog:
		return "dialog"
	case a11y.RoleList:
		return "list"
	case a11y.RoleListItem:
		return "list item"
	case a11y.RoleMenu:
		return "menu"
	case a11y.RoleMenuItem:
		return "menu item"
	}
	return "unknown"
}
