package phonetest

import (
	"fmt"
	"hash/fnv"
	"reflect"
	"slices"
	"strings"

	"github.com/Gaurav-Gosain/mygo/v2/ui"

	"github.com/Gaurav-Gosain/tuios/cmd/tuios-mobile/phone"
	"github.com/Gaurav-Gosain/tuios/internal/appui"
)

// Unbroken are texts without a place to break: a word, a path, a link and a hash.
var Unbroken = []string{
	strings.Repeat("Wort", 75),
	"/home/me/dev/" + strings.Repeat("a-folder-with-a-long-name/", 6) + "file_with_a_long_name_too.go",
	"https://example.com/" + strings.Repeat("abcdef0123456789", 9) + "?query=" + strings.Repeat("x", 60),
	"fd9e4140b5529830208e04775c22f345d1a7c3b9",
}

// written are the fields with text of a person, an agent or a machine.
var written = []string{
	"Name", "Title", "DisplayName", "CustomName", "Message", "Reason", "Summary", "Text", "Target", "Command", "Description", "Plan", "Subject",
	"Preview", "Label", "Detail", "Question", "Answer", "Options", "Header", "Advice", "Note", "Project", "FromName", "ToName", "Now", "Last",
	"Result", "LastStep", "Next", "File", "To", "Cwd", "Old", "New", "Status.Text",
}

// Strain puts a text of Unbroken into v, and into what v holds, wherever a
// person, an agent or a machine writes: v is a pointer.
func Strain(v any) { strain(reflect.ValueOf(v), "") }

func strain(v reflect.Value, field string) {
	switch v.Kind() {
	case reflect.Pointer, reflect.Interface:
		if v.IsNil() {
			return
		}
		if v.Kind() == reflect.Interface {
			if s, ok := v.Interface().(string); ok && v.CanSet() && slices.Contains(written, field) {
				v.Set(reflect.ValueOf(unbroken(s)))
			}
			return
		}
		strain(v.Elem(), field)
	case reflect.Struct:
		for i := range v.NumField() {
			if f := v.Type().Field(i); f.IsExported() {
				strain(v.Field(i), f.Name)
			}
		}
	case reflect.Slice, reflect.Array:
		for i := range v.Len() {
			strain(v.Index(i), field)
		}
	case reflect.Map:
		for _, k := range v.MapKeys() {
			x := reflect.New(v.Type().Elem()).Elem()
			x.Set(v.MapIndex(k))
			if s, ok := x.Interface().(string); ok && k.String() == "prompt" {
				x.Set(reflect.ValueOf(unbroken(s)))
			}
			strain(x, field)
			v.SetMapIndex(k, x)
		}
	case reflect.String:
		if v.CanSet() && v.Len() > 0 && slices.Contains(written, field) {
			v.SetString(unbroken(v.String()))
		}
	}
}

func unbroken(s string) string {
	h := fnv.New32a()
	_, _ = h.Write([]byte(s))
	n := int(h.Sum32() % 8)
	if long := Unbroken[n%4]; n < 4 {
		return long + " " + s
	} else {
		return s + " " + long
	}
}

// Strain puts the texts of Unbroken into the data of the machines and the
// conversations.
func (b *Backend) Strain() {
	b.mu.Lock()
	defer b.mu.Unlock()
	for i := range b.Machines {
		st := &b.Machines[i].State
		Strain(&st.Agents)
		Strain(&st.Items)
		st.Inbox = appui.BuildInbox(st.Agents, st.Items)
		if b.Machines[i].Advice != "" {
			b.Machines[i].Advice = unbroken(b.Machines[i].Advice)
		}
		b.Machines[i].Status.Text = unbroken(b.Machines[i].Status.Text)
	}
	for _, v := range []any{&b.Waiting, &b.Asks, &b.Messages, &b.Panes, &b.Tasks, &b.Prompts, &b.Approvals, &b.Talks} {
		Strain(v)
	}
}

// Sides says what starts left of a window of size win or ends right of it. What
// is in a part that moves sideways may, and that part may not. Of a part with
// pages side by side, the pages that do not show may.
func (p *Page) Sides(tt *ui.Tester, win ui.Size, in ui.Insets) []string {
	var out []string
	var wide, pages []ui.Rect
	for _, m := range p.marks {
		b := shownAt(m.el)
		switch {
		case b.W <= 0 || b.H <= 0:
		case m.as == phone.MarkWide:
			wide = append(wide, b)
		case m.as == phone.MarkPages:
			pages = append(pages, b)
		}
	}
	all := tt.AccessAll()
	for _, n := range all {
		if n.Role == ui.RoleTable && !n.Offscreen {
			b, whole := n.Bounds, n.UnclippedBounds
			b.Y, b.H = whole.Y, whole.H
			wide = append(wide, b)
		}
	}
	left, right := in.Left-slack, win.Width-in.Right+slack
	check := func(what string, b ui.Rect, box bool) {
		if b.W <= 0 || b.H <= 0 || b.Y > win.Height || b.Y+b.H < 0 || b.X >= left && b.X+b.W <= right {
			return
		}
		mid := b.Y + b.H/2
		if !box && slices.ContainsFunc(wide, func(w ui.Rect) bool { return mid >= w.Y && mid <= w.Y+w.H }) {
			return
		}
		if !box && slices.ContainsFunc(pages, func(w ui.Rect) bool {
			return b.X+b.W <= w.X+slack || b.X >= w.X+w.W-slack || what == "" && b.W >= 2*w.W
		}) {
			return
		}
		if r := []rune(what); len(r) > 60 {
			what = string(r[:60]) + "..."
		}
		if s := fmt.Sprintf("%q goes from %.0f to %.0f", what, b.X, b.X+b.W); !slices.Contains(out, s) {
			out = append(out, s)
		}
	}
	for _, w := range slices.Concat(wide, pages) {
		check("a part that moves sideways", w, true)
	}
	for _, t := range p.texts {
		check(ui.Untrack(t.text), shownAt(t.el), false)
	}
	for _, n := range all {
		if !n.Offscreen {
			check(n.Name, n.UnclippedBounds, false)
		}
	}
	return out
}
