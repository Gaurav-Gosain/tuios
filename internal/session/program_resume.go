package session

import (
	"os"
	"slices"
	"sync"
	"time"

	"github.com/Gaurav-Gosain/tuios/internal/procinfo"
	"github.com/Gaurav-Gosain/tuios/internal/ptyspawn"
	"tuios.dev/progresume"
	"tuios.dev/vt"
)

const resumeOwnerGrace = 2 * time.Second

const resumeOwnerDepth = 64

const resumeLastTimes = 32

func stripInheritedResumeToken() {
	_ = os.Unsetenv(progresume.TokenEnv)
}

func (s *Session) newResumeToken(host string) string {
	if host != "" || s.config == nil || s.config.ProgramResume == nil || !s.config.ProgramResume() {
		return ""
	}
	tok, err := progresume.NewToken()
	if err != nil {
		LogError("No program resume token for a new pane: %v", err)
		return ""
	}
	return tok
}

type paneResume struct {
	token string

	mu   sync.Mutex
	rec  *resumeRecord
	last map[int]int64
	gone *time.Timer
}

type resumeRecord struct {
	pid    int
	start  uint64
	argv   []string
	cwd    string
	dir    string
	uid    int
	goneAt time.Time
}

func newPaneResume(token string) *paneResume {
	if token == "" {
		return nil
	}
	return &paneResume{token: token}
}

func (r *paneResume) env() []string {
	if r == nil {
		return nil
	}
	return []string{progresume.TokenEnv + "=" + r.token}
}

func (r *paneResume) note(p *PTY, payload []byte, now time.Time) {
	if r == nil {
		return
	}
	res := progresume.Parse(payload, r.token, now)
	if res.Outcome == progresume.Ignored {
		debugLog("[DEBUG] OSC 7577 in %s ignored: %s", shortID(p.windowID), res.Reason)
		return
	}
	rep := res.Message
	r.mu.Lock()
	defer r.mu.Unlock()
	if rep.PID > 0 && rep.Time < r.last[rep.PID] {
		debugLog("[DEBUG] OSC 7577 in %s ignored: older than the last report of its owner", shortID(p.windowID))
		return
	}
	if res.Outcome == progresume.Rejected {
		debugLog("[DEBUG] OSC 7577 in %s rejected: %s", shortID(p.windowID), res.Reason)
		r.dropOwnerLocked(p, rep.PID)
		return
	}
	owner, ok := resumeOwner(rep.PID, p.ShellPID())
	if !ok {
		debugLog("[DEBUG] OSC 7577 in %s rejected: the pid is not a process of the pane", shortID(p.windowID))
		r.dropOwnerLocked(p, rep.PID)
		return
	}
	r.noteTimeLocked(rep.PID, rep.Time)
	if rep.Clear {
		r.dropOwnerLocked(p, rep.PID)
		return
	}
	if cur := r.rec; cur != nil && cur.pid != rep.PID && cur.goneAt.IsZero() && ownerAlive(cur) && descendsFrom(rep.PID, cur.pid) {
		debugLog("[DEBUG] OSC 7577 in %s kept the record of the process above the reporter", shortID(p.windowID))
		return
	}
	rec := &resumeRecord{pid: rep.PID, start: owner.start, argv: slices.Clone(rep.Argv), cwd: rep.Cwd, uid: owner.uid}
	if rec.cwd == "" {
		rec.dir, _ = ptyspawn.ProcessCwd(rep.PID)
	}
	r.setLocked(p, rec)
}

func (r *paneResume) noteTimeLocked(pid int, t int64) {
	if r.last == nil || len(r.last) >= resumeLastTimes {
		r.last = make(map[int]int64, 4)
	}
	r.last[pid] = t
}

func (r *paneResume) dropOwnerLocked(p *PTY, pid int) {
	if pid <= 0 || r.rec == nil || r.rec.pid != pid {
		return
	}
	r.setLocked(p, nil)
}

func (r *paneResume) setLocked(p *PTY, rec *resumeRecord) {
	if r.gone != nil {
		r.gone.Stop()
		r.gone = nil
	}
	r.rec = rec
	if s := p.owner(); s != nil {
		s.stateDirty.Set()
	}
}

func (r *paneResume) noteMark(p *PTY, m vt.SemanticMarker) {
	if r == nil || m.Type != vt.MarkerPromptStart {
		return
	}
	r.checkOwner(p, time.Now())
}

func (r *paneResume) checkOwner(p *PTY, now time.Time) {
	if r == nil {
		return
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	rec := r.rec
	if rec == nil || !rec.goneAt.IsZero() || ownerAlive(rec) {
		return
	}
	rec.goneAt = now
	r.gone = time.AfterFunc(resumeOwnerGrace, func() {
		if p.IsExited() {
			return
		}
		r.mu.Lock()
		defer r.mu.Unlock()
		if r.rec == rec {
			r.setLocked(p, nil)
		}
	})
}

func (r *paneResume) saved(p *PTY, now time.Time) *SavedProgram {
	if r == nil {
		return nil
	}
	r.checkOwner(p, now)
	r.mu.Lock()
	defer r.mu.Unlock()
	rec := r.rec
	if rec == nil || (!rec.goneAt.IsZero() && now.Sub(rec.goneAt) >= resumeOwnerGrace) {
		return nil
	}
	return &SavedProgram{Argv: slices.Clone(rec.argv), Cwd: rec.cwd, Dir: rec.dir, UID: rec.uid}
}

// SavedProgram is a pane's program resume record in the session's state
// file. It is written to the file and to nothing else: the live state never
// holds it.
type SavedProgram struct {
	// Argv is the command the program reported.
	Argv []string `json:"argv"`
	// Cwd is the folder the report named. A restore does not resume a
	// record whose folder is gone.
	Cwd string `json:"cwd,omitempty"`
	// Dir is the owner's folder when the report named none.
	Dir string `json:"dir,omitempty"`
	// UID is the user the report came from. A record is resumed only as the
	// same user.
	UID int `json:"uid"`
}

type resumeOwnerInfo struct {
	start uint64
	uid   int
}

func resumeOwner(pid, shell int) (resumeOwnerInfo, bool) {
	if pid <= 0 || shell <= 0 {
		return resumeOwnerInfo{}, false
	}
	if _, can := procinfo.StartTime(os.Getpid()); !can {
		return resumeOwnerInfo{uid: os.Getuid()}, true
	}
	start, ok := procinfo.StartTime(pid)
	if !ok {
		return resumeOwnerInfo{}, false
	}
	uid, ok := procinfo.UID(pid)
	if !ok || uid != os.Getuid() {
		return resumeOwnerInfo{}, false
	}
	if pid != shell && !descendsFrom(pid, shell) {
		return resumeOwnerInfo{}, false
	}
	return resumeOwnerInfo{start: start, uid: uid}, true
}

func descendsFrom(pid, root int) bool {
	cur := pid
	for range resumeOwnerDepth {
		ppid, ok := procinfo.ParentPID(cur)
		if !ok || ppid <= 0 || ppid == cur {
			return false
		}
		if ppid == root {
			return true
		}
		cur = ppid
	}
	return false
}

func ownerAlive(rec *resumeRecord) bool {
	if rec.start == 0 {
		return true
	}
	st, ok := procinfo.StartTime(rec.pid)
	return ok && st == rec.start
}

type handoffResume struct {
	Token string
	PID   int
	Start uint64
	Argv  []string
	Cwd   string
	Dir   string
	UID   int
	Last  map[int]int64
}

func (r *paneResume) handoffState() *handoffResume {
	if r == nil {
		return nil
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	h := &handoffResume{Token: r.token, Last: r.last}
	if rec := r.rec; rec != nil && rec.goneAt.IsZero() {
		h.PID, h.Start, h.Argv, h.Cwd, h.Dir, h.UID = rec.pid, rec.start, rec.argv, rec.cwd, rec.dir, rec.uid
	}
	return h
}

func restoreResume(h *handoffResume) *paneResume {
	if h == nil || !progresume.ValidToken(h.Token) {
		return nil
	}
	r := &paneResume{token: h.Token, last: h.Last}
	if len(h.Argv) > 0 {
		r.rec = &resumeRecord{pid: h.PID, start: h.Start, argv: h.Argv, cwd: h.Cwd, dir: h.Dir, uid: h.UID}
	}
	return r
}
