package session

import (
	"encoding/json"
	"strconv"
)

func (d *Daemon) verbLayoutTree(cs *connState, params json.RawMessage) (any, *verbError) {
	var p struct {
		Session   string `json:"session"`
		Workspace int    `json:"workspace"`
	}
	if verr := decodeParams(params, &p); verr != nil {
		return nil, verr
	}
	sess, verr := d.resolveVerbSession(cs, p.Session)
	if verr != nil {
		return nil, verr
	}
	state := sess.GetState()
	ws := p.Workspace
	if ws == 0 {
		ws = state.CurrentWorkspace
	}
	tree := state.WorkspaceTrees[ws]
	leaves := map[string]string{}
	name := SessionTreeNames(state)
	if tree != nil {
		RemapTree(tree, func(n int) (int, bool) {
			if id := name(n); id != "" {
				leaves[strconv.Itoa(n)] = id
			}
			return n, true
		})
	}
	workspaces := make(map[string]int, len(state.Windows))
	for i := range state.Windows {
		workspaces[state.Windows[i].ID] = state.Windows[i].Workspace
	}
	out := &layoutTreeReply{
		Type:       "layout_tree",
		Session:    sess.Name(),
		Workspace:  ws,
		Version:    state.Version,
		Tree:       tree,
		Leaves:     leaves,
		Workspaces: workspaces,
	}
	layoutStateOf(out, sess, state, ws)
	return out, nil
}

type layoutTreeReply struct {
	Box        layoutBox          `json:"box"`
	Gap        int                `json:"gap"`
	Leaves     map[string]string  `json:"leaves"`
	Master     map[string]any     `json:"master"`
	Mode       string             `json:"mode"`
	Scroll     map[string]any     `json:"scroll"`
	Session    string             `json:"session"`
	Tiling     bool               `json:"tiling"`
	Tree       *SerializedBSPTree `json:"tree"`
	Type       string             `json:"type"`
	Unplaced   []string           `json:"unplaced"`
	Version    int                `json:"version"`
	Workspace  int                `json:"workspace"`
	Workspaces map[string]int     `json:"workspaces"`
	Z          map[string]int     `json:"z"`
}

type layoutBox struct {
	H int `json:"h"`
	W int `json:"w"`
	X int `json:"x"`
	Y int `json:"y"`
}

func (d *Daemon) verbSetLayoutTree(cs *connState, params json.RawMessage) (any, *verbError) {
	var p struct {
		Session   string             `json:"session"`
		Workspace int                `json:"workspace"`
		Tree      *SerializedBSPTree `json:"tree"`
		Leaves    map[int]string     `json:"leaves"`
	}
	if verr := decodeParams(params, &p); verr != nil {
		return nil, verr
	}
	sess, verr := d.resolveVerbSession(cs, p.Session)
	if verr != nil {
		return nil, verr
	}
	if p.Workspace == 0 {
		p.Workspace = sess.GetState().CurrentWorkspace
	}
	nodes := 0
	var err error
	if p.Tree != nil {
		err = checkBSPTree(p.Tree.Root, &nodes)
	}
	if err == nil && len(p.Leaves) > maxBSPNodes {
		err = errLayoutTooLarge
	}
	if err != nil {
		return nil, invalidParam("tree", err.Error())
	}
	applied, err := sess.ApplyLayoutTree(&LayoutTreePayload{Workspace: p.Workspace, Tree: p.Tree, Leaves: p.Leaves})
	if err != nil {
		return nil, invalidParam("workspace", err.Error())
	}
	if applied {
		sess.emit(SessionEvent{Type: EventLayoutChanged, Workspace: p.Workspace})
	}
	return map[string]any{"type": "layout_tree_set", "session": sess.Name(), "workspace": p.Workspace, "changed": applied}, nil
}
