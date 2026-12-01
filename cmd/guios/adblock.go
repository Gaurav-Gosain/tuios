package main

import (
	"context"
	"fmt"
	"log"
	"path/filepath"
	"slices"
	"sync"

	"github.com/Gaurav-Gosain/mygo"

	"github.com/Gaurav-Gosain/tuios/internal/guios/adblock"
	"github.com/Gaurav-Gosain/tuios/internal/guios/proto"
)

type adBlock struct {
	started bool
	lists   []string
	gen     int
	rules   []*mygo.ContentRules
}

func (a *App) adRules() []*mygo.ContentRules {
	if !a.set.BlockAds {
		return nil
	}
	a.compileAds()
	return a.ads.rules
}

func (a *App) compileAds() {
	if a.ads.started && slices.Equal(a.ads.lists, a.set.AdLists) {
		return
	}
	a.ads.started, a.ads.lists = true, slices.Clone(a.set.AdLists)
	a.ads.gen++
	gen, lists := a.ads.gen, a.ads.lists
	go func() {
		rules, err := compileAdBlock(lists)
		if err != nil {
			log.Printf("kero: ad blocking: %v", err)
		}
		a.update(func() {
			if a.ads.gen != gen {
				return
			}
			a.ads.rules = rules
			a.applyAdBlock()
		})
	}()
}

func (a *App) applyAdBlock() {
	rules := a.adRules()
	for _, e := range a.webs {
		if e.view != nil && !e.view.IsDestroyed() {
			e.view.Page().SetContentRules(rules...)
		}
	}
}

var compiling sync.Mutex

func compileAdBlock(ids []string) ([]*mygo.ContentRules, error) {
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
	filters, err := adblock.Load(context.Background(), filepath.Join(proto.Dir(), "adblock"), sources)
	if err != nil {
		return nil, err
	}
	var r adblock.Rules
	for _, f := range filters {
		r.Convert(f)
	}
	var rules []*mygo.ContentRules
	for i, list := range r.Lists() {
		cr, cerr := mygo.CompileContentRules(fmt.Sprintf("kero-ads-%d", i), list)
		if cerr != nil {
			err = cerr
			continue
		}
		rules = append(rules, cr)
	}
	return rules, err
}
