//go:build ignore

package main

import (
	"bytes"
	"compress/gzip"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"os"
	"slices"
	"strings"
)

type dumpAction struct {
	Name        string   `json:"n"`
	Desc        string   `json:"d,omitempty"`
	Count       uint8    `json:"c,omitempty"`
	Run         uint8    `json:"r,omitempty"`
	Hidden      bool     `json:"h,omitempty"`
	Aliases     []string `json:"a,omitempty"`
	GUI         bool     `json:"g,omitempty"`
	Repeat      bool     `json:"p,omitempty"`
	MobileLabel string   `json:"ml,omitempty"`
	MobileOrder uint8    `json:"mo,omitempty"`
}

type dumpFileKey struct {
	Path        string   `json:"p"`
	Type        string   `json:"t,omitempty"`
	Section     string   `json:"s,omitempty"`
	Description string   `json:"d,omitempty"`
	Default     string   `json:"df,omitempty"`
	Accepted    []string `json:"a,omitempty"`
	FileOnly    string   `json:"fo,omitempty"`
	DockLook    bool     `json:"dl,omitempty"`
}

type encoder struct {
	buf bytes.Buffer
	tmp [binary.MaxVarintLen64]byte
}

func (e *encoder) uvarint(v uint64) {
	n := binary.PutUvarint(e.tmp[:], v)
	e.buf.Write(e.tmp[:n])
}

func (e *encoder) byte(b byte) {
	e.buf.WriteByte(b)
}

func (e *encoder) str(s string) {
	e.uvarint(uint64(len(s)))
	e.buf.WriteString(s)
}

func (e *encoder) strs(ss []string) {
	e.uvarint(uint64(len(ss)))
	for _, s := range ss {
		e.str(s)
	}
}

func (e *encoder) strMap(m map[string]string) {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	e.uvarint(uint64(len(keys)))
	for _, k := range keys {
		e.str(k)
		e.str(m[k])
	}
}

func writeGZ(path string, raw []byte) int {
	var gz bytes.Buffer
	w, err := gzip.NewWriterLevel(&gz, gzip.BestCompression)
	if err != nil {
		panic(err)
	}
	if _, err := w.Write(raw); err != nil {
		panic(err)
	}
	if err := w.Close(); err != nil {
		panic(err)
	}
	if err := os.WriteFile(path, gz.Bytes(), 0o644); err != nil {
		panic(err)
	}
	return gz.Len()
}

func genActions() {
	raw, err := os.ReadFile("actions_data.json")
	if err != nil {
		panic(err)
	}
	var acts []dumpAction
	if err := json.Unmarshal(raw, &acts); err != nil {
		panic(err)
	}
	var e encoder
	e.uvarint(uint64(len(acts)))
	for _, a := range acts {
		e.str(a.Name)
		e.str(a.Desc)
		e.byte(a.Count)
		var flags byte = a.Run & 0x3
		if a.Hidden {
			flags |= 1 << 2
		}
		if a.GUI {
			flags |= 1 << 3
		}
		if a.Repeat {
			flags |= 1 << 4
		}
		if a.MobileOrder > 0 {
			flags |= 1 << 5
		}
		if len(a.Aliases) > 0 {
			flags |= 1 << 6
		}
		e.byte(flags)
		if len(a.Aliases) > 0 {
			e.strs(a.Aliases)
		}
		if a.MobileOrder > 0 {
			e.str(a.MobileLabel)
			e.byte(a.MobileOrder)
		}
	}
	gzLen := writeGZ("actions.bin.gz", e.buf.Bytes())
	fmt.Printf("wrote actions.bin.gz: %d raw -> %d gz bytes (%d entries)\n", e.buf.Len(), gzLen, len(acts))
}

func genFileKeys() {
	raw, err := os.ReadFile("file_keys_data.json")
	if err != nil {
		panic(err)
	}
	var keys []dumpFileKey
	if err := json.Unmarshal(raw, &keys); err != nil {
		panic(err)
	}
	var e encoder
	e.uvarint(uint64(len(keys)))
	for _, k := range keys {
		if k.DockLook {
			e.byte(1)
			e.str(k.Path)
			continue
		}
		if k.Section == "" {
			k.Section, _, _ = strings.Cut(k.Path, ".")
		}
		e.byte(0)
		e.str(k.Path)
		e.str(k.Type)
		e.str(k.Section)
		e.str(k.Description)
		e.str(k.Default)
		e.strs(k.Accepted)
		e.str(k.FileOnly)
	}
	gzLen := writeGZ("file_keys.bin.gz", e.buf.Bytes())
	fmt.Printf("wrote file_keys.bin.gz: %d raw -> %d gz bytes (%d entries)\n", e.buf.Len(), gzLen, len(keys))
}

type dumpExtraTables struct {
	LookKeys              []string                     `json:"look_keys"`
	LookFileKeys          []dumpLookFileKey            `json:"look_file_keys"`
	GuestPrograms         []dumpGuestProgram           `json:"guest_programs"`
	GUIActionDescriptions map[string]string            `json:"gui_action_descriptions"`
	GUIMenuIDs            map[string]string            `json:"gui_menu_ids"`
	ScopedDescriptions    map[string]map[string]string `json:"scoped_descriptions"`
	OSReserved            map[string][]dumpReservedKey `json:"os_reserved"`
	Ambiguities           []dumpAmbiguity              `json:"ambiguities"`
}

type dumpLookFileKey struct {
	Path        string   `json:"p"`
	Kind        string   `json:"kind,omitempty"`
	Type        string   `json:"t,omitempty"`
	Description string   `json:"d,omitempty"`
	Default     string   `json:"df,omitempty"`
	Accepted    []string `json:"a,omitempty"`
	MaxBytes    int      `json:"mb,omitempty"`
	MaxItems    int      `json:"mi,omitempty"`
}

type dumpGuestProgram struct {
	Name  string            `json:"name"`
	Comms []string          `json:"comms"`
	Keys  map[string]string `json:"keys"`
	Note  string            `json:"note"`
}

type dumpReservedKey struct {
	Key    string `json:"key"`
	Reason string `json:"reason"`
	Owner  string `json:"owner,omitempty"`
}

type dumpAmbiguity struct {
	Keys      []string `json:"keys"`
	Byte      byte     `json:"byte"`
	Separable bool     `json:"separable"`
	Why       string   `json:"why"`
}

func genExtraTables() {
	raw, err := os.ReadFile("extra_tables.json")
	if err != nil {
		panic(err)
	}
	var d dumpExtraTables
	if err := json.Unmarshal(raw, &d); err != nil {
		panic(err)
	}
	var e encoder
	e.strs(d.LookKeys)

	e.uvarint(uint64(len(d.LookFileKeys)))
	for _, k := range d.LookFileKeys {
		e.str(k.Path)
		var tag byte
		switch k.Kind {
		case "dock_left":
			tag = 1
		case "dock_center":
			tag = 2
		case "dock_right":
			tag = 3
		case "colour":
			tag = 4
		case "mark":
			tag = 5
		}
		e.byte(tag)
		switch tag {
		case 1, 2, 3:
		case 4, 5:
			e.str(k.Description)
		default:
			e.str(k.Type)
			e.str(k.Description)
			e.str(k.Default)
			e.strs(k.Accepted)
			e.uvarint(uint64(k.MaxBytes))
			e.uvarint(uint64(k.MaxItems))
		}
	}

	e.uvarint(uint64(len(d.GuestPrograms)))
	for _, p := range d.GuestPrograms {
		e.str(p.Name)
		e.strs(p.Comms)
		e.strMap(p.Keys)
		e.str(p.Note)
	}

	e.strMap(d.GUIActionDescriptions)
	e.strMap(d.GUIMenuIDs)

	scopes := make([]string, 0, len(d.ScopedDescriptions))
	for sc := range d.ScopedDescriptions {
		scopes = append(scopes, sc)
	}
	slices.Sort(scopes)
	e.uvarint(uint64(len(scopes)))
	for _, sc := range scopes {
		e.str(sc)
		e.strMap(d.ScopedDescriptions[sc])
	}

	plats := make([]string, 0, len(d.OSReserved))
	for pl := range d.OSReserved {
		plats = append(plats, pl)
	}
	slices.Sort(plats)
	e.uvarint(uint64(len(plats)))
	for _, pl := range plats {
		e.str(pl)
		items := d.OSReserved[pl]
		e.uvarint(uint64(len(items)))
		for _, it := range items {
			e.str(it.Key)
			e.str(it.Reason)
			e.str(it.Owner)
		}
	}

	e.uvarint(uint64(len(d.Ambiguities)))
	for _, a := range d.Ambiguities {
		e.strs(a.Keys)
		e.byte(a.Byte)
		var sep byte
		if a.Separable {
			sep = 1
		}
		e.byte(sep)
		e.str(a.Why)
	}

	gzLen := writeGZ("extra_tables.bin.gz", e.buf.Bytes())
	fmt.Printf("wrote extra_tables.bin.gz: %d raw -> %d gz bytes\n", e.buf.Len(), gzLen)
}

func main() {
	genActions()
	genFileKeys()
	genExtraTables()
}
