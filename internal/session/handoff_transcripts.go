package session

import (
	"github.com/Gaurav-Gosain/tuios/internal/procinfo"
	"github.com/Gaurav-Gosain/tuios/internal/transcript"
	"github.com/Gaurav-Gosain/tuios/internal/transcriptview"
)

type handoffProc struct {
	PID         int
	Start       uint64
	Dev, Ino    uint64
	Timed, Gone bool
}

type handoffTranscript struct {
	Path    string      `json:"path"`
	Harness string      `json:"harness"`
	Format  string      `json:"format"`
	Session string      `json:"session,omitempty"`
	Leaf    *string     `json:"leaf,omitempty"`
	Exact   bool        `json:"exact,omitempty"`
	Owner   handoffProc `json:"owner,omitzero"`
}

func (h harnessProc) handoffState() handoffProc {
	return handoffProc{PID: h.pid, Start: h.start, Dev: h.exe.Dev, Ino: h.exe.Ino, Timed: h.timed, Gone: h.gone}
}

func (p handoffProc) restore() harnessProc {
	return harnessProc{pid: p.PID, start: p.Start, exe: procinfo.FileID{Dev: p.Dev, Ino: p.Ino}, timed: p.Timed, gone: p.Gone}
}

func (t *agentTranscriptState) handoffState() (joined map[string]handoffTranscript, past map[string][]handoffTranscript) {
	t.mu.Lock()
	defer t.mu.Unlock()
	joined = make(map[string]handoffTranscript, len(t.joins))
	for id, j := range t.joins {
		joined[id] = handoffTranscript{
			Path: j.reader.Path(), Harness: j.harness, Format: j.format, Session: j.session,
			Leaf: j.leaf, Exact: j.exact, Owner: j.owner.handoffState(),
		}
	}
	past = make(map[string][]handoffTranscript, len(t.past))
	for id, files := range t.past {
		for _, c := range files {
			past[id] = append(past[id], handoffTranscript{Path: c.path, Harness: c.harness, Format: c.format})
		}
	}
	return joined, past
}

func (t *agentTranscriptState) restore(joined map[string]handoffTranscript, past map[string][]handoffTranscript) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.joins = make(map[string]*transcriptJoin, len(joined))
	for id, h := range joined {
		t.joins[id] = &transcriptJoin{
			windowID: id, harness: h.Harness, format: h.Format, session: h.Session, leaf: h.Leaf, exact: h.Exact,
			owner: h.Owner.restore(), reader: transcript.NewReader(h.Path),
			doc: h.Session != "" || transcriptview.IsDocument(h.Format, h.Path) || transcriptview.IsTree(h.Format),
		}
	}
	t.past = make(map[string][]conversationFile, len(past))
	for id, files := range past {
		for _, h := range files {
			t.past[id] = append(t.past[id], conversationFile{path: h.Path, harness: h.Harness, format: h.Format})
		}
	}
}

func (d *Daemon) followRestoredTranscripts() {
	for _, s := range d.manager.AllSessions() {
		s.transcripts.mu.Lock()
		var joins []*transcriptJoin
		for _, j := range s.transcripts.joins {
			if j.session == "" && !j.watched {
				joins = append(joins, j)
			}
		}
		s.transcripts.mu.Unlock()
		for _, j := range joins {
			s.followTranscript(j)
		}
	}
}
