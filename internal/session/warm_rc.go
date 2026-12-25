package session

import (
	"bytes"
	"fmt"
	"github.com/Gaurav-Gosain/tuios/internal/sortx"
	"os"
	"strings"

	"github.com/Gaurav-Gosain/tuios/internal/envvars"
	"github.com/Gaurav-Gosain/tuios/internal/shellinteg"
)

var warmCutNames = []string{envvars.PaneID, envvars.WindowID, envvars.Session, envvars.PaneToken, envvars.PaneGrants, envvars.UISocket, "HERDR_"}

type warmRCScan struct {
	stamp      string
	file, name string
}

func (p *warmPool) rcReadsCut(kind string, env []string) (string, string, bool) {
	files := shellinteg.WarmStartupFiles(kind, env)
	var stamp strings.Builder
	for _, f := range files {
		if st, err := os.Stat(f); err == nil {
			fmt.Fprintf(&stamp, "%s|%d|%d\x00", f, st.ModTime().UnixNano(), st.Size())
		} else {
			fmt.Fprintf(&stamp, "%s|-\x00", f)
		}
	}
	id := kind + "\x00" + strings.Join(files, "\x00")
	p.mu.Lock()
	scan, ok := p.rc[id]
	p.mu.Unlock()
	if ok && scan.stamp == stamp.String() {
		return scan.file, scan.name, scan.file != ""
	}
	scan = warmRCScan{stamp: stamp.String()}
	for _, f := range files {
		data, err := os.ReadFile(f)
		if err != nil {
			continue
		}
		for _, n := range warmCutNames {
			if bytes.Contains(data, []byte(n)) {
				scan.file, scan.name = f, n
				break
			}
		}
		if scan.file != "" {
			break
		}
	}
	p.mu.Lock()
	if p.rc == nil {
		p.rc = make(map[string]warmRCScan)
	}
	p.rc[id] = scan
	why := scan.file + "\x00" + scan.name
	tell := scan.file != "" && p.told[id] != why
	if scan.file == "" {
		delete(p.told, id)
	} else {
		if p.told == nil {
			p.told = make(map[string]string)
		}
		p.told[id] = why
	}
	p.mu.Unlock()
	if tell {
		logPrintf("No warm %s shells: %s uses %s, which a warm shell gets only after it starts. New panes start this shell the usual way.", kind, scan.file, scan.name)
	}
	return scan.file, scan.name, scan.file != ""
}

func (p *warmPool) dropKey(key string) {
	p.mu.Lock()
	drop := p.shells[key]
	delete(p.shells, key)
	p.recent = sortx.DeleteFunc(p.recent, func(k string) bool { return k == key })
	if t := p.delayed[key]; t != nil {
		t.Stop()
		delete(p.delayed, key)
	}
	p.mu.Unlock()
	for _, ws := range drop {
		ws.discard()
	}
}
