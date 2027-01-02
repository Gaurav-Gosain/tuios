package session

import (
	"math"
	"slices"
	"strconv"
	"strings"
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

	h.str(s.Name)
	h.str(s.DisplayName)
	h.str(s.Accent)
	h.str(s.Note)
	h.str(s.MarkedPane)
	h.flag(s.Restored)
	h.str(s.FocusedWindowID)
	h.num(s.CurrentWorkspace)
	h.f64(s.MasterRatio)
	h.flag(s.AutoTiling)
	h.num(s.Width)
	h.num(s.Height)
	h.num(s.NextBSPWindowID)
	h.num(s.TilingScheme)
	h.str(s.LayoutMode)
	h.num(s.NumWorkspaces)
	h.num(s.SidebarWidth)
	h.flag(s.SidebarCollapsed)
	h.str(s.Sidebar)
	h.u64(s.LayoutGen)
	h.num(s.ResurrectionVersion)
	h.num(s.Version)
	h.num(s.BaseVersion)
	h.str(s.PaneReportBg)
	h.str(s.PaneReportFg)
	h.str(s.PaneReportPalette)
	h.num(s.NextPaneCols)
	h.num(s.NextPaneRows)
	h.num(len(s.Tasks))
	for i := range s.Tasks {
		tk := &s.Tasks[i]
		h.str(tk.ID)
		h.str(tk.Title)
		h.str(tk.Stage)
		h.i64(tk.StageAt)
		h.str(tk.Holder)
		h.flag(tk.Blocked != nil)
		if tk.Blocked != nil {
			h.str(tk.Blocked.Reason)
			h.str(tk.Blocked.By)
		}
		h.str(tk.Fan)
		h.num(len(tk.History))
		if n := len(tk.History); n > 0 {
			h.str(tk.History[n-1].Action)
			h.i64(tk.History[n-1].At)
		}
	}

	h.num(len(s.Windows))
	for i := range s.Windows {
		w := &s.Windows[i]
		h.str(w.ID)
		h.str(w.Title)
		h.str(w.CustomName)
		h.str(w.Note)
		h.num(w.X)
		h.num(w.Y)
		h.num(w.Width)
		h.num(w.Height)
		h.num(w.Z)
		h.num(w.Workspace)
		h.flag(w.Minimized)
		h.num(w.PreMinimizeX)
		h.num(w.PreMinimizeY)
		h.num(w.PreMinimizeW)
		h.num(w.PreMinimizeH)
		h.str(w.PTYID)
		h.flag(w.IsAltScreen)
		h.flag(w.IsFloating)
		h.str(w.Stack)
		h.num(w.StackIndex)
		h.str(w.Kind)
		h.str(w.URI)
		h.flag(w.Zoomed)
		h.num(w.PreZoomX)
		h.num(w.PreZoomY)
		h.num(w.PreZoomW)
		h.num(w.PreZoomH)
		hasAgent := w.Cwd != "" || w.Unplaced || w.AgentState != "" || w.AgentMessage != "" ||
			w.AgentLastActivity != "" || w.AgentActivityAt != 0 || w.AgentStateAt != 0 ||
			w.AgentHarness != "" || w.CompletionSeq != 0 || w.AgentKind != "" ||
			w.AgentSessionID != "" || w.AgentSessionHarness != "" || w.AgentFlags != nil ||
			w.AgentLaunch != nil || w.AgentStart != nil || w.OpenerLimit != nil ||
			len(w.AgentMeta) > 0 || w.AgentQueued != 0 || w.AgentWaitsOn != "" ||
			w.AgentDraftHeld || w.AgentSettled || w.AgentTalked || w.AgentSubagents != 0 ||
			len(w.AgentSubagentList) > 0 || len(w.ProgramStatus) > 0
		h.flag(hasAgent)
		if hasAgent {
			h.str(w.Cwd)
			h.flag(w.Unplaced)
			h.str(string(w.AgentState))
			h.str(w.AgentMessage)
			h.str(w.AgentLastActivity)
			h.i64(w.AgentActivityAt)
			h.num(int(w.AgentStateAt))
			h.str(w.AgentHarness)
			h.num(int(w.CompletionSeq))
			h.str(w.AgentKind)
			h.str(w.AgentSessionID)
			h.str(w.AgentSessionHarness)
			if k := w.AgentFlags; k != nil {
				h.str(k.Harness)
				h.str(k.SessionID)
				h.num(k.PID)
				h.num(int(k.Start))
				h.num(len(k.Left))
				for _, f := range k.Left {
					h.str(f)
				}
				h.num(len(k.Flags))
				for _, f := range k.Flags {
					h.str(f)
				}
			}
			if l := w.AgentLaunch; l != nil {
				h.str(l.Harness)
				h.str(l.SessionID)
				h.num(len(l.Options))
				for _, o := range l.Options {
					h.str(o)
				}
				h.num(len(l.Left))
				h.flag(l.Led)
				h.flag(l.Typed)
				h.flag(l.Markers)
				h.str(l.Protocol)
				h.num(l.ServerAt)
			}
			for _, s := range []*AgentStart{w.AgentStart, w.OpenerLimit} {
				h.flag(s != nil)
				if s != nil {
					h.str(s.Harness)
					h.str(s.Mode)
					h.num(int(s.Level))
					h.flag(s.Idle)
				}
			}
			h.num(len(w.AgentMeta))
			for _, t := range w.AgentMeta {
				h.str(t.Key)
				h.str(t.Value)
			}
			h.num(w.AgentQueued)
			h.str(w.AgentWaitsOn)
			if w.AgentDraftHeld {
				h.num(1)
			} else {
				h.num(0)
			}
			h.flag(w.AgentSettled)
			h.flag(w.AgentTalked)
			h.num(w.AgentSubagents)
			h.num(len(w.AgentSubagentList))
			for _, sa := range w.AgentSubagentList {
				h.str(sa.ID)
				h.str(sa.Type)
				h.str(sa.Description)
				h.str(sa.State)
				h.num(int(sa.StartedAt))
				h.num(int(sa.EndedAt))
				h.str(sa.Now)
				h.str(sa.Last)
				h.num(sa.Tools)
				h.str(sa.Result)
			}
			h.num(len(w.ProgramStatus))
			for _, r := range w.ProgramStatus {
				h.str(r.ID)
				h.str(r.State)
				h.str(r.Kind)
				h.num(r.Progress)
				h.str(r.App)
				h.str(r.Title)
				h.str(r.Msg)
				h.num(int(r.At))
			}
		}
		h.flag(w.Popup)
		h.str(w.PopupWidth)
		h.str(w.PopupHeight)
		h.flag(w.PopupDim != nil)
		if w.PopupDim != nil {
			h.num(w.PopupDim.Percent)
		}
		h.flag(w.Scratch)
		h.str(w.ScratchName)
		hasMeta := w.ForegroundCmd != "" || w.SSHOffer != nil || w.ShellPID != 0 ||
			w.StartedBy != nil || w.AgentLink != nil || w.OpenedBy != "" || w.Under != nil ||
			w.LinkLead != nil || w.ChainDepth != 0 || w.Delegation != nil ||
			len(w.Grants) > 0 || len(w.LeadAnswers) > 0
		h.flag(hasMeta)
		if hasMeta {
			h.str(w.ForegroundCmd)
			if o := w.SSHOffer; o != nil {
				h.str(o.Dest)
				h.str(o.Machine)
				h.str(o.Target)
			} else {
				h.str("")
				h.str("")
				h.str("")
			}
			h.num(w.ShellPID)
			if w.StartedBy != nil {
				h.str(w.StartedBy.Session)
				h.str(w.StartedBy.Window)
			} else {
				h.str("")
				h.str("")
			}
			h.flag(w.AgentLink != nil)
			if l := w.AgentLink; l != nil {
				h.str(l.Harness)
				h.str(l.AgentSessionID)
				h.str(l.Root.Session)
				h.str(l.Root.Window)
				h.num(l.Depth)
				h.str(l.News)
			}
			h.str(w.OpenedBy)
			h.flag(w.Under != nil)
			if u := w.Under; u != nil {
				h.str(strings.Join(u.Panes, " "))
				h.str(strings.Join(u.Most, " "))
				for _, l := range u.Links {
					h.str(l.Machine)
					h.str(l.Pair)
					h.str(strings.Join(l.Gives, " "))
				}
			}
			h.flag(w.LinkLead != nil)
			if l := w.LinkLead; l != nil {
				h.str(l.Machine)
				h.str(l.Session)
				h.str(l.Window)
				h.flag(l.Pinned)
				h.str(l.As)
				h.str(l.Run)
				h.str(l.News)
				h.flag(l.Stated)
				h.str(l.Pair)
				h.str(l.Key)
			}
			h.num(w.ChainDepth)
			h.flag(w.Delegation != nil)
			if dl := w.Delegation; dl != nil {
				h.str(dl.Role)
				h.str(dl.Isolation)
				h.str(dl.Mode)
				h.str(dl.State)
				h.num(int(dl.StartedAt))
				h.num(int(dl.FinishedAt))
				h.num(int(dl.AskedAt))
				h.num(int(dl.QuestionMail))
				h.num(int(dl.ResultMail))
			}
			h.num(len(w.Grants))
			for _, g := range w.Grants {
				h.str(g)
			}
			h.num(len(w.LeadAnswers))
			for _, k := range w.LeadAnswers {
				h.str(k)
			}
		}
	}

	var intBuf [16]int
	var strBuf [16]string

	h.intStrMap(s.WorkspaceFocus, intBuf[:0])
	h.num(len(s.FocusHistory))
	for _, workspace := range sortedIntKeys(intBuf[:0], s.FocusHistory) {
		h.num(workspace)
		for _, id := range s.FocusHistory[workspace] {
			h.str(id)
		}
	}
	h.intStrMap(s.WorkspaceNames, intBuf[:0])
	h.intStrMap(s.WorkspaceAccents, intBuf[:0])

	h.num(len(s.WorkspaceMasterRatio))
	for _, k := range sortedIntKeys(intBuf[:0], s.WorkspaceMasterRatio) {
		h.num(k)
		h.f64(s.WorkspaceMasterRatio[k])
	}
	h.num(len(s.WorkspaceStackRatio))
	for _, k := range sortedIntKeys(intBuf[:0], s.WorkspaceStackRatio) {
		h.num(k)
		h.f64(s.WorkspaceStackRatio[k])
	}
	h.num(len(s.WorkspaceMasterSplits))
	for _, k := range sortedIntKeys(intBuf[:0], s.WorkspaceMasterSplits) {
		h.num(k)
		sp := s.WorkspaceMasterSplits[k]
		for _, list := range [][]float64{sp.Masters, sp.Stack, sp.Rows, sp.Cells} {
			h.num(len(list))
			for _, v := range list {
				h.f64(v)
			}
		}
	}
	h.num(len(s.WorkspaceMasterLayout))
	for _, k := range sortedIntKeys(intBuf[:0], s.WorkspaceMasterLayout) {
		h.num(k)
		ml := s.WorkspaceMasterLayout[k]
		h.str(ml.Position)
		h.num(ml.Count)
		h.flag(ml.NoGrid)
	}

	h.num(len(s.WorkspaceHasCustom))
	for _, k := range sortedIntKeys(intBuf[:0], s.WorkspaceHasCustom) {
		h.num(k)
		h.flag(s.WorkspaceHasCustom[k])
	}

	h.intStrMap(s.WorkspaceLayoutModes, intBuf[:0])

	h.num(len(s.WorkspaceOrder))
	for _, v := range s.WorkspaceOrder {
		h.num(v)
	}

	h.num(len(s.WorkspaceTrees))
	for _, k := range sortedIntKeys(intBuf[:0], s.WorkspaceTrees) {
		h.num(k)
		hashBSPNode(&h, s.WorkspaceTrees[k])
	}

	h.num(len(s.WindowToBSPID))
	for _, k := range sortedStringKeys(strBuf[:0], s.WindowToBSPID) {
		h.str(k)
		h.num(s.WindowToBSPID[k])
	}

	h.num(len(s.Options))
	for _, k := range sortedStringKeys(strBuf[:0], s.Options) {
		h.str(k)
		h.str(s.Options[k])
	}

	if s.ScrollStrip == nil {
		h.str("nil-strip")
	} else {
		h.str("strip")
		h.num(s.ScrollStrip.ViewportX)
	}

	h.num(len(s.WorkspaceScrollColumns))
	for _, k := range sortedIntKeys(intBuf[:0], s.WorkspaceScrollColumns) {
		h.num(k)
		cols := s.WorkspaceScrollColumns[k]
		h.num(len(cols))
		for _, c := range cols {
			h.num(len(c.Windows))
			for _, id := range c.Windows {
				h.str(id)
			}
			h.f64(c.Proportion)
			h.num(c.FixedWidth)
			h.num(c.Active)
		}
	}

	if s.PaneGeometry == nil {
		h.str("nil-geometry")
	} else {
		h.str("geometry")
		h.flag(s.PaneGeometry.SharedBorders)
		h.num(s.PaneGeometry.PaneGap)
		h.num(s.PaneGeometry.ScrollColumnWidth)
	}

	return uint64(h)
}

type fpHash uint64

func newFPHash() fpHash { return 14695981039346656037 }

//go:noinline
func (h *fpHash) bytes(v []byte) {
	x := uint64(*h)
	for _, b := range v {
		x ^= uint64(b)
		x *= 1099511628211
	}
	x *= 1099511628211
	*h = fpHash(x)
}

//go:noinline
func (h *fpHash) str(v string) {
	x := uint64(*h)
	for i := 0; i < len(v); i++ {
		x ^= uint64(v[i])
		x *= 1099511628211
	}
	x *= 1099511628211
	*h = fpHash(x)
}

//go:noinline
func (h *fpHash) num(v int) {
	if uint(v) < 10 {
		x := uint64(*h)
		x ^= uint64('0' + v)
		x *= 1099511628211
		x *= 1099511628211
		*h = fpHash(x)
		return
	}
	var buf [24]byte
	h.bytes(strconv.AppendInt(buf[:0], int64(v), 10))
}

func (h *fpHash) i64(v int64) {
	if uint64(v) < 10 {
		h.num(int(v))
		return
	}
	var buf [24]byte
	h.bytes(strconv.AppendInt(buf[:0], v, 10))
}

func (h *fpHash) u64(v uint64) {
	if v < 10 {
		h.num(int(v))
		return
	}
	var buf [24]byte
	h.bytes(strconv.AppendUint(buf[:0], v, 10))
}

//go:noinline
func (h *fpHash) flag(v bool) {
	x := uint64(*h)
	if v {
		x ^= '1'
	} else {
		x ^= '0'
	}
	x *= 1099511628211
	x *= 1099511628211
	*h = fpHash(x)
}

//go:noinline
func (h *fpHash) f64(v float64) {
	var buf [24]byte
	h.bytes(strconv.AppendUint(buf[:0], math.Float64bits(v), 16))
}

func (h *fpHash) intStrMap(m map[int]string, buf []int) {
	h.num(len(m))
	for _, k := range sortedIntKeys(buf, m) {
		h.num(k)
		h.str(m[k])
	}
}

func hashBSPNode(h *fpHash, t *SerializedBSPTree) {
	if t == nil {
		h.str("nil-tree")
		return
	}
	h.str("tree")
	h.num(t.AutoScheme)
	h.f64(t.DefaultRatio)
	hashBSPSubtree(h, t.Root)
}

func hashBSPSubtree(h *fpHash, n *SerializedBSPNode) {
	if n == nil {
		h.str("nil")
		return
	}
	h.str("n")
	h.num(n.WindowID)
	h.num(n.SplitType)
	h.f64(n.SplitRatio)
	hashBSPSubtree(h, n.Left)
	hashBSPSubtree(h, n.Right)
}

//go:noinline
func sortIntSlice(keys []int) {
	if len(keys) > 1 {
		slices.Sort(keys)
	}
}

//go:noinline
func sortStringSlice(keys []string) {
	if len(keys) > 1 {
		slices.Sort(keys)
	}
}

func sortedIntKeys[V any](buf []int, m map[int]V) []int {
	if len(m) == 0 {
		return nil
	}
	keys := buf[:0]
	if cap(keys) < len(m) {
		keys = make([]int, 0, len(m))
	}
	for k := range m {
		keys = append(keys, k)
	}
	sortIntSlice(keys)
	return keys
}

func sortedStringKeys[V any](buf []string, m map[string]V) []string {
	if len(m) == 0 {
		return nil
	}
	keys := buf[:0]
	if cap(keys) < len(m) {
		keys = make([]string, 0, len(m))
	}
	for k := range m {
		keys = append(keys, k)
	}
	sortStringSlice(keys)
	return keys
}
