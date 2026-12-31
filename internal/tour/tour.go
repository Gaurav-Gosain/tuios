// Package tour holds the words of the tours that show a person around the
// screen they look at. Each file in tours is one tour. internal/app finds the
// parts of the screen the steps point at, and draws them.
package tour

import (
	_ "embed"
	"slices"
	"strings"
	"sync"

	"github.com/Gaurav-Gosain/tuios/internal/jsonx"
	"github.com/Gaurav-Gosain/tuios/internal/tarpack"
)

//go:generate go run ../tarpack/gen.go tours.tar.bz2 tours

//go:embed tours.tar.bz2
var archive []byte

// Tour is one walk over the screen, at most six steps long.
type Tour struct {
	ID    string `json:"id"`
	Title string `json:"title"`
	// About is one line for a list of tours.
	About string `json:"about"`
	// Order is the place in a list, lowest first.
	Order int `json:"order"`
	// Track is the tuios tutor track that practises the same things.
	Track string `json:"track"`
	// Agents marks a tour that shows only to a person who uses agents.
	Agents bool `json:"agents"`
	// Version is the release a "what is new" tour is about. Such a tour is
	// not in the list of tours.
	Version string `json:"version"`
	Steps   []Step `json:"steps"`
}

// Step is one stop. Text is one or two sentences, and {action} in it becomes
// the keys the person has for that action.
type Step struct {
	Title string `json:"title"`
	Text  string `json:"text"`
	// Target names the part of the screen the step points at.
	Target string `json:"target"`
	// Around draws the border around the target, for a part with no border.
	Around bool `json:"around"`
	// Page is the view the target is on. The tour opens it and closes it.
	Page string `json:"page"`
	// Wait names what the person does. The step goes on when it happened.
	Wait string `json:"wait"`
	// HoldMs is how long the step stays after that. Zero is a short pause.
	HoldMs int `json:"hold_ms"`
	// If names a condition for the step to be in the tour.
	If string `json:"if"`
}

var load = sync.OnceValue(func() []Tour {
	files, err := tarpack.Unpack(archive)
	if err != nil {
		return nil
	}
	return parse(files)
})

func parse(files map[string][]byte) []Tour {
	var out []Tour
	for _, data := range files {
		var t Tour
		if jsonx.Unmarshal(data, &t) == nil && len(t.Steps) > 0 {
			out = append(out, t)
		}
	}
	slices.SortFunc(out, func(a, b Tour) int {
		if a.Order != b.Order {
			return a.Order - b.Order
		}
		return strings.Compare(a.ID, b.ID)
	})
	return out
}

// All is every tour of the list, in order. The caller must not change it.
func All() []Tour {
	return slices.DeleteFunc(slices.Clone(load()), func(t Tour) bool { return t.Version != "" })
}

// Find is the tour with this id.
func Find(id string) (Tour, bool) {
	for _, t := range load() {
		if t.ID == id {
			return t, true
		}
	}
	return Tour{}, false
}

// News is the tour of what is new in a release.
func News(version string) (Tour, bool) {
	for _, t := range load() {
		if version != "" && t.Version == version {
			return t, true
		}
	}
	return Tour{}, false
}
