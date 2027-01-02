package app

import (
	"reflect"
	"slices"
	"strconv"
	"strings"

	"github.com/Gaurav-Gosain/tuios/internal/sortx"

	tea "charm.land/bubbletea/v2"

	"github.com/Gaurav-Gosain/tuios/internal/config"
)

type editorKind int

const (
	editorScalar editorKind = iota
	editorList
	editorTable
	editorTables
	editorNamed
	editorNone
)

func derefType(t reflect.Type) reflect.Type {
	for t != nil && t.Kind() == reflect.Pointer {
		t = t.Elem()
	}
	return t
}

func editorKindOf(t reflect.Type) editorKind {
	t = derefType(t)
	if t == nil {
		return editorNone
	}
	switch t.Kind() {
	case reflect.Bool, reflect.Int, reflect.Int32, reflect.Int64, reflect.String:
		return editorScalar
	case reflect.Struct:
		return editorTable
	case reflect.Slice:
		switch derefType(t.Elem()).Kind() {
		case reflect.String, reflect.Int, reflect.Int32, reflect.Int64:
			return editorList
		case reflect.Struct:
			return editorTables
		}
	case reflect.Map:
		if t.Key().Kind() != reflect.String {
			return editorNone
		}
		e := derefType(t.Elem())
		switch {
		case e.Kind() == reflect.String:
			return editorList
		case e.Kind() == reflect.Slice && e.Elem().Kind() == reflect.String:
			return editorList
		case e.Kind() == reflect.Struct:
			return editorNamed
		}
	}
	return editorNone
}

func scalarType(t reflect.Type) string {
	switch derefType(t).Kind() {
	case reflect.Bool:
		return config.OptionBool
	case reflect.Int, reflect.Int32, reflect.Int64:
		return config.OptionInt
	}
	return config.OptionString
}

var humanKeyReplacer = strings.NewReplacer("_", " ", "-", " ")

func humanKey(name string) string {
	words := humanKeyReplacer.Replace(name)
	if words == "" {
		return name
	}
	return strings.ToUpper(words[:1]) + words[1:]
}

func samePattern(pattern, path string) bool {
	a, b := strings.Split(pattern, "."), strings.Split(path, ".")
	return len(a) == len(b) && slices.EqualFunc(a, b, func(p, s string) bool { return p == "NAME" || p == s })
}

func schemaKeyFor(path string) (config.FileKey, bool) {
	k, ok := config.LookupFileKey(path)
	if !ok || !samePattern(k.Path, path) {
		return config.FileKey{}, false
	}
	return k, true
}

func (m *OS) editorItem(k config.FileKey, path, label string) settingItem {
	t, _ := config.FileKeyType(path)
	desc := k.Description
	item := settingItem{Path: path, Label: label, Desc: desc, Control: controlEnum}
	switch editorKindOf(t) {
	case editorList:
		accepted := k.Accepted
		if !samePattern(k.Path, path) {
			accepted = nil
		}
		item.Desc += " Press enter to edit the list."
		item.value = func(m *OS) string { return itemCount(len(config.FileKeyItems(m.UserConfig, path)), m.fileKeySet(path)) }
		item.activate = func(m *OS) tea.Cmd {
			m.pushSettingsPage(label, func(m *OS) []settingItem { return m.listRows(k, path, accepted) })
			return nil
		}
	case editorTable:
		item.Desc += " Press enter to edit it."
		item.value = func(m *OS) string {
			if m.fileKeySet(path) {
				return "set"
			}
			return "not set"
		}
		item.activate = func(m *OS) tea.Cmd {
			m.pushSettingsPage(label, func(m *OS) []settingItem { return m.tableRows(k, path, "") })
			return nil
		}
	case editorTables:
		item.Desc += " Press enter to list them."
		item.value = func(m *OS) string { return countWord(config.FileKeyLen(m.UserConfig, path)) }
		item.activate = func(m *OS) tea.Cmd {
			m.pushSettingsPage(label, func(m *OS) []settingItem { return m.tablesRows(k, path) })
			return nil
		}
	case editorNamed:
		item.Desc += " Press enter to list them."
		item.value = func(m *OS) string { return countWord(len(config.FileKeyNames(m.UserConfig, path))) }
		item.activate = func(m *OS) tea.Cmd {
			m.pushSettingsPage(label, func(m *OS) []settingItem {
				return m.namedRows(path, func(m *OS, name string) []settingItem {
					entry := fileKeyEntry(path, name)
					return m.tableRows(k, entry, entry)
				})
			})
			return nil
		}
	default:
		item.Control = controlStatus
		item.Desc += " Set it in config.toml."
		item.value = func(*OS) string { return "in config.toml" }
	}
	return item
}

func itemCount(n int, set bool) string {
	switch {
	case n == 0 && !set:
		return "default"
	case n == 1:
		return "1 item"
	}
	return strconv.Itoa(n) + " items"
}

func (m *OS) setItems(k config.FileKey, path string, items []string) {
	if !m.writeFileKey(path, func(cfg *config.UserConfig) error { return config.SetFileKeyItems(cfg, path, items) }) {
		return
	}
	if items != nil && len(items) == 0 && !config.FileKeyKeepsEmpty(path) && len(defaultItems(k)) > 0 {
		m.ShowNotification("This list cannot be empty in config.toml. The default applies again: "+k.Default+".", "info", m.Settings.NotificationDuration)
	}
}

func defaultItems(k config.FileKey) []string {
	if k.Path == "keybindings.repeat" && k.Default == "built in" {
		return slices.Clone(config.DefaultPrefixRepeat)
	}
	inner, ok := strings.CutPrefix(k.Default, "[")
	if !ok {
		return nil
	}
	var out []string
	for part := range strings.SplitSeq(strings.TrimSuffix(inner, "]"), ",") {
		part = strings.TrimSpace(part)
		if s, err := strconv.Unquote(part); err == nil {
			out = append(out, s)
		} else if part != "" {
			out = append(out, part)
		}
	}
	return out
}

func (m *OS) effectiveItems(k config.FileKey, path string) []string {
	if m.fileKeySet(path) {
		return config.FileKeyItems(m.UserConfig, path)
	}
	return defaultItems(k)
}

func (m *OS) listRows(k config.FileKey, path string, accepted []string) []settingItem {
	items := m.effectiveItems(k, path)
	var rows []settingItem
	if len(accepted) > 0 {
		shown := append(slices.Clone(accepted), sortx.DeleteFunc(slices.Clone(items), func(s string) bool { return slices.Contains(accepted, s) })...)
		for _, v := range shown {
			rows = append(rows, settingItem{
				Label:   v,
				Desc:    k.Description,
				Control: controlBool,
				boolVal: func(m *OS) bool { return slices.Contains(m.effectiveItems(k, path), v) },
				adjust: func(m *OS, _ int) {
					now := m.effectiveItems(k, path)
					if i := slices.Index(now, v); i >= 0 {
						m.setItems(k, path, slices.Delete(now, i, i+1))
						return
					}
					m.setItems(k, path, append(now, v))
				},
			})
		}
	} else {
		for i, it := range items {
			rows = append(rows, settingItem{
				Label:   "Item " + strconv.Itoa(i+1),
				Desc:    k.Description + " Clear the text to remove the item.",
				Control: controlString,
				value:   func(*OS) string { return it },
				setStr: func(m *OS, v string) {
					now := m.effectiveItems(k, path)
					if i >= len(now) {
						return
					}
					if strings.TrimSpace(v) == "" {
						now = slices.Delete(now, i, i+1)
					} else {
						now[i] = v
					}
					m.setItems(k, path, now)
				},
			})
		}
		placeholder := "text"
		switch t, _ := config.FileKeyType(path); {
		case derefType(t).Kind() == reflect.Map:
			placeholder = "name = value"
		case derefType(t).Kind() == reflect.Slice && derefType(t.Elem()).Kind() != reflect.String:
			placeholder = "number"
		}
		rows = append(rows, settingItem{
			Label:       "Add an item",
			Desc:        "Type the new item and press enter.",
			Control:     controlString,
			Placeholder: placeholder,
			Unset:       "(" + placeholder + ")",
			value:       func(*OS) string { return "" },
			setStr: func(m *OS, v string) {
				if strings.TrimSpace(v) == "" {
					return
				}
				m.setItems(k, path, append(m.effectiveItems(k, path), v))
			},
		})
	}
	if m.fileKeySet(path) {
		rows = append(rows, settingItem{
			Label:   "Use the default",
			Desc:    "Remove the list from config.toml. The default is " + k.Default + ".",
			Control: controlEnum,
			value:   func(*OS) string { return "reset" },
			activate: func(m *OS) tea.Cmd {
				m.setItems(k, path, nil)
				return m.persistSettings()
			},
		})
	}
	return rows
}

func (m *OS) tableRows(k config.FileKey, path, removable string) []settingItem {
	t, _ := config.FileKeyType(path)
	var rows []settingItem
	for _, f := range config.FileKeyFields(t) {
		sub := path + "." + f.Name
		fk, exact := schemaKeyFor(sub)
		if !exact {
			fk = config.FileKey{Path: sub, Type: scalarType(f.Type), Section: k.Section, Description: k.Description}
		}
		if editorKindOf(f.Type) == editorScalar {
			if item, ok := m.fileKeyItem(fk, sub); ok {
				item.Label = humanKey(f.Name)
				rows = append(rows, item)
			}
			continue
		}
		rows = append(rows, m.editorItem(fk, sub, humanKey(f.Name)))
	}
	if removable != "" {
		rows = append(rows, m.removeEntryItem(removable))
	}
	return rows
}

func (m *OS) removeEntryItem(path string) settingItem {
	return settingItem{
		Label:   "Remove this entry",
		Desc:    "Remove the entry from config.toml. Press enter.",
		Control: controlEnum,
		value:   func(*OS) string { return "remove" },
		activate: func(m *OS) tea.Cmd {
			if !m.writeFileKey(path, func(cfg *config.UserConfig) error { return config.RemoveFileKeyEntry(cfg, path) }) {
				return nil
			}
			m.forgetRemovedEntry(path)
			m.popSettingsPage()
			return m.persistSettings()
		},
	}
}

func (m *OS) forgetRemovedEntry(path string) {
	parts := config.SplitFileKey(path)
	n := len(parts) - 1
	parent, name := parts[:n], parts[n]
	t, _ := config.FileKeyType(config.JoinFileKey(parent...))
	list := editorKindOf(t) == editorTables
	removed, _ := strconv.Atoi(name)
	m.settingsUndo = sortx.DeleteFunc(m.settingsUndo, func(e settingsUndoEntry) bool {
		key := config.SplitFileKey(e.path)
		if len(key) <= n || !slices.Equal(key[:n], parent) {
			return false
		}
		if !list {
			return key[n] == name
		}
		i, err := strconv.Atoi(key[n])
		return err == nil && i >= removed
	})
}

func entryLabel(cfg *config.UserConfig, path string, i int) string {
	t, _ := config.FileKeyType(path)
	for _, f := range config.FileKeyFields(t) {
		if derefType(f.Type).Kind() != reflect.String {
			continue
		}
		if v := config.FileKeyText(cfg, path+"."+f.Name); v != "" {
			return strconv.Itoa(i+1) + ". " + v
		}
	}
	return strconv.Itoa(i+1) + ". (empty)"
}

func (m *OS) tablesRows(k config.FileKey, path string) []settingItem {
	var rows []settingItem
	n := config.FileKeyLen(m.UserConfig, path)
	for i := range n {
		entry := path + "." + strconv.Itoa(i)
		title := entryLabel(m.UserConfig, entry, i)
		rows = append(rows, settingItem{
			Label:   title,
			Desc:    k.Description + " Press enter to edit it.",
			Control: controlEnum,
			value:   func(*OS) string { return "edit" },
			activate: func(m *OS) tea.Cmd {
				m.pushSettingsPage(title, func(m *OS) []settingItem { return m.tableRows(k, entry, entry) })
				return nil
			},
		})
	}
	rows = append(rows, settingItem{
		Label:   "Add an entry",
		Desc:    k.Description + " Press enter to add one. The new entry opens.",
		Control: controlEnum,
		value:   func(*OS) string { return "add" },
		activate: func(m *OS) tea.Cmd {
			if !m.writeFileKey(path, func(cfg *config.UserConfig) error { return config.AddFileKeyEntry(cfg, path, "") }) {
				return nil
			}
			n := config.FileKeyLen(m.UserConfig, path)
			entry := path + "." + strconv.Itoa(n-1)
			m.pushSettingsPage("Entry "+strconv.Itoa(n), func(m *OS) []settingItem { return m.tableRows(k, entry, entry) })
			return m.persistSettings()
		},
	})
	return rows
}

func (m *OS) namedRows(path string, entry func(m *OS, name string) []settingItem) []settingItem {
	var rows []settingItem
	for _, name := range config.FileKeyNames(m.UserConfig, path) {
		if path == "hosts" && name == config.LinkPolicyDefaultName {
			continue
		}
		rows = append(rows, settingItem{
			Label:   name,
			Desc:    "Press enter to change " + name + ".",
			Control: controlEnum,
			value:   func(*OS) string { return "edit" },
			activate: func(m *OS) tea.Cmd {
				m.pushSettingsPage(name, func(m *OS) []settingItem { return entry(m, name) })
				return nil
			},
		})
	}
	rows = append(rows, settingItem{
		Label:       "Add",
		Desc:        "Type a name and press enter. The new entry opens.",
		Control:     controlString,
		Placeholder: "name",
		Unset:       "(type a name)",
		value:       func(*OS) string { return "" },
		setStr: func(m *OS, v string) {
			v = strings.TrimSpace(v)
			if v == "" {
				return
			}
			if !m.writeFileKey(path, func(cfg *config.UserConfig) error { return config.AddFileKeyEntry(cfg, path, v) }) {
				return
			}
			m.pushSettingsPage(v, func(m *OS) []settingItem { return entry(m, v) })
		},
	})
	return rows
}
