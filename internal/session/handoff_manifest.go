package session

import (
	"bufio"
	"bytes"
	"encoding/binary"
	"encoding/gob"
	"encoding/json"
	"errors"
	"io"
	"sync/atomic"

	"github.com/Gaurav-Gosain/tuios/internal/errfmt"
	"github.com/Gaurav-Gosain/tuios/internal/jsonx"
)

const handoffMagic = "TUIOSHO\n"

const (
	handoffRecHeader  = 'H'
	handoffRecSession = 'S'
	handoffRecPane    = 'P'
	handoffRecDaemon  = 'D'
	handoffRecEnd     = 'E'
)

const handoffMaxRecord = 256 << 20

type handoffHeader struct {
	Version  int    `json:"version"`
	Writer   string `json:"writer"`
	Backend  string `json:"backend"`
	Sessions int    `json:"sessions"`
	Panes    int    `json:"panes"`
}

type handoffTurn struct {
	Since, WorkEnd                int64
	OverJob, Counted, ByJob, None bool
}

type handoffAgent struct {
	Turn *handoffTurn `json:"turn,omitempty"`
	handoffProc
	Source                     AgentSource
	Auto, SawProcess           bool
	SharedHarness, SharedOwner string
	History                    []string
	Working                    *handoffWorking `json:"working,omitempty"`
}

type handoffWorking struct {
	Command                  *handoffRunningTool `json:"command,omitempty"`
	StateAt, HeardAt, WorkAt int64
	QuietAt, TurnAt          int64
}

type handoffSession struct {
	Crew            []CrewEvent                    `json:"crew,omitempty"`
	CrewBegan       map[string]int64               `json:"crew_began,omitempty"`
	CrewMarks       map[string][]CrewMark          `json:"crew_marks,omitempty"`
	Agents          map[string]handoffAgent        `json:"agents,omitempty"`
	CompletionSeen  map[string]uint64              `json:"completion_seen,omitempty"`
	Transcripts     map[string]handoffTranscript   `json:"transcripts,omitempty"`
	PastTranscripts map[string][]handoffTranscript `json:"past_transcripts,omitempty"`
	State           *SessionState                  `json:"state"`
	ID              string                         `json:"id"`
	StartDir        string                         `json:"start_dir,omitempty"`
	WindowStartDirs map[string]string              `json:"window_start_dirs,omitempty"`
	LastUsed        int64                          `json:"last_used,omitempty"`
	Created         int64                          `json:"created,omitempty"`
	LastActive      int64                          `json:"last_active,omitempty"`
	ReturnTo        map[int]int                    `json:"return_to,omitempty"`
	Strips          map[int]*ScrollStripState      `json:"strips,omitempty"`
	WorkspaceTrail  []int                          `json:"workspace_trail,omitempty"`
	ReportColors    handoffReportColors            `json:"report_colors,omitzero"`
}

type handoffReportColors struct {
	Bg      string `json:"bg,omitempty"`
	Fg      string `json:"fg,omitempty"`
	Palette string `json:"palette,omitempty"`
}

type handoffPane struct {
	ID          string
	Session     string
	Window      string
	FD          int
	PID         int
	TTY         string
	Width       int
	Height      int
	SpawnW      int
	SpawnH      int
	AskedW      int
	AskedH      int
	ExitedAt    int64
	Exited      bool
	ExitCode    int
	ExitSignal  int
	KeepOpen    bool
	Agent       *directAgent
	CloseOnExit bool
	State       *TerminalState
	Live        handoffLive
	History     *handoffHistory
}

type handoffDaemon struct {
	AgentNews    handoffNews         `json:"agent_news,omitzero"`
	Attention    json.RawMessage     `json:"attention,omitempty"`
	ReviewNotes  json.RawMessage     `json:"review_notes,omitempty"`
	Limits       *savedLimits        `json:"limits,omitempty"`
	SocketPath   string              `json:"socket_path"`
	Listeners    map[string]int      `json:"listeners"`
	LockFD       int                 `json:"lock_fd"`
	PaneTokenKey []byte              `json:"pane_token_key,omitempty"`
	PaneProofs   map[string][]string `json:"pane_proofs,omitempty"`
	Events       handoffEvents       `json:"events"`
	Mail         handoffMail         `json:"mail"`
	MailWakes    []handoffWake       `json:"mail_wakes,omitempty"`
	Fallback     string              `json:"fallback"`
	FallbackFD   int                 `json:"fallback_fd"`
	Keeper       handoffKeeperRecord `json:"keeper"`
	Stats        HandoffStats        `json:"stats"`
	FarHolds     []handoffFarHold    `json:"far_holds,omitempty"`
	Holds        []handoffHold       `json:"holds,omitempty"`
	QueueClients []*logClient        `json:"queue_clients,omitempty"`
	Queue        handoffQueue        `json:"queue,omitzero"`
	MessageLog   bool                `json:"message_log,omitempty"`
	Buffers      handoffBuffers      `json:"buffers,omitzero"`

	PluginPanes   map[string]handoffPluginPane `json:"plugin_panes,omitempty"`
	ProtocolPanes map[string]string            `json:"protocol_panes,omitempty"`
	PaneCreators  map[string]string            `json:"pane_creators,omitempty"`
	MovedWindows  map[string]handoffMovedFrom  `json:"moved_windows,omitempty"`
	ChildWaits    map[string]childWaitRecord   `json:"child_waits,omitempty"`
	ProtocolTurns map[string]protocolHistory   `json:"protocol_turns,omitempty"`
	LeadMail      map[string]uint64            `json:"lead_mail,omitempty"`
	ReplyHistory  []handoffReplies             `json:"reply_history,omitempty"`
}

type handoffFarHold struct {
	Window  string `json:"window"`
	Host    string `json:"host"`
	Session string `json:"session"`
	ID      string `json:"id"`
}

type handoffReplies struct {
	Target  string              `json:"target"`
	Entries []replyHistoryEntry `json:"entries"`
}

type handoffPluginPane struct {
	Plugin     string `json:"plugin"`
	Entrypoint string `json:"entrypoint"`
}

type handoffMovedFrom struct {
	IDs   []string `json:"ids"`
	Names []string `json:"names"`
}

type handoffManifest struct {
	Header   handoffHeader
	Sessions []handoffSession
	Panes    []handoffPane
	Daemon   handoffDaemon
	Size     int64
}

type manifestWriter struct {
	w *bufio.Writer
	n int64
}

func newManifestWriter(w io.Writer) (*manifestWriter, error) {
	mw := &manifestWriter{w: bufio.NewWriterSize(w, 256<<10)}
	if _, err := mw.w.WriteString(handoffMagic); err != nil {
		return nil, err
	}
	mw.n = int64(len(handoffMagic))
	return mw, nil
}

func (mw *manifestWriter) record(kind byte, payload []byte) error {
	if len(payload) > handoffMaxRecord {
		return errfmt.Errorf("a handoff record of %d bytes is over the limit", len(payload))
	}
	var hdr [5]byte
	hdr[0] = kind
	binary.BigEndian.PutUint32(hdr[1:], uint32(len(payload))) //nolint:gosec // bounded above
	if _, err := mw.w.Write(hdr[:]); err != nil {
		return err
	}
	if _, err := mw.w.Write(payload); err != nil {
		return err
	}
	mw.n += int64(len(hdr) + len(payload))
	return nil
}

func (mw *manifestWriter) json(kind byte, v any) error {
	data, err := jsonx.Marshal(v)
	if err != nil {
		return err
	}
	return mw.record(kind, data)
}

func encodeGob(v any) ([]byte, error) {
	registerGobTypes()
	var buf bytes.Buffer
	if err := gob.NewEncoder(&buf).Encode(v); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

func (mw *manifestWriter) finish() (int64, error) {
	if err := mw.record(handoffRecEnd, nil); err != nil {
		return 0, err
	}
	return mw.n, mw.w.Flush()
}

func readHandoffManifest(r io.Reader) (*handoffManifest, error) {
	var read atomic.Int64
	br := bufio.NewReaderSize(&countingReader{r: r, n: &read}, 256<<10)
	magic := make([]byte, len(handoffMagic))
	if _, err := io.ReadFull(br, magic); err != nil || string(magic) != handoffMagic {
		return nil, errors.New("not a handoff manifest")
	}
	m := &handoffManifest{}
	first := true
	for {
		var hdr [5]byte
		if _, err := io.ReadFull(br, hdr[:]); err != nil {
			return nil, errfmt.Errorf("the handoff manifest ends early: %w", err)
		}
		size := binary.BigEndian.Uint32(hdr[1:])
		if size > handoffMaxRecord {
			return nil, errfmt.Errorf("a handoff record claims %d bytes", size)
		}
		payload := make([]byte, size)
		if _, err := io.ReadFull(br, payload); err != nil {
			return nil, errfmt.Errorf("the handoff manifest ends inside a record: %w", err)
		}
		kind := hdr[0]
		if first != (kind == handoffRecHeader) {
			return nil, errors.New("the handoff manifest does not start with its header")
		}
		first = false
		var err error
		switch kind {
		case handoffRecHeader:
			err = jsonx.Unmarshal(payload, &m.Header)
			if err == nil {
				err = checkHandoffVersion(m.Header.Version)
			}
		case handoffRecSession:
			var s handoffSession
			if err = jsonx.Unmarshal(payload, &s); err == nil {
				if s.State == nil {
					err = errors.New("a session record has no state")
				}
				m.Sessions = append(m.Sessions, s)
			}
		case handoffRecPane:
			registerGobTypes()
			var p handoffPane
			if err = gob.NewDecoder(bytes.NewReader(payload)).Decode(&p); err == nil {
				m.Panes = append(m.Panes, p)
			}
		case handoffRecDaemon:
			m.Daemon.FallbackFD = -1
			err = jsonx.Unmarshal(payload, &m.Daemon)
		case handoffRecEnd:
			m.Size = read.Load() - int64(br.Buffered())
			return m, nil
		default:
			err = errfmt.Errorf("unknown handoff record %q", kind)
		}
		if err != nil {
			return nil, errfmt.Errorf("handoff record %q: %w", kind, err)
		}
	}
}

func checkHandoffVersion(v int) error {
	if v < MinHandoffVersion || v > HandoffVersion {
		return errfmt.Errorf("the previous daemon wrote handoff v%d, and this tuios reads v%d to v%d, so it cannot take over the panes. %s", v, MinHandoffVersion, HandoffVersion, restartAdvice())
	}
	return nil
}
