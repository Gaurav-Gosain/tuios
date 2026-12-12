package browser

import (
	"context"
	"fmt"
	"log"
	"path/filepath"
	"slices"
	"sync"

	"github.com/Gaurav-Gosain/mygo/v2"
	"github.com/Gaurav-Gosain/mygo/v2/ui"

	"github.com/Gaurav-Gosain/tuios/internal/guios/adblock"
	"github.com/Gaurav-Gosain/tuios/internal/guios/proto"
)

// Ads compiles the ad block filter lists into content rules, off the main
// thread, and sets them on every page. One Ads serves every pane.
type Ads struct {
	dir     string
	c       *ui.Context
	on      bool
	started bool
	lists   []string
	gen     int
	rules   []*mygo.ContentRules
	pages   map[Page]bool
	compile func(dir string, lists []string) ([]*mygo.ContentRules, error)
}

// NewAds returns an Ads that keeps the downloaded lists in dir. "" keeps
// them in the tuios folder.
func NewAds(dir string) *Ads {
	if dir == "" {
		dir = filepath.Join(proto.Dir(), "adblock")
	}
	return &Ads{dir: dir, pages: map[Page]bool{}, compile: compileAds}
}

// Set turns ad blocking on or off and sets the lists it uses. Call it
// on the main thread as the settings change.
func (a *Ads) Set(on bool, lists []string) {
	if a.c == nil {
		a.c = ui.Current()
	}
	a.on = on
	if on && (!a.started || !slices.Equal(a.lists, lists)) {
		a.started, a.lists = true, slices.Clone(lists)
		a.gen++
		gen, dir, lists := a.gen, a.dir, a.lists
		go func() {
			rules, err := a.compile(dir, lists)
			if err != nil {
				log.Printf("guios: ad blocking: %v", err)
			}
			a.c.Post(func() {
				if a.gen == gen {
					a.rules = rules
					a.apply()
				}
			})
		}()
	}
	a.apply()
}

// Rules returns the content rules a new page starts with.
func (a *Ads) Rules() []*mygo.ContentRules {
	if a == nil || !a.on {
		return nil
	}
	return a.rules
}

func (a *Ads) apply() {
	for p := range a.pages {
		p.SetRules(a.Rules())
	}
}

func (a *Ads) add(p Page) {
	if a != nil {
		if a.c == nil {
			a.c = ui.Current()
		}
		a.pages[p] = true
		p.SetRules(a.Rules())
	}
}

func (a *Ads) remove(p Page) {
	if a != nil {
		delete(a.pages, p)
	}
}

var compiling sync.Mutex

func compileAds(dir string, ids []string) ([]*mygo.ContentRules, error) {
	compiling.Lock()
	defer compiling.Unlock()
	var sources []adblock.Source
	for _, id := range ids {
		if s, ok := adblock.Find(id); ok {
			sources = append(sources, s)
		}
	}
	if len(sources) == 0 {
		return nil, nil
	}
	filters, err := adblock.Load(context.Background(), dir, sources)
	if err != nil {
		return nil, err
	}
	var r adblock.Rules
	for _, f := range filters {
		r.Convert(f)
	}
	var rules []*mygo.ContentRules
	for i, list := range r.Lists() {
		cr, cerr := mygo.CompileContentRules(fmt.Sprintf("guios-ads-%d", i), list)
		if cerr != nil {
			err = cerr
			continue
		}
		rules = append(rules, cr)
	}
	return rules, err
}
