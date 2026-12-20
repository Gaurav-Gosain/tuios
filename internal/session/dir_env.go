package session

import (
	"encoding/json"
	"log"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"

	"github.com/Gaurav-Gosain/tuios/internal/direnv"
)

// DirEnvAsk is one .tuios-env file as the approval panel shows it.
type DirEnvAsk struct {
	Path     string   `json:"path"`
	Hash     string   `json:"hash,omitempty"`
	Content  string   `json:"content,omitempty"`
	Problems []string `json:"problems,omitempty"`
	Approved bool     `json:"approved"`
	// Reason says why the file cannot be used at all. Content is then
	// empty and it cannot be approved.
	Reason string `json:"reason,omitempty"`
}

// DirEnvPayload is the body of MsgDirEnv: a file to show in the approval
// panel, or a notice for a toast.
type DirEnvPayload struct {
	Ask    *DirEnvAsk `json:"ask,omitempty"`
	Notice string     `json:"notice,omitempty"`
}

type dirEnvState struct {
	once  sync.Once
	store *direnv.Store
	mu    sync.Mutex
	told  map[string]bool
}

func (m *Manager) dirEnv(dir string) []string {
	if src := m.dirEnvSource.Load(); src != nil {
		return (*src)(dir)
	}
	return nil
}

func (d *Daemon) dirEnvStore() *direnv.Store {
	d.dirEnv.once.Do(func() { d.dirEnv.store = direnv.Open(direnv.DefaultPath()) })
	return d.dirEnv.store
}

func (d *Daemon) dirEnvVars(dir string) []string {
	home, _ := os.UserHomeDir()
	res := d.dirEnvStore().Resolve(dir, home, os.LookupEnv)
	for _, f := range res.Waiting {
		d.noteDirEnvWaiting(f)
	}
	return res.Env
}

func (d *Daemon) noteDirEnvWaiting(f direnv.File) {
	key := f.Path + "\x00" + f.Hash
	d.dirEnv.mu.Lock()
	if d.dirEnv.told == nil {
		d.dirEnv.told = map[string]bool{}
	}
	told := d.dirEnv.told[key]
	d.dirEnv.told[key] = true
	d.dirEnv.mu.Unlock()
	if told {
		return
	}
	log.Printf("[ENV] A new shell did not get the variables in %s. The file is not approved", f.Path)
	d.broadcastDirEnv(&DirEnvPayload{Notice: "A new shell did not get the variables in " + shortHome(f.Path) + ". The file is not approved. To look at it, run tuios env approve in that folder."})
}

func underEnv(base, over []string) []string {
	if len(base) == 0 {
		return over
	}
	out := make([]string, 0, len(base)+len(over))
	for _, kv := range base {
		k, _, _ := strings.Cut(kv, "=")
		if !slices.ContainsFunc(over, func(o string) bool { return strings.HasPrefix(o, k+"=") }) {
			out = append(out, kv)
		}
	}
	return append(out, over...)
}

func shortHome(p string) string {
	if home, err := os.UserHomeDir(); err == nil && home != "" {
		if rest, ok := strings.CutPrefix(p, home+string(filepath.Separator)); ok {
			return "~/" + rest
		}
	}
	return p
}

func (d *Daemon) broadcastDirEnv(p *DirEnvPayload) {
	msg, err := NewMessage(MsgDirEnv, p)
	if err != nil {
		return
	}
	d.clientsMu.RLock()
	defer d.clientsMu.RUnlock()
	for _, cs := range d.clients {
		if pluginAsksReader(cs) {
			d.queueBroadcast(cs, msg, "broadcastDirEnv")
		}
	}
}

func dirEnvAskOf(f direnv.File, approved bool) *DirEnvAsk {
	a := &DirEnvAsk{Path: f.Path, Hash: f.Hash, Content: string(f.Content), Approved: approved, Reason: f.Reason}
	_, problems := direnv.Parse(f.Content, nil)
	for _, p := range problems {
		a.Problems = append(a.Problems, p.String())
	}
	return a
}

func dirEnvPath(raw string) (string, *verbError) {
	if raw == "" || !filepath.IsAbs(raw) {
		return "", invalidParam("path", "path must be the absolute path of a "+direnv.FileName+" file")
	}
	p := filepath.Clean(raw)
	if filepath.Base(p) != direnv.FileName {
		return "", invalidParam("path", "path must name a file called "+direnv.FileName)
	}
	return p, nil
}

func dirEnvVerbs() map[string]verbEntry {
	path := verbParam{Name: "path", Type: "string", Required: true}
	ask := []verbParam{{Name: "file", Type: "object"}}
	return map[string]verbEntry{
		"env-list": {
			scope: scopeDeny,
			link:  needRelay,
			returns: []verbParam{
				{Name: "files", Type: "array"},
				{Name: "warning", Type: "string"},
			},
			handler: (*Daemon).verbEnvList,
		},
		"env-show": {
			scope:   scopeDeny,
			link:    needRelay,
			params:  []verbParam{path},
			returns: ask,
			handler: (*Daemon).verbEnvShow,
		},
		"env-approve": {
			scope: scopeDeny,
			link:  needRelay,
			params: []verbParam{
				path,
				{Name: "hash", Type: "string", Required: true},
			},
			returns: ask,
			handler: (*Daemon).verbEnvApprove,
		},
		"env-revoke": {
			scope:   scopeDeny,
			link:    needRelay,
			params:  []verbParam{path},
			returns: []verbParam{{Name: "revoked", Type: "bool"}},
			handler: (*Daemon).verbEnvRevoke,
		},
	}
}

func (d *Daemon) verbEnvList(_ *connState, _ json.RawMessage) (any, *verbError) {
	store := d.dirEnvStore()
	type row struct {
		Path       string `json:"path"`
		Status     string `json:"status"`
		SHA256     string `json:"sha256"`
		ApprovedAt string `json:"approved_at"`
	}
	files := []row{}
	for _, e := range store.List() {
		status := "approved"
		f := direnv.Read(e.Path)
		switch {
		case f.Reason != "":
			status = "unused: " + f.Reason
		case !store.Approved(f):
			status = "changed"
		}
		files = append(files, row{e.Path, status, e.SHA256, e.ApprovedAt.Format("2006-01-02 15:04")})
	}
	return map[string]any{"type": "env_list", "files": files, "warning": store.Warning()}, nil
}

func (d *Daemon) verbEnvShow(_ *connState, params json.RawMessage) (any, *verbError) {
	var p struct {
		Path string `json:"path"`
	}
	if verr := decodeParams(params, &p); verr != nil {
		return nil, verr
	}
	path, verr := dirEnvPath(p.Path)
	if verr != nil {
		return nil, verr
	}
	f := direnv.Read(path)
	return map[string]any{"type": "env_file", "file": dirEnvAskOf(f, d.dirEnvStore().Approved(f))}, nil
}

func (d *Daemon) verbEnvApprove(cs *connState, params json.RawMessage) (any, *verbError) {
	var p struct {
		Path string `json:"path"`
		Hash string `json:"hash"`
	}
	if verr := decodeParams(params, &p); verr != nil {
		return nil, verr
	}
	path, verr := dirEnvPath(p.Path)
	if verr != nil {
		return nil, verr
	}
	f := direnv.Read(path)
	if cs != nil && (cs.viaLink || !d.mayActAsHuman(cs)) {
		if f.Reason == "" {
			d.broadcastDirEnv(&DirEnvPayload{Ask: dirEnvAskOf(f, d.dirEnvStore().Approved(f))})
		}
		return nil, hintedVerbError(ErrVerbForbidden, "only the person approves a "+direnv.FileName+" file, and this caller runs in a pane", &VerbHint{
			Detail: "The approval panel is open on the screen. Approve the file there. Nothing was approved.",
		})
	}
	switch {
	case f.Reason != "":
		return nil, invalidParam("path", path+" cannot be used: "+f.Reason)
	case f.Hash != p.Hash:
		return nil, invalidParam("hash", "the file changed after you looked at it. Nothing was approved. Look at it again")
	}
	if err := d.dirEnvStore().Approve(f); err != nil {
		return nil, newVerbError(ErrVerbInternal, err.Error())
	}
	log.Printf("[ENV] You approved %s. New shells in its folder get its variables", path)
	return map[string]any{"type": "env_approved", "file": dirEnvAskOf(f, true)}, nil
}

func (d *Daemon) verbEnvRevoke(_ *connState, params json.RawMessage) (any, *verbError) {
	var p struct {
		Path string `json:"path"`
	}
	if verr := decodeParams(params, &p); verr != nil {
		return nil, verr
	}
	path, verr := dirEnvPath(p.Path)
	if verr != nil {
		return nil, verr
	}
	removed, err := d.dirEnvStore().Revoke(path)
	if err != nil {
		return nil, newVerbError(ErrVerbInternal, err.Error())
	}
	if removed {
		log.Printf("[ENV] You revoked %s. New shells do not get its variables", path)
	}
	return map[string]any{"type": "env_revoked", "revoked": removed}, nil
}
