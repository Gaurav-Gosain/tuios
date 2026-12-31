package client

import (
	"context"
	"errors"
	"os"
	"runtime"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/Gaurav-Gosain/tuios/internal/config"
	"github.com/Gaurav-Gosain/tuios/internal/errfmt"
	"github.com/Gaurav-Gosain/tuios/internal/guios/git"
	"github.com/Gaurav-Gosain/tuios/internal/guios/proto"
	"github.com/Gaurav-Gosain/tuios/internal/jsonx"
	"github.com/Gaurav-Gosain/tuios/internal/session"
)

// errNotYet answers a method the app has and tuios does not serve yet.
// ErrNeedsTUI is the error of a keymap action only the tuios TUI can run,
// such as one that moves a floating pane, on a session no TUI shows.
var ErrNeedsTUI = errors.New("this action needs the tuios TUI on the session")

func errNotYet(what string) error {
	return errfmt.Errorf("%s is not available with the tuios daemon yet", what)
}

var watchOnce sync.Map

func (c *Client) dispatch(method string, params any) (any, error) {
	switch method {
	case "subscribe":
		setCurrent(c)
		once, _ := watchOnce.LoadOrStore(c, &sync.Once{})
		once.(*sync.Once).Do(func() { go c.st.watch() })
		st, err := c.st.build()
		if err != nil {
			return nil, err
		}
		go c.emit(proto.Message{Event: "state", State: st})
		return true, nil

	case "state":
		return c.st.build()

	case "view":
		p, err := decode[proto.ViewParams](params)
		if err != nil {
			return nil, err
		}
		c.st.seen(p.ID)
		c.setView(p.ID)
		return true, nil

	case "create":
		p, err := decode[proto.CreateParams](params)
		if err != nil {
			return nil, err
		}
		if p.Split != "" {
			return c.split(p)
		}
		return c.create(p)

	case "split":
		p, err := decode[proto.CreateParams](params)
		if err != nil {
			return nil, err
		}
		return c.split(p)

	case "pane.page":
		p, err := decode[proto.PageParams](params)
		if err != nil {
			return nil, err
		}
		_, name, ok := c.st.lookup(p.ID)
		if !ok {
			return nil, errors.New("no such pane")
		}
		_, err = c.verb("set-window", map[string]any{"session": name, "window": p.ID, "uri": p.URL})
		return true, err

	case "close":
		p, err := decode[proto.CloseParams](params)
		if err != nil {
			return nil, err
		}
		_, err = c.verb("kill-session", map[string]any{"session": c.st.nameOf(p.ID)})
		return true, err

	case "pane.close":
		p, err := decode[proto.IDParams](params)
		if err != nil {
			return nil, err
		}
		sid, name, ok := c.st.lookup(p.ID)
		if !ok {
			return nil, errors.New("no such pane")
		}
		_, err = c.verb("close-window", map[string]any{"session": name, "window": p.ID})
		_ = sid
		return true, err

	case "rename":
		p, err := decode[proto.RenameParams](params)
		if err != nil {
			return nil, err
		}
		_, err = c.verb("rename-session", map[string]any{"session": c.st.nameOf(p.ID), "name": p.Name})
		return true, err

	case "verb":
		p, err := decode[proto.VerbParams](params)
		if err != nil {
			return nil, err
		}
		args := map[string]any{}
		for k, v := range p.Args {
			args[k] = v
		}
		if p.Session != "" {
			args["session"] = c.st.nameOf(p.Session)
		}
		raw, err := c.verb(p.Verb, args)
		if err != nil {
			return nil, err
		}
		return raw, nil

	case "pane.rename":
		p, err := decode[proto.RenameParams](params)
		if err != nil {
			return nil, err
		}
		_, name, ok := c.st.lookup(p.ID)
		if !ok {
			return nil, errors.New("no such pane")
		}
		_, err = c.verb("set-window", map[string]any{"session": name, "window": p.ID, "name": p.Name})
		return true, err

	case "workspace.rename":
		p, err := decode[proto.NameWorkspaceParams](params)
		if err != nil {
			return nil, err
		}
		_, err = c.verb("set-workspace-name", map[string]any{"session": c.st.nameOf(p.Session), "workspace": p.Workspace, "name": p.Name})
		return true, err

	case "note":
		p, err := decode[proto.NoteParams](params)
		if err != nil {
			return nil, err
		}
		args := map[string]any{"session": c.st.nameOf(p.Session), "note": p.Note}
		if p.Pane != "" {
			args["window"] = p.Pane
		}
		_, err = c.verb("set-note", args)
		return true, err

	case "focus":
		p, err := decode[proto.FocusParams](params)
		if err != nil {
			return nil, err
		}
		c.setFocus(p.Session, p.Pane)
		_, err = c.verb("focus-window", map[string]any{"session": c.st.nameOf(p.Session), "window": p.Pane})
		return true, err

	case "zoom":
		p, err := decode[proto.FocusParams](params)
		if err != nil {
			return nil, err
		}
		return true, c.zoom(p.Session, p.Pane)

	case "grid":
		p, err := decode[proto.GridParams](params)
		if err != nil {
			return nil, err
		}
		if setGrid(p.Cols, p.Rows) {
			c.kickState()
		}
		return true, nil

	case "layout.list", "layout.save", "layout.load", "layout.delete":
		p, err := decode[proto.LayoutTemplateParams](params)
		if err != nil {
			return nil, err
		}
		return c.layoutTemplate(strings.TrimPrefix(method, "layout."), p)

	case "arrange":
		p, err := decode[proto.ArrangeParams](params)
		if err != nil {
			return nil, err
		}
		return c.arrangeOp(p)

	case "rail.pane":
		p, err := decode[proto.RailPaneParams](params)
		if err != nil {
			return nil, err
		}
		args := map[string]any{"session": c.st.nameOf(p.Session), "key": p.Command,
			"command": railArgv(p.Command), "width": p.Cols, "height": p.Rows}
		if p.Dir != "" {
			args["cwd"] = p.Dir
		}
		if _, err := c.verb("rail-pane", args); err != nil {
			return nil, err
		}
		c.kickState()
		return true, nil

	case "scratch":
		p, err := decode[proto.ScratchParams](params)
		if err != nil {
			return nil, err
		}
		args := map[string]any{"session": c.st.nameOf(p.Session), "scratch": true, "scratch_name": config.DefaultScratchName}
		switch {
		case p.From != "":
			args["cwd_from"] = p.From
		case p.Dir != "":
			args["cwd"] = p.Dir
		}
		_, err = c.verb("popup", args)
		return true, err

	case "workspace":
		p, err := decode[proto.WorkspaceParams](params)
		if err != nil {
			return nil, err
		}
		if p.Pane != "" {
			_, name, ok := c.st.lookup(p.Pane)
			if !ok {
				return nil, errors.New("no such pane")
			}
			_, err = c.verb("move-window", map[string]any{"session": name, "window": p.Pane, "workspace": p.Workspace, "follow": p.Follow})
			return true, err
		}
		_, err = c.verb("select-workspace", map[string]any{"session": c.st.nameOf(p.Session), "workspace": p.Workspace})
		return true, err

	case "command":
		p, err := decode[proto.CommandParams](params)
		if err != nil {
			return nil, err
		}
		_, err = c.verb("run-command", map[string]any{"session": c.st.nameOf(p.Session), "command": p.Command})
		var ve *session.VerbCallError
		if errors.As(err, &ve) && ve.Code == session.ErrVerbNeedsClient {
			return nil, ErrNeedsTUI
		}
		if err == nil {
			c.kickState()
		}
		return true, err

	case "move":
		p, err := decode[proto.MoveParams](params)
		if err != nil {
			return nil, err
		}
		err = c.setSpace(c.st.nameOf(p.ID), c.spaceOf(p.Project))
		return true, err

	case "project.rename":
		p, err := decode[proto.ProjectParams](params)
		if err != nil {
			return nil, err
		}
		name := strings.TrimSpace(p.Name)
		if c.spaceOf(p.ID) == defaultProject || name == "" {
			return true, nil
		}
		names, err := c.sessionsInSpace(c.spaceOf(p.ID))
		if err != nil {
			return true, err
		}
		for _, s := range names {
			if err := c.setSpace(s, name); err != nil {
				return true, err
			}
		}
		return true, nil

	case "project.close":
		p, err := decode[proto.IDParams](params)
		if err != nil {
			return nil, err
		}
		names, err := c.sessionsInSpace(c.spaceOf(p.ID))
		if err != nil {
			return true, err
		}
		for _, s := range names {
			if _, err := c.verb("kill-session", map[string]any{"session": s}); err != nil {
				return true, err
			}
		}
		c.kickState()
		return true, nil

	case "project.move":
		return true, nil

	case "project.create":
		p, err := decode[proto.ProjectParams](params)
		if err != nil {
			return nil, err
		}
		id := p.Name
		if id == "" {
			id = defaultProject
		}
		return proto.Project{ID: c.projectID(id), Name: p.Name, Dir: p.Dir}, nil

	case "restart":
		p, err := decode[proto.IDParams](params)
		if err != nil {
			return nil, err
		}
		_, name, ok := c.st.lookup(p.ID)
		if !ok {
			return nil, errors.New("no such pane")
		}
		_, err = c.verb("restart-window", map[string]any{"session": name, "window": p.ID})
		if err == nil {
			c.Refresh()
		}
		return true, err

	case "worktree.check":
		return proto.WorktreeCheck{}, nil

	case "conversations":
		return c.conversations()

	case "conversation.resume":
		p, err := decode[proto.ConversationParams](params)
		if err != nil {
			return nil, err
		}
		return c.resumeConversation(p)

	case "conversation.archive":
		p, err := decode[proto.ConversationParams](params)
		if err != nil {
			return nil, err
		}
		setArchived(p.Agent, p.ID, p.Archived)
		return true, nil

	case "conversation.forget":
		p, err := decode[proto.ConversationParams](params)
		if err != nil {
			return nil, err
		}
		setArchived(p.Agent, p.ID, false)
		_, err = c.verb("forget-conversation", map[string]any{"harness": harnessOf(p.Agent), "id": p.ID})
		return true, err

	case "browser.answer":
		return true, nil

	case "shutdown":
		return nil, errors.New("guios leaves the daemon running. Stop it with: tuios kill-server")

	case "fs.list":
		p, err := decode[proto.FSListParams](params)
		if err != nil {
			return nil, err
		}
		if c.host != "" {
			return c.remoteFSList(p)
		}
		return fsList(p)
	case "fs.stat":
		p, err := decode[proto.FSStatParams](params)
		if err != nil {
			return nil, err
		}
		if c.host != "" {
			return c.remoteFSStat(p)
		}
		return fsStat(p), nil
	case "fs.read":
		p, err := decode[proto.FSReadParams](params)
		if err != nil {
			return nil, err
		}
		if c.host != "" {
			return c.remoteFSRead(p)
		}
		return fsRead(p)
	case "fs.create", "fs.rename", "fs.delete", "fs.write", "paste.file":
		if c.host != "" {
			return nil, c.errRemoteWrite()
		}
		return c.localWrite(method, params)
	case "git.changes", "git.file", "git.revert":
		return c.gitDispatch(method, params)
	}
	return nil, errfmt.Errorf("unknown method %q", method)
}

func (c *Client) localWrite(method string, params any) (any, error) {
	switch method {
	case "fs.create":
		p, err := decode[proto.FSCreateParams](params)
		if err != nil {
			return nil, err
		}
		return true, fsCreate(p)
	case "fs.rename":
		p, err := decode[proto.FSRenameParams](params)
		if err != nil {
			return nil, err
		}
		return true, fsRename(p)
	case "fs.delete":
		p, err := decode[proto.FSDeleteParams](params)
		if err != nil {
			return nil, err
		}
		return true, fsDelete(p)
	case "fs.write":
		p, err := decode[proto.FSWriteParams](params)
		if err != nil {
			return nil, err
		}
		return fsWrite(p)
	case "paste.file":
		p, err := decode[proto.PasteFileParams](params)
		if err != nil {
			return nil, err
		}
		return pasteFile(p)
	}
	return nil, errfmt.Errorf("unknown method %q", method)
}

func (c *Client) gitDispatch(method string, params any) (any, error) {
	switch method {
	case "git.changes", "git.file", "git.revert":
		if c.host != "" {
			return nil, errfmt.Errorf("changes of a pane on %s are not available yet", c.host)
		}
		return c.gitCall(method, params)
	}
	return nil, errfmt.Errorf("unknown method %q", method)
}

func (c *Client) kickState() {
	c.st.request("", true, nil)
}

func (c *Client) worktreeBase(p proto.CreateParams) (string, error) {
	if strings.TrimSpace(p.Dir) == "" {
		return "", errors.New("no local repository is selected. Select a local pane in a Git folder")
	}
	if p.Base != "" && p.Base != "HEAD" {
		return p.Base, nil
	}
	if c.host != "" {
		return "", errors.New("cannot check the branch on this host. Run 'tuios worktree new' on the host")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	r, err := git.Open(ctx, p.Dir)
	if err != nil {
		return "", err
	}
	return r.WorktreeBase(ctx, p.Worktree, p.Base)
}

func (c *Client) create(p proto.CreateParams) (proto.Session, error) {
	res, err := c.createIdentity(p)
	if err != nil {
		return proto.Session{}, err
	}
	return c.sessionNamed(res.Name, res.ID)
}

// CreateID returns the daemon's session ID without waiting for the next full snapshot.
func (c *Client) CreateID(p proto.CreateParams) (string, error) {
	var peer chan *session.VerbClient
	if p.Worktree == "" {
		peer = make(chan *session.VerbClient, 1)
		go func() {
			vc, _ := c.vc.OpenPeer()
			peer <- vc
		}()
	}
	res, err := c.createIdentity(p)
	if peer != nil {
		c.preparePane(res, peer)
	}
	if err != nil {
		return "", err
	}
	c.st.request(res.Name, true, nil)
	if res.ID == "" {
		s, err := c.sessionNamed(res.Name, res.ID)
		return s.ID, err
	}
	return res.ID, nil
}

type createdSession struct {
	Name   string `json:"session"`
	ID     string `json:"session_id"`
	Window string `json:"window_id"`
}

func (c *Client) createIdentity(p proto.CreateParams) (createdSession, error) {
	params := map[string]any{"window": true}
	verb := "new-session"
	if p.Worktree != "" {
		base, err := c.worktreeBase(p)
		if err != nil {
			return createdSession{}, err
		}
		verb = "new-worktree"
		params = map[string]any{"repo": p.Dir, "branch": p.Worktree, "base": base}
	} else {
		if p.Dir != "" {
			params["cwd"] = p.Dir
		}
		if env := paneEnv(); env != nil && c.host == "" {
			params["env"] = env
		}
		if p.Cols > 0 && p.Rows > 0 {
			params["width"], params["height"] = p.Cols, p.Rows
		}
	}
	if p.Name != "" {
		params["name"] = p.Name
	}
	if len(p.Command) > 0 {
		params["command"] = p.Command
	}
	raw, err := c.verb(verb, params)
	if err != nil {
		return createdSession{}, err
	}
	var res createdSession
	_ = jsonx.Unmarshal(raw, &res)
	if space := c.spaceOf(p.Project); space != "" && space != defaultProject {
		_, _ = c.verb("set-session-space", map[string]any{"session": res.Name, "space": space})
	}
	return res, nil
}

func (c *Client) split(p proto.CreateParams) (proto.Session, error) {
	return c.splitWithID(p, nil)
}

// SplitPane returns the ID from the creation reply, even if another client
// changes the focus before the next state snapshot.
func (c *Client) SplitPane(p proto.CreateParams) (string, error) {
	var id string
	_, err := c.splitWithID(p, &id)
	return id, err
}

func (c *Client) splitWithID(p proto.CreateParams, id *string) (proto.Session, error) {
	sid, name, ok := c.st.lookup(p.Split)
	if !ok {
		return proto.Session{}, errors.New("no such session or pane")
	}
	finish := func(raw []byte) (proto.Session, error) {
		if id != nil {
			var result struct {
				Window string `json:"window_id"`
			}
			if err := jsonx.Unmarshal(raw, &result); err != nil {
				return proto.Session{}, err
			}
			*id = result.Window
		}
		return c.sessionNamed(name, sid)
	}
	beside := p.Split
	if beside == sid {
		beside = ""
	}
	params := map[string]any{"session": name}
	if p.URL != "" {
		params["kind"], params["uri"] = "web", p.URL
		p.Dir, p.Command, p.Host = "", nil, ""
	}
	dir := p.Dir
	if dir == "" && beside != "" && p.Host == "" {
		dir = c.paneDir(sid, beside)
	}
	if p.Host != "" {
		params["host"] = p.Host
	}
	if dir != "" {
		params["cwd"] = dir
	}
	if len(p.Command) > 0 {
		params["command"] = p.Command
	}
	if env := paneEnv(); env != nil && c.host == "" && p.Host == "" && p.URL == "" {
		params["env"] = env
	}
	dirn := p.Direction
	c.st.mu.Lock()
	ti := c.st.trees[sid]
	if beside == "" {
		for _, w := range c.st.shown[sid] {
			if w.Focused {
				beside = w.ID
			}
		}
	}
	c.st.mu.Unlock()
	if ti.TUI && beside != "" && len(p.Command) == 0 && p.Ratio == 0 && p.Host == "" && p.URL == "" {
		if dirn != "" && ti.UseTree {
			if raw, err := c.verb("split-window", map[string]any{"session": name, "window": beside, "side": dirn}); err == nil {
				return finish(raw)
			}
		}
		_, _ = c.verb("focus-window", map[string]any{"session": name, "window": beside})
	}
	if !ti.TUI && beside != "" {
		c.st.mu.Lock()
		c.st.pending[sid] = pendingSplit{target: beside, side: dirn, at: time.Now()}
		c.st.mu.Unlock()
	}
	if p.Cols > 0 && p.Rows > 0 && p.Host == "" {
		params["cols"], params["rows"] = p.Cols, p.Rows
	}
	raw, err := c.verb("new-window", params)
	var ve *session.VerbCallError
	if errors.As(err, &ve) && ve.Code == session.ErrVerbInvalidParams && params["cols"] != nil {
		delete(params, "cols")
		delete(params, "rows")
		raw, err = c.verb("new-window", params)
	}
	if err != nil {
		return proto.Session{}, err
	}
	return finish(raw)
}

func (c *Client) zoom(sid, pane string) error {
	c.st.mu.Lock()
	ti := c.st.trees[sid]
	cur := ti.ZoomByTUI
	if cur == "" {
		cur = c.st.zoom[sid]
	}
	name := c.st.sessionName[sid]
	c.st.mu.Unlock()
	if ti.TUI {
		target := pane
		if cur != "" && cur != pane {
			if _, err := c.verb("focus-window", map[string]any{"session": name, "window": cur}); err != nil {
				return err
			}
			if _, err := c.verb("run-command", map[string]any{"session": name, "command": "ToggleZoom"}); err != nil {
				return err
			}
		}
		if _, err := c.verb("focus-window", map[string]any{"session": name, "window": target}); err != nil {
			return err
		}
		_, err := c.verb("run-command", map[string]any{"session": name, "command": "ToggleZoom"})
		return err
	}
	c.st.mu.Lock()
	if cur == pane {
		delete(c.st.zoom, sid)
	} else {
		c.st.zoom[sid] = pane
	}
	c.st.mu.Unlock()
	c.st.request(name, true, nil)
	return nil
}

func (c *Client) sessionNamed(name, id string) (proto.Session, error) {
	st, err := c.st.build()
	if err != nil {
		return proto.Session{}, err
	}
	for _, s := range st.Sessions {
		if s.ID == id || name != "" && c.SessionName(s.ID) == name {
			return s, nil
		}
	}
	return proto.Session{}, errfmt.Errorf("the session %q did not appear", name)
}

func (c *Client) paneDir(sid, pane string) string {
	c.st.mu.Lock()
	st := c.st.state
	c.st.mu.Unlock()
	if st == nil {
		return ""
	}
	for _, s := range st.Sessions {
		if s.ID == sid {
			if p := s.PaneByID(pane); p != nil {
				return p.WorkDir()
			}
		}
	}
	return ""
}

func (c *Client) gitCall(method string, params any) (any, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	var pane, base string
	switch method {
	case "git.revert":
		p, err := decode[proto.GitWriteParams](params)
		if err != nil {
			return nil, err
		}
		pane, base = p.Pane, p.Base
		r, rev, _, err := c.repoOf(ctx, pane, base)
		if err != nil {
			return nil, err
		}
		changed, err := r.Changed(ctx, rev, p.Path)
		if err != nil {
			return nil, err
		}
		if !changed {
			return nil, errfmt.Errorf("%s has no changes to revert", p.Path)
		}
		if err := r.Write(p.Path, p.Hash, p.Text); err != nil {
			return nil, err
		}
		return git.Hash([]byte(p.Text)), nil
	}
	p, err := decode[proto.GitParams](params)
	if err != nil {
		return nil, err
	}
	r, rev, name, err := c.repoOf(ctx, p.Pane, p.Base)
	if err != nil {
		return nil, err
	}
	if method == "git.changes" {
		files, err := r.Changes(ctx, rev, "")
		if err != nil {
			return nil, err
		}
		res := proto.GitChanges{Root: r.Root, BaseName: name, Files: make([]proto.GitFile, 0, len(files))}
		for _, f := range files {
			res.Files = append(res.Files, proto.GitFile{Path: f.Path, OldPath: f.OldPath, Status: f.Status, Added: f.Added, Removed: f.Removed, Binary: f.Binary})
		}
		return res, nil
	}
	t, err := r.FileText(ctx, rev, p.Path, p.OldPath)
	if err != nil {
		return nil, err
	}
	if p.Known != "" && p.Known == t.Hash {
		return proto.GitText{Hash: t.Hash, Same: true}, nil
	}
	return proto.GitText{Old: t.Old, New: t.New, Hash: t.Hash, Binary: t.Binary, Large: t.Large, Patch: t.Patch}, nil
}

func (c *Client) repoOf(ctx context.Context, pane, base string) (git.Repo, string, string, error) {
	sid, _, ok := c.st.lookup(pane)
	if !ok {
		return git.Repo{}, "", "", errfmt.Errorf("no session or pane %q", pane)
	}
	dir := c.paneDir(sid, pane)
	if dir == "" {
		dir, _ = os.UserHomeDir()
	}
	if base == git.BaseTurn {
		return git.Repo{}, "", "", errNotYet("changes since the agent's last turn")
	}
	r, err := git.Open(ctx, dir)
	if err != nil {
		return git.Repo{}, "", "", err
	}
	rev, name, err := r.Base(ctx, base, "")
	return r, rev, name, err
}

var (
	envMu sync.Mutex
	env   map[string]string
)

// SetPaneEnv sets the variables every new pane gets, as NAME=value.
func SetPaneEnv(kvs []string) {
	m := make(map[string]string, len(kvs))
	for _, kv := range kvs {
		if k, v, ok := strings.Cut(kv, "="); ok && k != "" {
			m[k] = v
		}
	}
	envMu.Lock()
	env = m
	envMu.Unlock()
}

func paneEnv() map[string]string {
	envMu.Lock()
	defer envMu.Unlock()
	if len(env) == 0 {
		return nil
	}
	return env
}

func (c *Client) layoutTemplate(action string, p proto.LayoutTemplateParams) (any, error) {
	c.st.mu.Lock()
	name := c.st.sessionName[p.Session]
	ti, hasTree := c.st.trees[p.Session]
	wins := slices.Clone(c.st.shown[p.Session])
	c.st.mu.Unlock()
	if name == "" {
		return nil, errors.New("no such session")
	}
	if action == "save" && hasTree && !ti.TUI && ti.LS.Mode == "" && !ti.LS.Tiling {
		mode := ti.Mode()
		tiling := mode != modeFloating
		_, _ = c.verb("set-layout-state", map[string]any{
			"session":   name,
			"workspace": ti.WS,
			"mode":      mode,
			"tiling":    tiling,
		})
		if mode == modeBSP && ti.Tree == nil {
			t, leaves, nums := ti.BSPTree()
			var ids []int
			for _, w := range tiled(wins) {
				ids = append(ids, session.LeafNumber(leaves, nums, w.ID))
			}
			if len(ids) > 0 {
				t.PruneTo(ids)
				t.InsertMissing(ids, ti.Bounds(), ti.LS.Gap)
				_, _ = c.verb("set-layout-tree", map[string]any{
					"session":   name,
					"workspace": ti.WS,
					"tree":      session.SessionTree(t),
					"leaves":    leaves,
				})
			}
		}
	}
	raw, err := c.verb("layout-template", map[string]any{"action": action, "session": name, "name": p.Name})
	if err != nil {
		return nil, err
	}
	if action == "load" {
		c.kickState()
	}
	if action != "list" {
		return true, nil
	}
	var res struct {
		Layouts []struct {
			Name      string `json:"name"`
			Panes     int    `json:"panes"`
			Mode      string `json:"mode"`
			CreatedAt string `json:"created_at"`
		} `json:"layouts"`
	}
	if err := jsonx.Unmarshal(raw, &res); err != nil {
		return nil, err
	}
	out := make([]proto.SavedLayout, 0, len(res.Layouts))
	for _, l := range res.Layouts {
		s := proto.SavedLayout{Name: l.Name, Panes: l.Panes, Mode: l.Mode}
		if t, err := time.Parse(time.RFC3339, l.CreatedAt); err == nil {
			s.SavedAt = t.UnixMilli()
		}
		out = append(out, s)
	}
	return out, nil
}

func railArgv(line string) []string {
	line = strings.TrimSpace(line)
	if runtime.GOOS == "windows" {
		return []string{"cmd", "/C", line}
	}
	return []string{"env", "sh", "-c", line}
}
