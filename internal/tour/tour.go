// Package tour holds the words of the tours that show a person around the
// screen they look at. Each file in tours is one tour. internal/app finds the
// parts of the screen the steps point at, and draws them.
package tour

import (
	_ "embed"
	"path"
	"strings"
	"sync"

	"github.com/Gaurav-Gosain/tuios/internal/jsonx"
	"github.com/Gaurav-Gosain/tuios/internal/tarpack"
)

//go:generate go run ../tarpack/gen.go tours.tar.bz2 tours ../../docs/release-notes/*.tour.json

//go:embed tours.tar.bz2
var archive []byte

// Tour is one walk over the screen, at most seven steps long.
type Tour struct {
	ID    string `json:"id"`
	Title string `json:"title"`
	// About is one line for a list of tours.
	About string `json:"about"`
	// Order is the place in a list, lowest first.
	Order int `json:"order"`
	// Track is the tuios tutor track that practises the same things.
	Track string `json:"track"`
	// Note is the quiet line on the first card. It says who the tour is for
	// and how long it takes.
	Note string `json:"note"`
	// Needs names a condition for the tour to be in the list.
	Needs string `json:"needs"`
	Steps []Step `json:"steps"`
	// Version is the release a "what is new" tour is about, from the name of
	// its file. Such a tour is not in All.
	Version string `json:"-"`
}

// Step is one stop. Text is one or two sentences, and {action} in it becomes
// the keys the person has for that action.
type Step struct {
	Title string `json:"title"`
	Text  string `json:"text"`
	// Mouse is the text for a person with the Simple controls. {button:Name}
	// in it becomes the label or the icon of that button on the dock.
	Mouse string `json:"mouse"`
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

var (
	once  sync.Once
	tours []*Tour
)

func load() []*Tour {
	once.Do(func() {
		if files, err := tarpack.Unpack(archive); err == nil {
			tours = parse(files)
		}
	})
	return tours
}

func parse(files map[string][]byte) []*Tour {
	var out []*Tour
	for name, data := range files {
		t := &Tour{}
		if jsonx.Unmarshal(data, t) != nil || len(t.Steps) == 0 {
			continue
		}
		if version, ok := strings.CutSuffix(path.Base(name), ".tour.json"); ok {
			t.Version = version
		}
		out = append(out, t)
		for i := len(out) - 1; i > 0 && out[i].before(out[i-1]); i-- {
			out[i], out[i-1] = out[i-1], out[i]
		}
	}
	return out
}

func (t *Tour) before(o *Tour) bool {
	return t.Order < o.Order || t.Order == o.Order && t.ID+t.Version < o.ID+o.Version
}

// Advanced reports whether this tour belongs in the second group.
func (t *Tour) Advanced() bool { return t.Order >= 10 }

// All is every tour of the list, in order. The caller must not change them.
func All() []*Tour {
	var out []*Tour
	for _, t := range load() {
		if t.Version == "" {
			out = append(out, t)
		}
	}
	return out
}

// Find is the tour with this id, or nil.
func Find(id string) *Tour {
	for _, t := range load() {
		if t.ID == id {
			return t
		}
	}
	return nil
}

// News is the tour of what is new in a release, or nil.
func News(version string) *Tour {
	for _, t := range load() {
		if version != "" && t.Version == version {
			return t
		}
	}
	return nil
}
