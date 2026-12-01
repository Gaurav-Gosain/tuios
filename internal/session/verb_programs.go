package session

import (
	"encoding/json"
	"sync"

	"github.com/Gaurav-Gosain/tuios/pkg/applist"
)

var programCache struct {
	once sync.Once
	c    *applist.Cache
}

const maxPrograms = 10000

func programVerbs() map[string]verbEntry {
	return map[string]verbEntry{
		"list-programs": {
			scope:  scopeRead,
			link:   needList,
			params: []verbParam{sessionParam},
			returns: []verbParam{
				{Name: "programs", Type: "[]object"},
				{Name: "truncated", Type: "bool"},
			},
			handler: (*Daemon).verbListPrograms,
		},
	}
}

func (d *Daemon) verbListPrograms(cs *connState, params json.RawMessage) (any, *verbError) {
	var p struct {
		Session string `json:"session"`
	}
	if verr := decodeParams(params, &p); verr != nil {
		return nil, verr
	}
	if _, verr := d.resolveVerbSession(cs, p.Session); verr != nil {
		return nil, verr
	}
	programCache.once.Do(func() { programCache.c = applist.NewCache() })
	entries, _ := programCache.c.Refresh()
	type program struct {
		Name string `json:"name"`
		Path string `json:"path"`
	}
	out := make([]program, 0, min(len(entries), maxPrograms))
	for _, e := range entries {
		if len(out) == maxPrograms {
			break
		}
		out = append(out, program{Name: e.Name, Path: e.Path})
	}
	return map[string]any{"programs": out, "truncated": len(entries) > maxPrograms}, nil
}
