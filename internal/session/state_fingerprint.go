package session

import (
	"math"
	"sort"
	"strconv"
)

// StateFingerprint reduces a session state to a 64-bit value that changes when
// the state changes and does not change when it does not.
//
// It exists so both ends of a state sync can tell a push that says something
// from a push that says nothing. A client sends its whole state after every
// keystroke and every click, and the daemon forwards every one of those to
// every peer, which rebuilds its window list, prunes its maps and redraws. When
// nothing moved, that whole round is spent arriving at the state everyone
// already held: measured on two attached clients, thirty-one keystrokes
// produced thirty-two peer broadcasts and all thirty-two were identical to the
// one before.
//
// Written by hand rather than by hashing an encoding, because gob and JSON both
// walk a Go map in the map's own iteration order, which is deliberately not
// stable between passes. A fingerprint built that way would differ for a state
// that had not changed, which is precisely the case this has to recognise. Map
// keys are sorted here for that reason.
//
// Every field a peer acts on is covered. Fields the daemon owns and rewrites on
// the way through (Version, BaseVersion) are covered too: the fingerprint
// describes the state that is about to be sent, not the state a client meant to
// send.
func StateFingerprint(s *SessionState) uint64 {
	if s == nil {
		return 0
	}
	h := newFPHash()
	str := h.str
	num := func(v int) { str(strconv.Itoa(v)) }
	flag := func(v bool) {
		if v {
			str("1")
		} else {
			str("0")
		}
	}
	f64 := func(v float64) { str(strconv.FormatUint(math.Float64bits(v), 16)) }

	str(s.Name)
	str(s.DisplayName)
	str(s.Accent)
	str(s.Note)
	str(s.MarkedPane)
	flag(s.Restored)
	str(s.FocusedWindowID)
	num(s.CurrentWorkspace)
	f64(s.MasterRatio)
	flag(s.AutoTiling)
	num(s.Width)
	num(s.Height)
	num(s.NextBSPWindowID)
	num(s.TilingScheme)
	str(s.LayoutMode)
	num(s.NumWorkspaces)
	num(s.SidebarWidth)
	flag(s.SidebarCollapsed)
	str(s.Sidebar)
	str(strconv.FormatUint(s.LayoutGen, 10))
	num(s.ResurrectionVersion)
	num(s.Version)
	num(s.BaseVersion)
	str(s.PaneReportBg)
	str(s.PaneReportFg)
	str(s.PaneReportPalette)
	num(s.NextPaneCols)
	num(s.NextPaneRows)
	num(len(s.Tasks))
	for i := range s.Tasks {
		tk := &s.Tasks[i]
		str(tk.ID)
		str(tk.Title)
		str(tk.Stage)
		str(strconv.FormatInt(tk.StageAt, 10))
		str(tk.Holder)
		flag(tk.Blocked != nil)
		if tk.Blocked != nil {
			str(tk.Blocked.Reason)
			str(tk.Blocked.By)
		}
		str(tk.Fan)
		num(len(tk.History))
		if n := len(tk.History); n > 0 {
			str(tk.History[n-1].Action)
			str(strconv.FormatInt(tk.History[n-1].At, 10))
		}
	}

	num(len(s.Windows))
	for i := range s.Windows {
		w := &s.Windows[i]
		str(w.ID)
		str(w.Title)
		str(w.CustomName)
		str(w.Note)
		num(w.X)
		num(w.Y)
		num(w.Width)
		num(w.Height)
		num(w.Z)
		num(w.Workspace)
		flag(w.Minimized)
		num(w.PreMinimizeX)
		num(w.PreMinimizeY)
		num(w.PreMinimizeW)
		num(w.PreMinimizeH)
		str(w.PTYID)
		flag(w.IsAltScreen)
		flag(w.IsFloating)
		str(w.Stack)
		num(w.StackIndex)
		str(w.Kind)
		str(w.URI)
		flag(w.Zoomed)
		num(w.PreZoomX)
		num(w.PreZoomY)
		num(w.PreZoomW)
		num(w.PreZoomH)
		str(w.Cwd)
		flag(w.Unplaced)
		str(string(w.AgentState))
		str(w.AgentMessage)
		num(int(w.AgentStateAt))
		str(w.AgentHarness)
		num(int(w.CompletionSeq))
		str(w.AgentKind)
		str(w.AgentSessionID)
		str(w.AgentSessionHarness)
		if k := w.AgentFlags; k != nil {
			str(k.Harness)
			str(k.SessionID)
			num(k.PID)
			num(int(k.Start))
			num(len(k.Left))
			for _, f := range k.Left {
				str(f)
			}
			num(len(k.Flags))
			for _, f := range k.Flags {
				str(f)
			}
		}
		if l := w.AgentLaunch; l != nil {
			str(l.Harness)
			str(l.SessionID)
			num(len(l.Options))
			for _, o := range l.Options {
				str(o)
			}
			num(len(l.Left))
			flag(l.Led)
			flag(l.Typed)
		}
		num(len(w.AgentMeta))
		for _, t := range w.AgentMeta {
			str(t.Key)
			str(t.Value)
		}
		num(w.AgentQueued)
		str(w.AgentWaitsOn)
		if w.AgentDraftHeld {
			num(1)
		} else {
			num(0)
		}
		flag(w.AgentSettled)
		flag(w.AgentTalked)
		num(w.AgentSubagents)
		num(len(w.AgentSubagentList))
		for _, sa := range w.AgentSubagentList {
			str(sa.ID)
			str(sa.Type)
			str(sa.Description)
			str(sa.State)
			num(int(sa.StartedAt))
			num(int(sa.EndedAt))
			str(sa.Now)
			str(sa.Last)
			num(sa.Tools)
			str(sa.Result)
		}
		num(len(w.ProgramStatus))
		for _, r := range w.ProgramStatus {
			str(r.ID)
			str(r.State)
			str(r.Kind)
			num(r.Progress)
			str(r.App)
			str(r.Title)
			str(r.Msg)
			num(int(r.At))
		}
		flag(w.Popup)
		str(w.PopupWidth)
		str(w.PopupHeight)
		flag(w.PopupDim != nil)
		if w.PopupDim != nil {
			num(w.PopupDim.Percent)
		}
		flag(w.Scratch)
		str(w.ScratchName)
		str(w.ForegroundCmd)
		if o := w.SSHOffer; o != nil {
			str(o.Dest)
			str(o.Machine)
			str(o.Target)
		} else {
			str("")
			str("")
			str("")
		}
		num(w.ShellPID)
		if w.StartedBy != nil {
			str(w.StartedBy.Session)
			str(w.StartedBy.Window)
		} else {
			str("")
			str("")
		}
		flag(w.AgentLink != nil)
		if l := w.AgentLink; l != nil {
			str(l.Harness)
			str(l.AgentSessionID)
			str(l.Root.Session)
			str(l.Root.Window)
			num(l.Depth)
			str(l.News)
		}
		flag(w.LinkLead != nil)
		if l := w.LinkLead; l != nil {
			str(l.Machine)
			str(l.Session)
			str(l.Window)
			flag(l.Pinned)
			str(l.As)
			str(l.News)
		}
		num(w.ChainDepth)
		flag(w.Delegation != nil)
		if dl := w.Delegation; dl != nil {
			str(dl.Role)
			str(dl.Isolation)
			str(dl.Mode)
			str(dl.State)
			num(int(dl.StartedAt))
			num(int(dl.FinishedAt))
			num(int(dl.AskedAt))
			num(int(dl.QuestionMail))
			num(int(dl.ResultMail))
		}
		num(len(w.Grants))
		for _, g := range w.Grants {
			str(g)
		}
		num(len(w.LeadAnswers))
		for _, k := range w.LeadAnswers {
			str(k)
		}
	}

	hashIntStr := func(m map[int]string) {
		num(len(m))
		for _, k := range sortedIntKeys(m) {
			num(k)
			str(m[k])
		}
	}
	hashIntStr(s.WorkspaceFocus)
	num(len(s.FocusHistory))
	for _, workspace := range sortedIntKeys(s.FocusHistory) {
		num(workspace)
		for _, id := range s.FocusHistory[workspace] {
			str(id)
		}
	}
	hashIntStr(s.WorkspaceNames)
	hashIntStr(s.WorkspaceAccents)

	num(len(s.WorkspaceMasterRatio))
	for _, k := range sortedIntKeys(s.WorkspaceMasterRatio) {
		num(k)
		f64(s.WorkspaceMasterRatio[k])
	}
	num(len(s.WorkspaceStackRatio))
	for _, k := range sortedIntKeys(s.WorkspaceStackRatio) {
		num(k)
		f64(s.WorkspaceStackRatio[k])
	}
	num(len(s.WorkspaceMasterSplits))
	for _, k := range sortedIntKeys(s.WorkspaceMasterSplits) {
		num(k)
		sp := s.WorkspaceMasterSplits[k]
		for _, list := range [][]float64{sp.Masters, sp.Stack, sp.Rows, sp.Cells} {
			num(len(list))
			for _, v := range list {
				f64(v)
			}
		}
	}
	num(len(s.WorkspaceMasterLayout))
	for _, k := range sortedIntKeys(s.WorkspaceMasterLayout) {
		num(k)
		ml := s.WorkspaceMasterLayout[k]
		str(ml.Position)
		num(ml.Count)
		flag(ml.NoGrid)
	}

	num(len(s.WorkspaceHasCustom))
	for _, k := range sortedIntKeys(s.WorkspaceHasCustom) {
		num(k)
		flag(s.WorkspaceHasCustom[k])
	}

	hashIntStr(s.WorkspaceLayoutModes)

	num(len(s.WorkspaceOrder))
	for _, v := range s.WorkspaceOrder {
		num(v)
	}

	num(len(s.WorkspaceTrees))
	for _, k := range sortedIntKeys(s.WorkspaceTrees) {
		num(k)
		hashBSPNode(&h, s.WorkspaceTrees[k])
	}

	num(len(s.WindowToBSPID))
	for _, k := range sortedStringKeys(s.WindowToBSPID) {
		str(k)
		num(s.WindowToBSPID[k])
	}

	num(len(s.Options))
	for _, k := range sortedStringKeys(s.Options) {
		str(k)
		str(s.Options[k])
	}

	if s.ScrollStrip == nil {
		str("nil-strip")
	} else {
		str("strip")
		num(s.ScrollStrip.ViewportX)
	}

	num(len(s.WorkspaceScrollColumns))
	for _, k := range sortedIntKeys(s.WorkspaceScrollColumns) {
		num(k)
		cols := s.WorkspaceScrollColumns[k]
		num(len(cols))
		for _, c := range cols {
			num(len(c.Windows))
			for _, id := range c.Windows {
				str(id)
			}
			f64(c.Proportion)
			num(c.FixedWidth)
			num(c.Active)
		}
	}

	if s.PaneGeometry == nil {
		str("nil-geometry")
	} else {
		str("geometry")
		flag(s.PaneGeometry.SharedBorders)
		num(s.PaneGeometry.PaneGap)
		num(s.PaneGeometry.ScrollColumnWidth)
	}

	return uint64(h)
}

type fpHash uint64

func newFPHash() fpHash { return 14695981039346656037 }

func (h *fpHash) str(v string) {
	x := uint64(*h)
	for i := 0; i < len(v); i++ {
		x ^= uint64(v[i])
		x *= 1099511628211
	}
	x *= 1099511628211
	*h = fpHash(x)
}

func hashBSPNode(h *fpHash, t *SerializedBSPTree) {
	write := h.str
	if t == nil {
		write("nil-tree")
		return
	}
	write("tree")
	write(strconv.Itoa(t.AutoScheme))
	write(strconv.FormatUint(math.Float64bits(t.DefaultRatio), 16))

	var walk func(n *SerializedBSPNode)
	walk = func(n *SerializedBSPNode) {
		if n == nil {
			write("nil")
			return
		}
		write("n")
		write(strconv.Itoa(n.WindowID))
		write(strconv.Itoa(n.SplitType))
		write(strconv.FormatUint(math.Float64bits(n.SplitRatio), 16))
		walk(n.Left)
		walk(n.Right)
	}
	walk(t.Root)
}

func sortedIntKeys[V any](m map[int]V) []int {
	keys := make([]int, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Ints(keys)
	return keys
}

func sortedStringKeys[V any](m map[string]V) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}
