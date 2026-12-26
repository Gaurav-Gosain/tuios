package config

import (
	_ "embed"
	"sync"
)

//go:embed extra_tables.bin.gz
var extraTablesBinGZ []byte

type extraTablesData struct {
	lookKeys              []string
	lookFileKeys          map[string]lookFileKey
	guestPrograms         []GuestProgram
	guiActionDescriptions map[string]string
	guiMenuIDs            map[string]string
	scopedDescriptions    map[string]map[string]string
	osReserved            map[string][]ReservedKey
	ambiguities           []Ambiguity
}

var (
	extraTablesOnce sync.Once
	extraTablesVal  extraTablesData
)

func (r *binReader) strMap() map[string]string {
	n := int(r.uvarint())
	m := make(map[string]string, n)
	for range n {
		k := r.str()
		m[k] = r.str()
	}
	return m
}

func loadExtraTables() *extraTablesData {
	extraTablesOnce.Do(func() {
		r := newGZBinReader(extraTablesBinGZ)

		d := &extraTablesVal
		d.lookKeys = r.strs()

		nLook := int(r.uvarint())
		d.lookFileKeys = make(map[string]lookFileKey, nLook)
		for range nLook {
			path := r.str()
			switch r.byte() {
			case 1:
				d.lookFileKeys[path] = dockListKey("on the left end", defaultDockLeft)
			case 2:
				d.lookFileKeys[path] = dockListKey("in the middle", defaultDockCenter)
			case 3:
				d.lookFileKeys[path] = dockListKey("on the right end", defaultDockRight)
			case 4:
				d.lookFileKeys[path] = tabColourKey(r.str())
			case 5:
				d.lookFileKeys[path] = tabMarkKey(r.str())
			default:
				d.lookFileKeys[path] = lookFileKey{
					Type:        r.str(),
					Description: r.str(),
					Default:     r.str(),
					Accepted:    r.strs(),
					MaxBytes:    int(r.uvarint()),
					MaxItems:    int(r.uvarint()),
				}
			}
		}

		nGuest := int(r.uvarint())
		d.guestPrograms = make([]GuestProgram, nGuest)
		for i := range nGuest {
			d.guestPrograms[i] = GuestProgram{
				Name:  r.str(),
				Comms: r.strs(),
				Keys:  r.strMap(),
				Note:  r.str(),
			}
		}

		d.guiActionDescriptions = r.strMap()
		d.guiMenuIDs = r.strMap()
		for n := '1'; n <= '9'; n++ {
			d.guiMenuIDs["workspace."+string(n)] = "switch_workspace_" + string(n)
			d.guiMenuIDs["pane.workspace."+string(n)] = "move_and_follow_" + string(n)
		}

		nScopes := int(r.uvarint())
		d.scopedDescriptions = make(map[string]map[string]string, nScopes)
		for range nScopes {
			sc := r.str()
			d.scopedDescriptions[sc] = r.strMap()
		}

		nPlats := int(r.uvarint())
		d.osReserved = make(map[string][]ReservedKey, nPlats)
		for range nPlats {
			pl := r.str()
			nItems := int(r.uvarint())
			items := make([]ReservedKey, nItems)
			for i := range nItems {
				items[i] = ReservedKey{
					Key:    r.str(),
					Reason: r.str(),
					Owner:  r.str(),
				}
			}
			d.osReserved[pl] = items
		}

		nAmb := int(r.uvarint())
		d.ambiguities = make([]Ambiguity, nAmb)
		for i := range nAmb {
			d.ambiguities[i] = Ambiguity{
				Keys:      r.strs(),
				Byte:      r.byte(),
				Separable: r.byte() != 0,
				Why:       r.str(),
			}
		}
	})
	return &extraTablesVal
}

func lookKeysList() []string { return loadExtraTables().lookKeys }

func lookFileKeys() map[string]lookFileKey { return loadExtraTables().lookFileKeys }

// GuestPrograms returns the curated table of guest programs and default keys.
func GuestPrograms() []GuestProgram { return loadExtraTables().guestPrograms }

// GUIActionDescriptions describes the actions only a GUI client runs.
func GUIActionDescriptions() map[string]string { return loadExtraTables().guiActionDescriptions }

// GUIMenuIDs maps each id of a guios menu command to the action it runs.
func GUIMenuIDs() map[string]string { return loadExtraTables().guiMenuIDs }

func scopedDescriptionsMap() map[string]map[string]string {
	return loadExtraTables().scopedDescriptions
}

func osReservedMap() map[string][]ReservedKey { return loadExtraTables().osReserved }

// Ambiguities returns every key pair that a legacy terminal sends as one byte.
func Ambiguities() []Ambiguity { return loadExtraTables().ambiguities }
